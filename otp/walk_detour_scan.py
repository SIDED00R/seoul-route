"""도보가 비정상으로 도는 출발·도착 쌍을 고른다(도보 OSM 결함 점검 2단계, 이슈 #176).

python otp/walk_detour_scan.py [--otp http://127.0.0.1:8083] [--per-origin 4] [--seed 1]

표본: 출발 = 지하철 출입구(data/subway-entrances.csv)·따릉이 대여소(백엔드 GBFS), 도착 = 출발에서 직선 250~1000m 안의
상가(data/shop-places-seoul.csv)와 OSM 시설(공원·운동장·학교 등). 출발마다 도착을 per-origin 개 뽑아 OTP 에 도보만
질의하고, OTP 거리 ÷ 직선거리 ≥ ratio 이고 초과분 ≥ excess 인 쌍을 걸러낸다.
TMAP_APP_KEY(환경변수, 없으면 레포 루트 .env)가 있으면 걸린 쌍만 TMap 보행자 경로(apis.openapi.sk.com)로 다시 재
대조한다(--tmap-limit 건까지).

출력: data/walk-detour-pairs.csv(전체), data/walk-detour-flagged.json(걸린 쌍 — find_walk_gaps 입력),
docs/eval/walk-detour-<날짜>.md(요약).
OTP 주소는 127.0.0.1 로 준다 — 윈도우 파이썬은 localhost 를 IPv6 로 먼저 시도해 질의마다 2초씩 늦다(2026-10-01 실측).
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
from foot_graph import measure_haversine_meters

DIRECTORY = os.path.dirname(os.path.abspath(__file__))
DATA_DIRECTORY = os.path.join(DIRECTORY, "data")
POI_KEYS = {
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
TMAP_URL = "https://apis.openapi.sk.com/tmap/routes/pedestrian?version=1&format=json"
WALK_QUERY = """query($o: PlanLabeledLocationInput!, $d: PlanLabeledLocationInput!) {
 planConnection(origin: $o, destination: $d, modes: {direct: [WALK], directOnly: true}, first: 1) {
  edges { node { walkDistance } } } }"""


def load_origins(gbfs_url: str) -> list[dict]:
    out = []
    with open(os.path.join(DATA_DIRECTORY, "subway-entrances.csv"), encoding="utf-8") as f:
        for row in csv.DictReader(f):
            out.append(
                {
                    "lat": float(row["lat"]),
                    "lon": float(row["lon"]),
                    "name": f"출입구 {row['ref']} {row['name']}".strip(),
                }
            )
    try:
        with urllib.request.urlopen(gbfs_url, timeout=30) as response:
            for station in json.load(response)["data"]["stations"]:
                out.append({"lat": station["lat"], "lon": station["lon"], "name": f"따릉이 {station['name']}"})
    except OSError as e:
        print(f"GBFS 못 읽음({e}) — 지하철 출입구만 쓴다", file=sys.stderr)
    return out


def load_shops() -> list[dict]:
    out = []
    with open(os.path.join(DATA_DIRECTORY, "shop-places-seoul.csv"), encoding="utf-8") as f:
        for row in csv.DictReader(f):
            try:
                out.append({"lat": float(row["lat"]), "lon": float(row["lon"]), "name": row["name"], "kind": "shop"})
            except ValueError:
                # fetch_shop_places.py 는 좌표가 숫자인 행만 쓴다. 그 밖의 행이 섞여도 표본 도착 후보 하나가 빠질 뿐이다.
                continue
    return out


def classify_poi(tags: osmium.osm.TagList | dict[str, str]) -> str:
    for key, values in POI_KEYS.items():
        value = tags.get(key)
        if value in values:
            return f"{key}={value}"
    return ""


def load_osm_pois(pbf: str) -> list[dict]:
    """POI_KEYS 에 드는 노드와 way(노드 좌표 평균)."""
    out = []
    for osm_object in osmium.FileProcessor(pbf).with_locations():
        if osm_object.is_relation():
            continue
        kind = classify_poi(osm_object.tags)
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
        out.append({"lat": latitude, "lon": longitude, "name": osm_object.tags.get("name", ""), "kind": kind})
    return out


CELL_DEGREES = 0.005  # 약 500m


def build_grid_index(points: list[dict]) -> dict[tuple[int, int], list[int]]:
    grid: dict[tuple[int, int], list[int]] = {}
    for i, point in enumerate(points):
        grid.setdefault((int(point["lat"] / CELL_DEGREES), int(point["lon"] / CELL_DEGREES)), []).append(i)
    return grid


def sample_pairs(
    origins: list[dict],
    destinations: list[dict],
    per_origin: int,
    min_meters: float,
    max_meters: float,
    random_source: random.Random,
) -> list[tuple[dict, dict, float]]:
    """출발마다 직선 min_meters~max_meters 안 도착을 per_origin 개(없으면 있는 만큼) 뽑는다."""
    index = build_grid_index(destinations)
    reach_cells = int(max_meters / 440) + 1
    pairs = []
    for origin in origins:
        center_row, center_column = int(origin["lat"] / CELL_DEGREES), int(origin["lon"] / CELL_DEGREES)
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


def query_otp_walk(otp: str, origin: dict, destination: dict) -> float | None:
    variables = {
        "o": {"location": {"coordinate": {"latitude": origin["lat"], "longitude": origin["lon"]}}},
        "d": {"location": {"coordinate": {"latitude": destination["lat"], "longitude": destination["lon"]}}},
    }
    request = urllib.request.Request(
        f"{otp}/otp/gtfs/v1",
        json.dumps({"query": WALK_QUERY, "variables": variables}).encode(),
        {"Content-Type": "application/json"},
    )
    with urllib.request.urlopen(request, timeout=60) as response:
        edges = json.load(response)["data"]["planConnection"]["edges"]
    return edges[0]["node"]["walkDistance"] if edges else None


def read_dotenv_value(path: str, key: str) -> str:
    """.env 에서 key 값. 백엔드 config.readEnvironmentFile 과 같게 첫 '=' 에서 나누고 양끝 같은 따옴표를 벗긴다. 없으면 빈 값."""
    try:
        with open(path, encoding="utf-8") as f:
            lines = f.readlines()
    except OSError:
        return ""
    for line in lines:
        stripped = line.strip()
        if not stripped or stripped.startswith("#") or "=" not in stripped:
            continue
        name, value = stripped.split("=", 1)
        if name.strip() != key:
            continue
        value = value.strip()
        if len(value) >= 2 and value[0] == value[-1] and value[0] in "'\"":
            value = value[1:-1]
        return value
    return ""


def read_tmap_key() -> str:
    """환경변수가 비어 있지 않으면 그 값, 아니면 레포 루트 .env 의 값(백엔드 config.Load 와 같은 순서)."""
    return os.environ.get("TMAP_APP_KEY", "") or read_dotenv_value(
        os.path.join(os.path.dirname(DIRECTORY), ".env"), "TMAP_APP_KEY"
    )


def is_detour(straight_meters: float, walk_meters: float | None, ratio: float, excess: float) -> bool:
    return (
        walk_meters is not None and walk_meters >= straight_meters * ratio and walk_meters - straight_meters >= excess
    )


def parse_tmap(body: dict) -> tuple[float, list[tuple[float, float]]]:
    """TMap 보행자 경로 응답(GeoJSON) → (총거리 m, [(lat, lon)…] 경로선)."""
    features = body.get("features") or []
    if not features:
        raise ValueError("features 없음")
    total = float(features[0]["properties"]["totalDistance"])
    line: list[tuple[float, float]] = []
    for feature in features:
        geometry = feature.get("geometry") or {}
        if geometry.get("type") == "LineString":
            line += [(coordinate[1], coordinate[0]) for coordinate in geometry["coordinates"]]
    return total, line


def query_tmap_walk(key: str, origin: dict, destination: dict) -> tuple[float, list[tuple[float, float]]]:
    body = {
        "startX": origin["lon"],
        "startY": origin["lat"],
        "endX": destination["lon"],
        "endY": destination["lat"],
        "startName": "start",
        "endName": "end",
        "reqCoordType": "WGS84GEO",
        "resCoordType": "WGS84GEO",
    }
    request = urllib.request.Request(
        TMAP_URL, json.dumps(body).encode(), {"Content-Type": "application/json", "appKey": key}
    )
    with urllib.request.urlopen(request, timeout=30) as response:
        # strict=False: 안내 문구 필드에 제어 문자가 그대로 든 응답이 있다(실측)
        return parse_tmap(json.loads(response.read().decode("utf-8"), strict=False))


def write_md(path: str, rows: list[dict], flagged: list[dict], args: argparse.Namespace) -> None:
    answered = [row for row in rows if row["otp_m"] != ""]
    ratios = sorted(row["otp_m"] / row["straight_m"] for row in answered)

    def format_quantile(fraction: float) -> str:
        return f"{ratios[min(len(ratios) - 1, int(fraction * len(ratios)))]:.2f}" if ratios else "-"

    lines = [
        f"# 도보 우회 선별 ({datetime.date.today().isoformat()})",
        "",
        f"`otp/walk_detour_scan.py --per-origin {args.per_origin} --seed {args.seed}` 결과. "
        f"기준: OTP 도보 ÷ 직선 ≥ {args.ratio}, 초과 ≥ {args.excess:.0f}m.",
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


def parse_arguments() -> argparse.Namespace:
    today = datetime.date.today().isoformat()
    parser = argparse.ArgumentParser()
    parser.add_argument("--otp", default="http://127.0.0.1:8083")
    parser.add_argument("--gbfs", default="http://127.0.0.1:8081/gbfs/station_information.json")
    parser.add_argument("--pbf", default=os.path.join(DATA_DIRECTORY, "seoul.osm.pbf"))
    parser.add_argument("--per-origin", type=int, default=4)
    parser.add_argument("--min-m", type=float, default=250)
    parser.add_argument("--max-m", type=float, default=1000)
    parser.add_argument("--ratio", type=float, default=2.0)
    parser.add_argument("--excess", type=float, default=400)
    parser.add_argument("--seed", type=int, default=1)
    parser.add_argument("--workers", type=int, default=8)
    parser.add_argument("--tmap-limit", type=int, default=300)
    parser.add_argument(
        "--out-md", default=os.path.normpath(os.path.join(DIRECTORY, "..", "docs", "eval", f"walk-detour-{today}.md"))
    )
    return parser.parse_args()


def measure_walks(otp_url: str, pairs: list, worker_count: int) -> list:
    """쌍마다 OTP 도보 거리를 잰다. 실패한 쌍은 None 이다."""

    def run(pair):
        try:
            return query_otp_walk(otp_url, pair[0], pair[1])
        except OSError as e:
            print(f"OTP 오류: {e}", file=sys.stderr)
            return None

    started_at = time.time()
    with ThreadPoolExecutor(worker_count) as executor:
        walks = list(executor.map(run, pairs))
    print(f"OTP {len(pairs)}건 {time.time() - started_at:.0f}초")
    return walks


def collect_rows(pairs: list, walks: list, ratio: float, excess: float) -> tuple[list[dict], list[dict]]:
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
        if is_detour(straight_meters, walk_meters, ratio, excess):
            flagged.append(dict(row))
    return rows, flagged


def add_tmap_walks(flagged: list[dict], limit: int) -> None:
    """TMap 키가 있으면 초과 거리가 큰 순으로 limit 쌍까지 TMap 도보 거리와 경로선을 붙인다."""
    key = read_tmap_key()
    if not key:
        return
    for pair in sorted(flagged, key=lambda pair: pair["straight_m"] - pair["otp_m"])[:limit]:
        origin, destination = {"lat": pair["o_lat"], "lon": pair["o_lon"]}, {"lat": pair["d_lat"], "lon": pair["d_lon"]}
        try:
            pair["tmap_m"], pair["tmap_line"] = query_tmap_walk(key, origin, destination)
        except (OSError, ValueError, KeyError) as e:
            print(f"TMap 실패: {e}", file=sys.stderr)
        time.sleep(0.2)


def main() -> int:
    arguments = parse_arguments()
    random_source = random.Random(arguments.seed)
    origins = load_origins(arguments.gbfs)
    destinations = load_shops() + load_osm_pois(arguments.pbf)
    pairs = sample_pairs(origins, destinations, arguments.per_origin, arguments.min_m, arguments.max_m, random_source)
    print(f"출발 {len(origins)}, 도착 후보 {len(destinations)}, 쌍 {len(pairs)}")
    walks = measure_walks(arguments.otp, pairs, arguments.workers)
    rows, flagged = collect_rows(pairs, walks, arguments.ratio, arguments.excess)
    add_tmap_walks(flagged, arguments.tmap_limit)
    with open(os.path.join(DATA_DIRECTORY, "walk-detour-pairs.csv"), "w", encoding="utf-8", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)
    with open(os.path.join(DATA_DIRECTORY, "walk-detour-flagged.json"), "w", encoding="utf-8") as f:
        json.dump(flagged, f, ensure_ascii=False)
    write_md(arguments.out_md, rows, flagged, arguments)
    print(f"걸린 쌍 {len(flagged)} / {len(rows)} → {arguments.out_md}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
