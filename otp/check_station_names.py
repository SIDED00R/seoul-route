"""GTFS 의 도시철도 역을 실시간 도착 API 와 OSM 의 역 목록에 대조해 빠지거나 이름이 다른 역을 보고한다.

실행: python otp/check_station_names.py
.env 의 SEOUL_SUBWAY_REALTIME_KEY 가 필요하다(1콜). 데이터는 고치지 않는다.
실시간 이름이 다른 역은 backend/internal/realtime/station_names.json 에 넣는다.
"""

import argparse
import csv
import io
import json
import math
import os
import re
import sys
import urllib.error
import urllib.request
import zipfile

_DIRECTORY = os.path.dirname(os.path.abspath(__file__))
_ROOT = os.path.dirname(_DIRECTORY)
_GTFS_PATH = os.path.join(_DIRECTORY, "data", "seoul-gtfs.zip")
_OSM_STATIONS_PATH = os.path.join(_DIRECTORY, "data", "subway-stations.csv")
_REALTIME_NAMES_PATH = os.path.join(_ROOT, "backend", "internal", "realtime", "station_names.json")
_DOTENV_PATH = os.path.join(_ROOT, ".env")
_REALTIME_URL = "http://swopenapi.seoul.go.kr/api/subway/{}/json/realtimeStationArrival/ALL"
# 이름이 달라도 이만큼 안에 우리 역이 있으면 같은 역으로 본다.
_SAME_STATION_METERS = 300.0
# 넣을 수 없다고 이미 확인한 역.
_KNOWN_MISSING_STATIONS = {
    "장흥",  # 교외선. 시간표를 주는 공개 API 가 없다
    "일영",
    "송추",
    "원릉",
    "차량기지임시승강장",  # 승객이 타는 역이 아니다
}
_KNOWN_REALTIME_NAMES = {("1002", "신도림지선")}  # 우리 GTFS 는 신도림 한 역이라 본선과 지선 이름을 나눠 물을 수 없다


def _strip_line_name(name: str) -> str:
    return name.split("(")[0].strip()


def _make_comparable(name: str) -> str:
    letters = re.sub(r"[^0-9A-Za-z가-힣]", "", _strip_line_name(name))
    return letters.removesuffix("역") if len(letters) > 2 else letters


def _measure_distance_meters(latitude1: float, longitude1: float, latitude2: float, longitude2: float) -> float:
    """역 사이 수 km 안에서 쓰는 평면 근사."""
    north = math.radians(latitude2 - latitude1)
    east = math.radians(longitude2 - longitude1) * math.cos(math.radians(latitude1))
    return 6371000 * math.hypot(north, east)


def _load_platforms(path: str) -> list[tuple[str, float, float]]:
    """GTFS 도시철도 승강장의 (이름, 위도, 경도)."""
    with zipfile.ZipFile(path) as archive:
        rows = csv.DictReader(io.TextIOWrapper(archive.open("stops.txt"), "utf-8-sig"))
        return [
            (row["stop_name"], float(row["stop_lat"]), float(row["stop_lon"]))
            for row in rows
            if row["stop_id"].startswith("RS_")
        ]


def _find_unmatched_realtime_names(
    arrivals: list[dict], platform_names: set[str], names: dict[str, dict[str, str]]
) -> list[str]:
    """실시간 API 의 역 중 우리가 어느 이름으로도 묻지 않는 역 "역이름(노선 코드)". 그 역은 도착 정보가 늘 비어 있다."""
    unmatched = set()
    for line, station in {(row["subwayId"], row["statnNm"]) for row in arrivals} - _KNOWN_REALTIME_NAMES:
        line_names = names.get(line, {})
        if station not in {line_names.get(name, name) for name in platform_names}:
            unmatched.add(f"{station}({line})")
    return sorted(unmatched)


def _find_missing_osm_stations(osm_path: str, platforms: list[tuple[str, float, float]]) -> list[str]:
    platform_names = {_make_comparable(name) for name, _, _ in platforms}
    missing = set()
    with open(osm_path, encoding="utf-8") as f:
        for row in csv.DictReader(f):
            latitude, longitude = float(row["lat"]), float(row["lon"])
            if (
                _make_comparable(row["name"]) in platform_names
                or _strip_line_name(row["name"]) in _KNOWN_MISSING_STATIONS
            ):
                continue
            nearest = min(_measure_distance_meters(latitude, longitude, *platform[1:]) for platform in platforms)
            if nearest > _SAME_STATION_METERS:
                missing.add(row["name"] or f"이름 없음({latitude},{longitude})")
    return sorted(missing)


def _load_key(path: str) -> str:
    with open(path, encoding="utf-8") as f:
        for line in f:
            name, _, value = line.partition("=")
            if name == "SEOUL_SUBWAY_REALTIME_KEY" and (value := value.strip().strip("'\"")):
                return value
    raise SystemExit("SEOUL_SUBWAY_REALTIME_KEY 가 .env 에 없다")


def _fetch_arrivals(key: str) -> list[dict]:
    try:
        with urllib.request.urlopen(_REALTIME_URL.format(key), timeout=60) as response:
            body = json.load(response)
    except urllib.error.HTTPError as e:
        raise SystemExit(f"실시간 도착 API 조회 실패: HTTP {e.code}") from None  # 원문 오류에는 키가 든 URL 이 있다
    except (OSError, ValueError) as e:
        raise SystemExit(f"실시간 도착 API 조회 실패: {type(e).__name__}") from None
    if not body.get("realtimeArrivalList"):
        raise SystemExit(f"실시간 도착 API 가 열차를 주지 않았다: {body.get('errorMessage', body)}")
    return body["realtimeArrivalList"]


def main() -> int:
    argparse.ArgumentParser(description=__doc__.splitlines()[0]).parse_args()
    platforms = _load_platforms(_GTFS_PATH)
    with open(_REALTIME_NAMES_PATH, encoding="utf-8") as f:
        realtime_names = json.load(f)
    missing = _find_missing_osm_stations(_OSM_STATIONS_PATH, platforms)
    arrivals = _fetch_arrivals(_load_key(_DOTENV_PATH))
    unmatched = _find_unmatched_realtime_names(
        arrivals, {_strip_line_name(name) for name, _, _ in platforms}, realtime_names
    )
    # deploy/refresh 가 '확인할 역' 줄을 읽어 경고로 남긴다.
    if missing:
        print(f"확인할 역: OSM 에 있고 GTFS 에 없음 {len(missing)}곳 — {', '.join(missing)}")
    if unmatched:
        print(f"확인할 역: 실시간 도착 이름이 우리와 다름 {len(unmatched)}곳 — {', '.join(unmatched)}")
    station_count = len({(row["subwayId"], row["statnNm"]) for row in arrivals})
    print(f"승강장 {len(platforms)}곳을 실시간 역 {station_count}곳과 OSM 역에 대조")
    return 0


if __name__ == "__main__":
    sys.exit(main())
