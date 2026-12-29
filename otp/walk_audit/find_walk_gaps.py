"""도보 우회로 걸린 쌍마다 그 우회를 만든 OSM 결함 후보를 찾아 효과 순으로 매긴다.

실행: cd otp && python -m walk_audit.find_walk_gaps
후보는 두 가지다. R 은 막힌 way 나 보행 표시 없는 자전거길을 다시 열고, L 은 막다른 길 끝을 가까운 다른 길에 잇는다.
"""

import argparse
import datetime
import json
import math
import os
import sys
import time
from collections.abc import Iterable
from dataclasses import dataclass

from walk_audit import foot_graph, link_barriers
from walk_audit.tmap import is_on_tmap

_DIRECTORY = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))  # otp/
_DATA_DIRECTORY = os.path.join(_DIRECTORY, "data")
_LINK_MAX_METERS = 60.0  # 막다른 길 끝에서 이을 다른 길을 찾는 반경(m)
_SNAP_MAX_METERS = 150.0  # 출발·도착을 보행 그래프 노드에 붙이는 반경(m)
_SHRINK = 0.75  # 우회가 설명됐다고 볼 거리의 상한(OTP 거리에 대한 비율)
_MIN_SAVING_METERS = 300.0  # 우회가 설명됐다고 보려면 OTP 거리보다 적어도 이만큼 짧아야 한다
_KEEP_SLACK_METERS = 150.0  # 최소 묶음을 고를 때 빼도 이만큼까지 늘어나는 후보는 뺀다
_SHORT_LINK_METERS = 20.0  # 이보다 짧고 큰길을 가로지르지 않는 L 은 등급 A(지도 그릴 때 덜 이은 것일 가능성이 크다)
# 막다른 끝을 잇지 않을 길. 진출입 램프·간선도로는 보도가 없는 경우가 많다.
_NO_LINK_HIGHWAY = {"trunk", "trunk_link", "primary_link", "secondary_link", "tertiary_link"}


def _compute_pair_bounding_box(pair: dict) -> tuple[float, float, float, float]:
    margin_meters = max(400.0, pair["straight_m"] * 0.6)
    latitude_margin, longitude_margin = (
        margin_meters / 111_000,
        margin_meters / (111_000 * math.cos(math.radians(pair["o_lat"]))),
    )
    return (
        min(pair["o_lon"], pair["d_lon"]) - longitude_margin,
        min(pair["o_lat"], pair["d_lat"]) - latitude_margin,
        max(pair["o_lon"], pair["d_lon"]) + longitude_margin,
        max(pair["o_lat"], pair["d_lat"]) + latitude_margin,
    )


@dataclass
class _Ctx:
    graph: foot_graph.FootGraph
    dead_end_index: dict[tuple[int, int], list[int]]
    blocked: list[foot_graph.Way]
    barriers: link_barriers.BarrierIndex


def _make_ctx(graph: foot_graph.FootGraph, barriers: link_barriers.BarrierIndex) -> _Ctx:
    dead_end_index: dict[tuple[int, int], list[int]] = {}
    for node_id in graph.adjacency:
        if graph.is_dead_end(node_id):
            latitude, longitude = graph.coordinates[node_id]
            dead_end_index.setdefault(
                (int(latitude / foot_graph.CELL_DEGREES), int(longitude / foot_graph.CELL_DEGREES)), []
            ).append(node_id)
    return _Ctx(
        graph, dead_end_index, [way for way in graph.ways.values() if way.walk_class in foot_graph.CANDIDATE], barriers
    )


def _is_inside_structure(graph: foot_graph.FootGraph, node_id: int) -> bool:
    """node_id 가 다리·터널 way 의 끝이 아닌 중간 노드인지 — 땅 위 길과 높이가 달라 이을 수 없다."""
    for way_id in graph.node_ways.get(node_id, ()):
        way = graph.ways[way_id]
        structure = way.tags.get("bridge", "no") != "no" or way.tags.get("tunnel", "no") != "no"
        if structure and node_id not in (way.nodes[0], way.nodes[-1]):
            return True
    return False


def _find_reopen_candidates(ctx: _Ctx, bounding_box) -> dict[tuple, list[tuple[int, int, float]]]:
    graph = ctx.graph
    candidate_edges: dict[tuple, list[tuple[int, int, float]]] = {}
    for way in ctx.blocked:
        if any(foot_graph.is_in_bounding_box(graph.coordinates[node_id], bounding_box) for node_id in way.nodes):
            candidate_edges[("R", way.id)] = [
                (start, end, foot_graph.measure_haversine_meters(*graph.coordinates[start], *graph.coordinates[end]))
                for start, end in zip(way.nodes, way.nodes[1:], strict=False)
                if start != end
            ]
    return candidate_edges


def _find_candidates(
    ctx: _Ctx, bounding_box: tuple[float, float, float, float]
) -> dict[tuple, list[tuple[int, int, float]]]:
    """후보 표지 → 간선 [(a, b, 길이)…]. R 은 ("R", way id), L 은 ("L", 막다른 끝, 이을 노드).

    L 은 램프·간선도로(_NO_LINK_HIGHWAY)와 다리·터널 중간으로 잇지 않고, 담장·철로·물·고속도로(link_barriers.HARD)를
    가로지르는 것도 뺀다.
    """
    graph = ctx.graph
    candidate_edges = _find_reopen_candidates(ctx, bounding_box)
    for i in range(int(bounding_box[1] / foot_graph.CELL_DEGREES), int(bounding_box[3] / foot_graph.CELL_DEGREES) + 1):
        for j in range(
            int(bounding_box[0] / foot_graph.CELL_DEGREES), int(bounding_box[2] / foot_graph.CELL_DEGREES) + 1
        ):
            for dead_end in ctx.dead_end_index.get((i, j), ()):
                if not foot_graph.is_in_bounding_box(graph.coordinates[dead_end], bounding_box):
                    continue
                own = set(graph.node_ways[dead_end])
                if any(graph.ways[way_id].tags.get("highway") in _NO_LINK_HIGHWAY for way_id in own):
                    continue
                seen_ways: set[int] = set()
                for meters, target in graph.find_nearby_nodes(*graph.coordinates[dead_end], _LINK_MAX_METERS):
                    target_ways = {
                        way_id
                        for way_id in graph.node_ways.get(target, ())
                        if way_id not in own and graph.ways[way_id].tags.get("highway") not in _NO_LINK_HIGHWAY
                    }
                    if (
                        target == dead_end
                        or not target_ways
                        or target_ways & seen_ways
                        or any(neighbor == target for neighbor, _, _ in graph.adjacency.get(dead_end, ()))
                    ):
                        continue
                    if _is_inside_structure(graph, target) or link_barriers.HARD in ctx.barriers.find_crossings(
                        graph.coordinates[dead_end], graph.coordinates[target], own | target_ways
                    ):
                        continue
                    seen_ways |= target_ways
                    candidate_edges[("L", dead_end, target)] = [(dead_end, target, meters)]
                    if len(seen_ways) >= 3:
                        break
    return candidate_edges


def _build_extra(candidate_edges: dict[tuple, list[tuple[int, int, float]]], keys: Iterable[tuple]) -> foot_graph.Extra:
    extra: foot_graph.Extra = {}
    for key in keys:
        for start, end, meters in candidate_edges[key]:
            extra.setdefault(start, []).append((end, meters, key))
            extra.setdefault(end, []).append((start, meters, key))
    return extra


def _explain(ctx: _Ctx, pair: dict) -> dict:
    """쌍 하나의 우회를 보행 그래프와 후보로 설명해 본다.

    Returns:
        category: model(후보 없이도 OTP 보다 훨씬 짧다. OTP 쪽 제약), fixable(후보를 넣으면 짧아진다),
            unexplained(하천·철도 같은 실제 장벽이거나 영역 밖 문제), snap(출발이나 도착 근처에 보행 길이 없다).
        local0_m: 후보 없이 잰 거리. 길이 없으면 None.
        fixed_m, set: fixable 일 때 꼭 필요한 최소 후보 묶음을 넣고 잰 거리와 그 묶음.
        private: model 일 때 지난 private way.
    """
    graph = ctx.graph
    bounding_box = _compute_pair_bounding_box(pair)
    origin_snaps = graph.find_nearby_nodes(pair["o_lat"], pair["o_lon"], _SNAP_MAX_METERS)
    destination_snaps = graph.find_nearby_nodes(pair["d_lat"], pair["d_lon"], _SNAP_MAX_METERS)
    result = {"category": "unexplained", "local0_m": None, "fixed_m": None, "set": [], "private": []}
    if not origin_snaps or not destination_snaps:
        result["category"] = "snap"
        return result
    (origin_snap_meters, source), (destination_snap_meters, destination) = origin_snaps[0], destination_snaps[0]
    snap_meters = origin_snap_meters + destination_snap_meters
    otp = pair["otp_m"]
    base_meters, base_tags = foot_graph.find_shortest_path(graph, source, destination, bounding_box)
    result["local0_m"] = round(base_meters + snap_meters) if base_meters < math.inf else None
    if base_meters + snap_meters <= otp * _SHRINK and otp - (base_meters + snap_meters) >= _MIN_SAVING_METERS:
        result["category"] = "model"
        result["private"] = [tag[1] for tag in base_tags if tag[0] == "P"]
        return result
    candidate_edges = _find_candidates(ctx, bounding_box)
    all_meters, used = foot_graph.find_shortest_path(
        graph, source, destination, bounding_box, _build_extra(candidate_edges, candidate_edges)
    )
    if not (all_meters + snap_meters <= otp * _SHRINK and otp - (all_meters + snap_meters) >= _MIN_SAVING_METERS):
        return result
    keep = [tag for tag in used if tag[0] in ("R", "L")]
    for candidate_key in list(keep):
        trial = [other for other in keep if other != candidate_key]
        trial_meters, _ = foot_graph.find_shortest_path(
            graph, source, destination, bounding_box, _build_extra(candidate_edges, trial)
        )
        if trial_meters <= all_meters + _KEEP_SLACK_METERS:
            keep = trial
    kept_meters, _ = foot_graph.find_shortest_path(
        graph, source, destination, bounding_box, _build_extra(candidate_edges, keep)
    )
    result.update(category="fixable", fixed_m=round(kept_meters + snap_meters), set=keep)
    return result


def _describe(ctx: _Ctx, key: tuple) -> dict:
    """후보 설명. grade: R = 사람이 확인(폐쇄가 아직 유효할 수 있다), A = 짧고 큰길을 안 건너는 L, B = 그 밖의 L."""
    graph = ctx.graph
    if key[0] == "R":
        way = graph.ways[key[1]]
        midpoint = graph.coordinates[way.nodes[len(way.nodes) // 2]]
        return {
            "type": "R",
            "grade": "R",
            "way": way.id,
            "cycle_only": way.walk_class == foot_graph.CYCLE_ONLY,
            "highway": way.tags.get("highway", ""),
            "name": way.tags.get("name", ""),
            "foot": way.tags.get("foot", ""),
            "access": way.tags.get("access", ""),
            "edited": way.timestamp,
            "length_m": round(way.length_meters),
            "lat": round(midpoint[0], 6),
            "lon": round(midpoint[1], 6),
            "override": {"way": way.id, "tags": {"foot": "yes"}},
        }
    from_node, to_node = key[1], key[2]
    from_point, to_point = graph.coordinates[from_node], graph.coordinates[to_node]
    length_meters = foot_graph.measure_haversine_meters(*from_point, *to_point)
    crosses_road = link_barriers.ROAD in ctx.barriers.find_crossings(
        from_point, to_point, set(graph.node_ways[from_node]) | set(graph.node_ways.get(to_node, ()))
    )
    return {
        "type": "L",
        "grade": "A" if length_meters <= _SHORT_LINK_METERS and not crosses_road else "B",
        "crosses_road": crosses_road,
        "from_node": from_node,
        "to_node": to_node,
        "length_m": round(length_meters),
        "from_way": graph.node_ways[from_node][0],
        "to_ways": graph.node_ways.get(to_node, []),
        "lat": round((from_point[0] + to_point[0]) / 2, 6),
        "lon": round((from_point[1] + to_point[1]) / 2, 6),
        "override": {"add_way": None, "nodes": [from_node, to_node], "tags": {"highway": "footway"}},
    }


def _aggregate(ctx: _Ctx, flagged: list[dict], results: list[dict]) -> list[dict]:
    by_key: dict[tuple, dict] = {}
    for pair, result in zip(flagged, results, strict=True):
        if result["category"] != "fixable":
            continue
        saving = pair["otp_m"] - result["fixed_m"]
        for key in result["set"]:
            candidate = by_key.setdefault(
                key,
                _describe(ctx, key)
                | {"pairs": 0, "best_saving_m": 0, "solo": 0, "tmap_on": 0, "tmap_off": 0, "example": None},
            )
            candidate["pairs"] += 1
            if len(result["set"]) == 1:
                candidate["solo"] += 1
            if saving > candidate["best_saving_m"]:
                candidate["best_saving_m"] = round(saving)
                candidate["example"] = {
                    "o": [pair["o_lat"], pair["o_lon"], pair["o_name"]],
                    "d": [pair["d_lat"], pair["d_lon"], pair["d_name"]],
                    "otp_m": round(pair["otp_m"]),
                    "fixed_m": result["fixed_m"],
                    "set_size": len(result["set"]),
                }
            if pair.get("tmap_line"):
                candidate["tmap_on" if is_on_tmap(ctx.graph, key, pair["tmap_line"]) else "tmap_off"] += 1
    return sorted(by_key.values(), key=lambda entry: (-entry["pairs"] * entry["best_saving_m"], entry["length_m"]))


def _format_candidate_row(candidate: dict) -> str:
    """후보 하나의 마크다운 표 행."""
    if candidate["type"] == "R":
        osm = f"[way {candidate['way']}](https://www.openstreetmap.org/way/{candidate['way']})"
        tag = (
            f"{candidate['highway']} {candidate['name']} "
            f"foot={candidate['foot'] or '-'} access={candidate['access'] or '-'}"
        )
        if candidate["cycle_only"]:
            tag += " (보행 표시 없는 자전거길)"
    else:
        osm = (
            f"[node {candidate['from_node']}](https://www.openstreetmap.org/node/{candidate['from_node']}) → "
            f"[node {candidate['to_node']}](https://www.openstreetmap.org/node/{candidate['to_node']})"
        )
        tag = f"way {candidate['from_way']} 끝 → way {','.join(map(str, candidate['to_ways']))}"
        if candidate["crosses_road"]:
            tag += " (큰길 가로지름)"
    tmap_text = (
        f"{candidate['tmap_on']}/{candidate['tmap_off']}" if candidate["tmap_on"] or candidate["tmap_off"] else "-"
    )
    return (
        f"| {candidate['grade']} | {osm} | {tag} | {candidate['length_m']} | {candidate.get('edited', '')} | "
        f"{candidate['pairs']} | {candidate['solo']} | {candidate['best_saving_m']} | {tmap_text} | "
        f"{candidate['lat']},{candidate['lon']} |"
    )


def _write_markdown(
    path: str, flagged: list[dict], results: list[dict], ranked_candidates: list[dict], top: int = 60
) -> None:
    category_counts: dict[str, int] = {}
    for result in results:
        category_counts[result["category"]] = category_counts.get(result["category"], 0) + 1
    private_way_counts: dict[int, int] = {}
    for result in results:
        for way_id in result["private"]:
            private_way_counts[way_id] = private_way_counts.get(way_id, 0) + 1
    lines = [
        f"# 도보 끊김 후보 ({datetime.date.today().isoformat()})",
        "",
        f"`otp/walk_audit/find_walk_gaps.py` 결과. 입력 = 도보 우회로 걸린 쌍 {len(flagged)}건.",
        "",
        "| 판정 | 쌍 | 뜻 |",
        "|---|---|---|",
        f"| fixable | {category_counts.get('fixable', 0)} | 막힌 way 다시 열기(R)·막다른 끝 잇기(L) 후보로 설명된다 |",
        f"| model | {category_counts.get('model', 0)} | 후보 없이도 OTP 보다 짧다 — OTP 쪽 제약(보행 안전 가중치·private 통과 제한) |",
        f"| unexplained | {category_counts.get('unexplained', 0)} | 하천·철도 같은 실제 장벽이거나 영역 밖 문제 |",
        f"| snap | {category_counts.get('snap', 0)} | 출발·도착 {_SNAP_MAX_METERS:.0f}m 안에 보행 길이 없다 |",
        "",
        f"## 후보 (쌍 수 × 최대 절감 순, 최대 {top}건)",
        "",
        "`단독` = 그 후보 하나로 설명된 쌍 수. TMap 열은 걸린 쌍에 TMap 경로선이 있을 때만 찬다(지남/안 지남).",
        f"등급: R = 막힌 way 다시 열기(사람 확인), A = {_SHORT_LINK_METERS:.0f}m 이하이고 큰길을 안 건너는 잇기, B = 그 밖의 잇기.",
        "",
        "| 등급 | OSM | 이름·태그 | 길이(m) | 편집일 | 쌍 | 단독 | 최대 절감(m) | TMap | 위치 |",
        "|---|---|---|---|---|---|---|---|---|---|",
    ]
    lines += [_format_candidate_row(candidate) for candidate in ranked_candidates[:top]]
    if private_way_counts:
        lines += ["", "## model 판정 쌍이 지난 private way (많은 순, 최대 20건)", "", "| way | 쌍 |", "|---|---|"]
        lines += [
            f"| [{way_id}](https://www.openstreetmap.org/way/{way_id}) | {count} |"
            for way_id, count in sorted(private_way_counts.items(), key=lambda item: -item[1])[:20]
        ]
    with open(path, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")


def _parse_arguments() -> argparse.Namespace:
    today = datetime.date.today().isoformat()
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--pbf",
        default=os.path.join(_DATA_DIRECTORY, "seoul.osm.pbf"),
        help="patch_osm.py 를 적용한 파일이면 이미 고친 곳은 나오지 않는다",
    )
    parser.add_argument(
        "--flagged",
        default=os.path.join(_DATA_DIRECTORY, "walk-detour-flagged.json"),
        help="walk_detour_scan.py 가 고른 쌍. TMap 경로선(tmap_line)이 있으면 후보가 그 위에 있는지도 센다",
    )
    parser.add_argument(
        "--out-json", default=os.path.join(_DATA_DIRECTORY, "walk-gaps.json"), help="후보 전부와 오버라이드 초안"
    )
    parser.add_argument(
        "--out-markdown",
        default=os.path.normpath(os.path.join(_DIRECTORY, "..", "docs", "eval", f"walk-gaps-{today}.md")),
    )
    return parser.parse_args()


def main() -> int:
    arguments = _parse_arguments()
    with open(arguments.flagged, encoding="utf-8") as f:
        flagged = json.load(f)
    started_at = time.time()
    ctx = _make_ctx(foot_graph.load(arguments.pbf), link_barriers.load(arguments.pbf))
    print(
        f"그래프·장벽 {time.time() - started_at:.0f}초, 막다른 끝 {sum(map(len, ctx.dead_end_index.values()))}, "
        f"막힌 way {len(ctx.blocked)}"
    )
    started_at = time.time()
    results = []
    for i, pair in enumerate(flagged):
        results.append(_explain(ctx, pair))
        if (i + 1) % 100 == 0:
            print(f"  {i + 1}/{len(flagged)} {time.time() - started_at:.0f}초")
    ranked_candidates = _aggregate(ctx, flagged, results)
    explained_pairs = [
        {name: value for name, value in (pair | result).items() if name != "tmap_line"}
        | {"set": [list(key) for key in result["set"]]}
        for pair, result in zip(flagged, results, strict=True)
    ]
    with open(arguments.out_json, "w", encoding="utf-8") as f:
        json.dump({"candidates": ranked_candidates, "pairs": explained_pairs}, f, ensure_ascii=False, indent=1)
    _write_markdown(arguments.out_markdown, flagged, results, ranked_candidates)
    print(f"판정 {time.time() - started_at:.0f}초, 후보 {len(ranked_candidates)} → {arguments.out_markdown}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
