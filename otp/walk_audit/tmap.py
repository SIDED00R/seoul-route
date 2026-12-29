"""TMap 보행자 경로로 도보 우회 쌍의 거리와 경로선을 대조한다."""

import json
import os
import sys
import time
import urllib.request

_DIRECTORY = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))  # otp/
_TMAP_URL = "https://apis.openapi.sk.com/tmap/routes/pedestrian?version=1&format=json"


def _read_dotenv_value(path: str, key: str) -> str:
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


def _read_tmap_key() -> str:
    """환경변수가 비어 있지 않으면 그 값, 아니면 레포 루트 .env 의 값(백엔드 config.Load 와 같은 순서)."""
    return os.environ.get("TMAP_APP_KEY", "") or _read_dotenv_value(
        os.path.join(os.path.dirname(_DIRECTORY), ".env"), "TMAP_APP_KEY"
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
