"""TMap 보행자 경로로 도보 우회 쌍의 거리와 경로선을 대조한다."""

import json
import math
import os
import sys
import time
import urllib.request

from environment_file import read_environment_file

from walk_audit import foot_graph

_TMAP_URL = "https://apis.openapi.sk.com/tmap/routes/pedestrian?version=1&format=json"
_NEAR_METERS = 25.0  # 후보가 TMap 경로선에서 이 거리 안이면 TMap 도 그 길로 간다고 본다
_SAMPLE_METERS = 5.0  # 막힌 way 를 TMap 선과 대조할 때 way 위에 찍는 점 간격(m)
# 막힌 way 중 TMap 선에 _NEAR_METERS 안으로 겹치는 길이가 이것(또는 way 길이의 절반) 이상이면 지난다고 본다.
_MIN_OVERLAP_METERS = 30.0


def _read_tmap_key() -> str:
    """환경변수가 비어 있지 않으면 그 값, 아니면 레포 루트 .env 의 값(백엔드 config.Load 와 같은 순서)."""
    return os.environ.get("TMAP_APP_KEY", "") or read_environment_file().get("TMAP_APP_KEY", "")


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


def _query_tmap_walk(key: str, origin: dict, destination: dict) -> tuple[float, list[tuple[float, float]]]:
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
        _TMAP_URL, json.dumps(body).encode(), {"Content-Type": "application/json", "appKey": key}
    )
    with urllib.request.urlopen(request, timeout=30) as response:
        # strict=False: 안내 문구 필드에 제어 문자가 그대로 든 응답이 있다(실측)
        return parse_tmap(json.loads(response.read().decode("utf-8"), strict=False))


def add_tmap_walks(flagged: list[dict], limit: int) -> None:
    """TMap 키가 있으면 초과 거리가 큰 순으로 limit 쌍까지 TMap 도보 거리와 경로선을 붙인다."""
    key = _read_tmap_key()
    if not key:
        print("TMAP_APP_KEY 없음 — TMap 대조를 건너뛴다", file=sys.stderr)
        return
    for pair in sorted(flagged, key=lambda pair: pair["straight_m"] - pair["otp_m"])[:limit]:
        origin, destination = {"lat": pair["o_lat"], "lon": pair["o_lon"]}, {"lat": pair["d_lat"], "lon": pair["d_lon"]}
        try:
            pair["tmap_m"], pair["tmap_line"] = _query_tmap_walk(key, origin, destination)
        except (OSError, ValueError, KeyError) as e:
            print(f"TMap 실패: {e}", file=sys.stderr)
        time.sleep(0.2)


def measure_point_line_meters(latitude: float, longitude: float, line: list[tuple[float, float]]) -> float:
    """(lat, lon) 에서 경로선(꼭짓점 목록)까지 최소 거리(m). TMap 선은 직선 구간에 꼭짓점이 드물어(실측) 선분까지 잰다."""
    if not line:
        return math.inf
    meters_per_longitude = 111_320 * math.cos(math.radians(latitude))  # 위경도 → 이 점 기준 평면 m
    meters_per_latitude = 110_540
    best = math.inf
    points = [
        ((vertex_longitude - longitude) * meters_per_longitude, (vertex_latitude - latitude) * meters_per_latitude)
        for vertex_latitude, vertex_longitude in line
    ]
    if len(points) == 1:
        return math.hypot(*points[0])
    for (start_x, start_y), (end_x, end_y) in zip(points, points[1:], strict=False):
        delta_x, delta_y = end_x - start_x, end_y - start_y
        fraction = (
            0.0
            if delta_x == delta_y == 0
            else max(0.0, min(1.0, -(start_x * delta_x + start_y * delta_y) / (delta_x * delta_x + delta_y * delta_y)))
        )
        best = min(best, math.hypot(start_x + fraction * delta_x, start_y + fraction * delta_y))
    return best


def is_on_tmap(graph: foot_graph.FootGraph, key: tuple, line: list[tuple[float, float]]) -> bool:
    """find_walk_gaps 의 후보 key 가 TMap 경로선 위에 있는지.

    L 은 양끝이 모두 _NEAR_METERS 안, R 은 way 를 _SAMPLE_METERS 간격으로 찍은 점 중 _NEAR_METERS 안인 점의 길이 합이
    min(_MIN_OVERLAP_METERS, way 길이 절반) 이상이어야 한다.
    """
    if key[0] == "L":
        return all(measure_point_line_meters(*graph.coordinates[node_id], line) <= _NEAR_METERS for node_id in key[1:])
    way = graph.ways[key[1]]
    near_meters = 0.0
    for start_node, end_node in zip(way.nodes, way.nodes[1:], strict=False):
        start_latitude, start_longitude = graph.coordinates[start_node]
        end_latitude, end_longitude = graph.coordinates[end_node]
        segment_meters = foot_graph.measure_haversine_meters(
            start_latitude, start_longitude, end_latitude, end_longitude
        )
        sample_count = max(1, int(segment_meters / _SAMPLE_METERS))
        for i in range(sample_count):
            fraction = (i + 0.5) / sample_count
            sample_latitude = start_latitude + (end_latitude - start_latitude) * fraction
            sample_longitude = start_longitude + (end_longitude - start_longitude) * fraction
            if measure_point_line_meters(sample_latitude, sample_longitude, line) <= _NEAR_METERS:
                near_meters += segment_meters / sample_count
    return near_meters >= min(_MIN_OVERLAP_METERS, way.length_meters / 2)
