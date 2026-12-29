"""지하철 출입구와 따릉이 대여소에서 가까운 상가와 시설까지 OTP 도보를 재, 직선보다 지나치게 도는 쌍을 고른다.

실행: cd otp && python -m walk_audit.walk_detour_scan
출력: otp/data/walk-detour-pairs.csv(전체), otp/data/walk-detour-flagged.json(걸린 쌍), 요약은 --out-markdown
"""

import argparse
import csv
import datetime
import json
import os
import random
import sys
import time
import urllib.request
from concurrent.futures import ThreadPoolExecutor

import osmium

from walk_audit.foot_graph import measure_haversine_meters
from walk_audit.tmap import add_tmap_walks

_DIRECTORY = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))  # otp/
_DATA_DIRECTORY = os.path.join(_DIRECTORY, "data")
_POI_KEYS = {
    "leisure": {"park", "pitch", "sports_centre", "playground", "garden", "stadium", "track", "fitness_station"},
    "amenity": {
        "school",
        "university",
        "college",
        "hospital",
        "library",
        "community_centre",
        "townhall",
        "place_of_worship",
        "theatre",
        "cinema",
        "marketplace",
        "police",
        "post_office",
    },
    "tourism": {"attraction", "museum", "gallery", "viewpoint", "zoo"},
}
_WALK_QUERY = """query($o: PlanLabeledLocationInput!, $d: PlanLabeledLocationInput!) {
 planConnection(origin: $o, destination: $d, modes: {direct: [WALK], directOnly: true}, first: 1) {
  edges { node { walkDistance } } } }"""
_CELL_DEGREES = 0.005
_CELL_METERS = 440  # 서울에서 한 칸의 짧은 쪽(경도 0.005도) 길이


def _load_origins(gbfs_url: str) -> list[dict]:
    origins = []
    with open(os.path.join(_DATA_DIRECTORY, "subway-entrances.csv"), encoding="utf-8") as f:
        for row in csv.DictReader(f):
            origins.append(
                {
                    "lat": float(row["lat"]),
                    "lon": float(row["lon"]),
                    "name": f"출입구 {row['ref']} {row['name']}".strip(),
                }
            )
    try:
        with urllib.request.urlopen(gbfs_url, timeout=30) as response:
            for station in json.load(response)["data"]["stations"]:
                origins.append({"lat": station["lat"], "lon": station["lon"], "name": f"따릉이 {station['name']}"})
    except OSError as e:
        print(f"GBFS 못 읽음({e}) — 지하철 출입구만 쓴다", file=sys.stderr)
    return origins


def _load_shops() -> list[dict]:
    shops = []
    with open(os.path.join(_DATA_DIRECTORY, "shop-places-seoul.csv"), encoding="utf-8") as f:
        for row in csv.DictReader(f):
            try:
                shops.append({"lat": float(row["lat"]), "lon": float(row["lon"]), "name": row["name"], "kind": "shop"})
            except ValueError:
                # fetch_shop_places.py 는 좌표가 숫자인 행만 쓴다. 그 밖의 행이 섞여도 표본 도착 후보 하나가 빠질 뿐이다.
                continue
    return shops


def _classify_poi(tags: osmium.osm.TagList | dict[str, str]) -> str:
    for key, values in _POI_KEYS.items():
        value = tags.get(key)
        if value in values:
            return f"{key}={value}"
    return ""


def _load_osm_pois(pbf: str) -> list[dict]:
    """_POI_KEYS 에 드는 노드와 way(노드 좌표 평균)."""
    pois = []
    for osm_object in osmium.FileProcessor(pbf).with_locations():
        if osm_object.is_relation():
            continue
        kind = _classify_poi(osm_object.tags)
        if not kind:
            continue
        if osm_object.is_node():
            latitude, longitude = osm_object.location.lat, osm_object.location.lon
        else:
            locations = [
                (node_reference.location.lat, node_reference.location.lon)
                for node_reference in osm_object.nodes
                if node_reference.location.valid()
            ]
            if not locations:
                continue
            latitude, longitude = (
                sum(location[0] for location in locations) / len(locations),
                sum(location[1] for location in locations) / len(locations),
            )
        pois.append({"lat": latitude, "lon": longitude, "name": osm_object.tags.get("name", ""), "kind": kind})
    return pois


def _build_grid_index(points: list[dict]) -> dict[tuple[int, int], list[int]]:
    grid: dict[tuple[int, int], list[int]] = {}
    for i, point in enumerate(points):
        grid.setdefault((int(point["lat"] / _CELL_DEGREES), int(point["lon"] / _CELL_DEGREES)), []).append(i)
    return grid


def _sample_pairs(
    origins: list[dict],
    destinations: list[dict],
    per_origin: int,
    min_meters: float,
    max_meters: float,
    random_source: random.Random,
) -> list[tuple[dict, dict, float]]:
    """출발마다 직선 min_meters~max_meters 안 도착을 per_origin 개(없으면 있는 만큼) 뽑는다."""
    index = _build_grid_index(destinations)
    reach_cells = int(max_meters / _CELL_METERS) + 1
    pairs = []
    for origin in origins:
        center_row, center_column = int(origin["lat"] / _CELL_DEGREES), int(origin["lon"] / _CELL_DEGREES)
        candidates = []
        for i in range(center_row - reach_cells, center_row + reach_cells + 1):
            for j in range(center_column - reach_cells, center_column + reach_cells + 1):
                for destination_index in index.get((i, j), ()):
                    meters = measure_haversine_meters(
                        origin["lat"],
                        origin["lon"],
                        destinations[destination_index]["lat"],
                        destinations[destination_index]["lon"],
                    )
                    if min_meters <= meters <= max_meters:
                        candidates.append((destination_index, meters))
        for destination_index, meters in random_source.sample(candidates, min(per_origin, len(candidates))):
            pairs.append((origin, destinations[destination_index], meters))
    return pairs


def _query_otp_walk(otp: str, origin: dict, destination: dict) -> float | None:
    variables = {
        "o": {"location": {"coordinate": {"latitude": origin["lat"], "longitude": origin["lon"]}}},
        "d": {"location": {"coordinate": {"latitude": destination["lat"], "longitude": destination["lon"]}}},
    }
    request = urllib.request.Request(
        f"{otp}/otp/gtfs/v1",
        json.dumps({"query": _WALK_QUERY, "variables": variables}).encode(),
        {"Content-Type": "application/json"},
    )
    with urllib.request.urlopen(request, timeout=60) as response:
        body = json.load(response)
    # GraphQL 은 질의가 실패해도 200 으로 답하고, data 를 빼거나(문법 오류) planConnection 을 null 로 준다(실행 중 오류).
    connection = (body.get("data") or {}).get("planConnection")
    if not connection:
        print(f"OTP 실패: {body.get('errors')}", file=sys.stderr)
        return None
    edges = connection["edges"]
    return edges[0]["node"]["walkDistance"] if edges else None


def _is_detour(straight_meters: float, walk_meters: float | None, ratio: float, excess_meters: float) -> bool:
    return (
        walk_meters is not None
        and walk_meters >= straight_meters * ratio
        and walk_meters - straight_meters >= excess_meters
    )


def _write_markdown(path: str, rows: list[dict], flagged: list[dict], args: argparse.Namespace) -> None:
    answered = [row for row in rows if row["otp_m"] != ""]
    ratios = sorted(row["otp_m"] / row["straight_m"] for row in answered)

    def format_quantile(fraction: float) -> str:
        return f"{ratios[min(len(ratios) - 1, int(fraction * len(ratios)))]:.2f}" if ratios else "-"

    lines = [
        f"# 도보 우회 선별 ({datetime.date.today().isoformat()})",
        "",
        f"`otp/walk_audit/walk_detour_scan.py --per-origin {args.per_origin} --seed {args.seed}` 결과. "
        f"기준: OTP 도보 ÷ 직선 ≥ {args.ratio}, 초과 ≥ {args.excess_meters:.0f}m.",
        "",
        "| 항목 | 값 |",
        "|---|---|",
        f"| 질의한 쌍 | {len(rows)} |",
        f"| OTP 경로 없음 | {len(rows) - len(answered)} |",
        f"| 비율 중앙값 / 90% / 99% | {format_quantile(0.5)} / {format_quantile(0.9)} / {format_quantile(0.99)} |",
        f"| 걸린 쌍 | {len(flagged)} |",
    ]
    with_tmap = [pair for pair in flagged if pair.get("tmap_m")]
    if with_tmap:
        worse = [pair for pair in with_tmap if pair["otp_m"] >= pair["tmap_m"] * 1.3]
        lines.append(f"| TMap 대조 / 우리가 1.3배 이상 김 | {len(with_tmap)} / {len(worse)} |")
    lines += [
        "",
        "## 걸린 쌍 (초과 거리 순, 최대 40건)",
        "",
        "| 출발 | 도착 | 직선(m) | OTP(m) | 비율 | TMap(m) |",
        "|---|---|---|---|---|---|",
    ]
    for pair in sorted(flagged, key=lambda pair: pair["straight_m"] - pair["otp_m"])[:40]:
        lines.append(
            f"| {pair['o_name']} ({pair['o_lat']:.5f},{pair['o_lon']:.5f}) | {pair['d_name']} ({pair['d_lat']:.5f},"
            f"{pair['d_lon']:.5f}) | {pair['straight_m']:.0f} | {pair['otp_m']:.0f} | "
            f"{pair['otp_m'] / pair['straight_m']:.1f} | {pair.get('tmap_m') or '-'} |"
        )
    with open(path, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")


def _parse_arguments() -> argparse.Namespace:
    today = datetime.date.today().isoformat()
    parser = argparse.ArgumentParser()
    # 윈도우 파이썬은 localhost 를 IPv6 로 먼저 시도해 질의마다 2초씩 늦다(실측).
    parser.add_argument("--otp", default="http://127.0.0.1:8083")
    parser.add_argument("--gbfs", default="http://127.0.0.1:8081/gbfs/station_information.json")
    parser.add_argument("--pbf", default=os.path.join(_DATA_DIRECTORY, "seoul.osm.pbf"))
    parser.add_argument("--per-origin", type=int, default=4, help="출발 하나에서 뽑을 도착 수")
    parser.add_argument("--min-meters", type=float, default=250, help="출발과 도착의 직선거리 하한(m)")
    parser.add_argument("--max-meters", type=float, default=1000, help="출발과 도착의 직선거리 상한(m)")
    parser.add_argument("--ratio", type=float, default=2.0, help="걸린 쌍 기준: OTP 도보 ÷ 직선의 하한")
    parser.add_argument(
        "--excess-meters",
        type=float,
        default=400,
        help="걸린 쌍 기준: OTP 도보 - 직선의 하한(m). --ratio 와 함께 넘어야 한다",
    )
    parser.add_argument("--seed", type=int, default=1)
    parser.add_argument("--workers", type=int, default=8)
    parser.add_argument(
        "--tmap-limit", type=int, default=300, help="TMAP_APP_KEY 가 있을 때 TMap 도보와 대조할 걸린 쌍의 최대 수"
    )
    parser.add_argument(
        "--out-markdown",
        default=os.path.normpath(os.path.join(_DIRECTORY, "..", "docs", "eval", f"walk-detour-{today}.md")),
    )
    return parser.parse_args()


def _measure_walks(otp_url: str, pairs: list, worker_count: int) -> list:
    """쌍마다 OTP 도보 거리를 잰다. 실패한 쌍은 None 이다."""

    def run(pair):
        try:
            return _query_otp_walk(otp_url, pair[0], pair[1])
        except OSError as e:
            print(f"OTP 오류: {e}", file=sys.stderr)
            return None

    started_at = time.time()
    with ThreadPoolExecutor(worker_count) as executor:
        walks = list(executor.map(run, pairs))
    print(f"OTP {len(pairs)}건 {time.time() - started_at:.0f}초")
    return walks


def _collect_rows(pairs: list, walks: list, ratio: float, excess_meters: float) -> tuple[list[dict], list[dict]]:
    """쌍마다 한 행을 만들고, 우회로 판정된 행의 사본을 따로 모은다."""
    rows, flagged = [], []
    for (origin, destination, straight_meters), walk_meters in zip(pairs, walks, strict=True):
        row = {
            "o_name": origin["name"],
            "o_lat": origin["lat"],
            "o_lon": origin["lon"],
            "d_name": destination["name"],
            "d_kind": destination["kind"],
            "d_lat": destination["lat"],
            "d_lon": destination["lon"],
            "straight_m": round(straight_meters, 1),
            "otp_m": "" if walk_meters is None else walk_meters,
        }
        rows.append(row)
        if _is_detour(straight_meters, walk_meters, ratio, excess_meters):
            flagged.append(dict(row))
    return rows, flagged


def main() -> int:
    arguments = _parse_arguments()
    random_source = random.Random(arguments.seed)
    origins = _load_origins(arguments.gbfs)
    destinations = _load_shops() + _load_osm_pois(arguments.pbf)
    pairs = _sample_pairs(
        origins, destinations, arguments.per_origin, arguments.min_meters, arguments.max_meters, random_source
    )
    print(f"출발 {len(origins)}, 도착 후보 {len(destinations)}, 쌍 {len(pairs)}")
    walks = _measure_walks(arguments.otp, pairs, arguments.workers)
    rows, flagged = _collect_rows(pairs, walks, arguments.ratio, arguments.excess_meters)
    add_tmap_walks(flagged, arguments.tmap_limit)
    with open(os.path.join(_DATA_DIRECTORY, "walk-detour-pairs.csv"), "w", encoding="utf-8", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)
    with open(os.path.join(_DATA_DIRECTORY, "walk-detour-flagged.json"), "w", encoding="utf-8") as f:
        json.dump(flagged, f, ensure_ascii=False)
    _write_markdown(arguments.out_markdown, rows, flagged, arguments)
    print(f"걸린 쌍 {len(flagged)} / {len(rows)} → {arguments.out_markdown}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
