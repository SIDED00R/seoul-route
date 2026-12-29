"""공공데이터포털의 역사 심도 자료로 역과 노선마다 승강장 깊이와 지하 여부를 backend/internal/stationdepth/platforms.csv 에 저장한다.

깊이가 공개되지 않은 승강장은 깊이를 비우고, 노선마다 지면 높이가 크게 다른 역은 승강장 하나에 깊이를 여러 행으로 적는다. 지하인지는
OSM 선로의 터널 표시로 정한다. 언제 돌리는지는 docs/data-refresh.md 에 있다.
"""

import argparse
import csv
import math
import os
import sys
import zipfile
from collections import defaultdict
from collections.abc import Iterable, Iterator
from dataclasses import dataclass

import data_portal
from gtfs_files import read_rail_trips, read_rows

_ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
_GTFS_PATH = os.path.join(_ROOT, "otp", "data", "seoul-gtfs.zip")
_RAIL_WAYS_PATH = os.path.join(_ROOT, "otp", "data", "rail-ways.csv")
_OUTPUT_PATH = os.path.join(_ROOT, "backend", "internal", "stationdepth", "platforms.csv")

_METERS_PER_LATITUDE = 110540
_METERS_PER_LONGITUDE = 88300  # 위도 37.5도

# 서울교통공사 1~8호선과 9호선 언주~중앙보훈병원. 두 파일은 열 이름이 달라 순서로 읽는다.
_SEOUL_DATASET_IDS = ("15071319", "15100170")
_SEOUL_LINE_COLUMN = 1
_SEOUL_STATION_COLUMN = 2
_SEOUL_GROUND_COLUMN = 5
_SEOUL_DEPTH_COLUMN = 8
# 인천교통공사 인천1·2호선과 7호선 까치울~석남.
_INCHEON_DATASET_ID = "15102668"
_INCHEON_LINES = {"1": "인천1호선", "2": "인천2호선", "7": "7호선"}
# 인천 자료의 깊이는 선로까지다. 서울교통공사는 승강장이 선로보다 이만큼 높다고 보고 두 깊이를 적는다.
_PLATFORM_ABOVE_RAIL_METERS = 1.1
# 앱이 잰 깊이를 승강장 깊이와 같다고 보는 폭(app/lib/guide/deviation/platform_wait.dart 의 _depthToleranceMeters).
_DEPTH_TOLERANCE_METERS = 3.0

# 원본의 역 이름 → GTFS 부모역 이름. 이름이 바뀌었거나 원본이 줄이거나 틀리게 적은 역이다.
_STATION_NAMES = {
    "DMC": "디지털미디어시티",
    "구로디지털": "구로디지털단지",
    "당고개": "불암산",
    "동대문운동장": "동대문역사문화공원",
    "둔촌": "둔촌동",
    "뚝섬유원지": "자양",
    "미아삼거리": "미아사거리",
    "서구청": "서해구청",
    "서울역": "서울",
    "숭실대": "숭실대입구",
    "애오게": "애오개",
    "을지3가": "을지로3가",
    "을지4가": "을지로4가",
    "이수": "총신대입구",
}
# 다른 노선에 같은 이름의 다른 역이 있는 것.
_STATION_NAMES_BY_LINE = {("7호선", "광명"): "광명사거리", ("7호선", "신대방"): "신대방삼거리"}

# rail-ways.csv 의 노선 ref → GTFS 노선 이름. 1~9호선은 숫자라 적지 않는다.
_LINES_BY_REFERENCE = {
    "AREX": "공항철도",
    "GTX-A": "GTX-A",
    "I2": "인천2호선",
    "Silim": "신림선",
    "U": "의정부경전철",
    "W": "우이신설경전철",
    "경강": "경강선",
    "경의·중앙": "경의중앙선",
    "경춘": "경춘선",
    "공항철도": "공항철도",
    "김포 골드라인": "김포도시철도",
    "서해": "서해선",
    "수인·분당": "수인분당선",
    "신분당": "신분당선",
    "용인": "용인경전철",
    "인천1": "인천1호선",
}
# 승강장에서 그 노선 선로까지 이보다 멀면 선로 자료가 거기까지 없을 수 있어, 사람이 확인하도록 출력한다.
_FAR_TRACK_METERS = 300
# OSM 터널 표시와 실제가 다른 승강장. 국가철도공단 자료와 위키백과로 확인했다.
_UNDERGROUND_OVERRIDES = {
    ("광명", "1호선"): True,  # 지붕 덮인 지하 승강장
    ("사리", "수인분당선"): True,  # 반지하
    ("신촌", "경의중앙선"): False,  # 선로 위를 건물이 덮은 지상역
    ("초월", "경강선"): True,  # 반지하
}


@dataclass(frozen=True)
class _Platform:
    """한 역에서 한 노선이 서는 승강장. station 은 GTFS 부모역 이름이다."""

    station: str
    line: str
    latitude: float
    longitude: float


@dataclass(frozen=True)
class _Track:
    points: tuple[tuple[float, float], ...]
    underground: bool


def _load_platforms() -> list[_Platform]:
    with zipfile.ZipFile(_GTFS_PATH) as archive:
        line_by_trip = read_rail_trips(archive)
        stops = {row["stop_id"]: row for row in read_rows(archive, "stops.txt")}
        served = {
            (row["stop_id"], line_by_trip[row["trip_id"]])
            for row in read_rows(archive, "stop_times.txt")
            if row["trip_id"] in line_by_trip
        }
    platforms = {}
    for stop_id, line in sorted(served):
        stop = stops[stop_id]
        station = stops.get(stop["parent_station"], stop)["stop_name"]
        platforms[station, line] = _Platform(station, line, float(stop["stop_lat"]), float(stop["stop_lon"]))
    return [platforms[key] for key in sorted(platforms)]


def read_seoul_depths(text: str) -> dict[tuple[str, str], float]:
    """서울교통공사 자료의 (역 이름, 노선) → 승강장 깊이(m). 지상보다 높은 승강장은 음수다."""
    return {key: float(row[_SEOUL_DEPTH_COLUMN]) for key, row in _read_seoul_rows(text)}


def read_seoul_grounds(text: str) -> dict[tuple[str, str], float]:
    """서울교통공사 자료의 (역 이름, 노선) → 지반고(m). 지반고가 "-" 인 역은 뺀다."""
    return {
        key: float(row[_SEOUL_GROUND_COLUMN])
        for key, row in _read_seoul_rows(text)
        if row[_SEOUL_GROUND_COLUMN].strip() != "-"
    }


def _read_seoul_rows(text: str) -> Iterator[tuple[tuple[str, str], list[str]]]:
    header, *rows = csv.reader(text.splitlines())
    if (
        len(header) <= _SEOUL_DEPTH_COLUMN
        or header[_SEOUL_GROUND_COLUMN] != "지반고"
        or "깊이" not in header[_SEOUL_DEPTH_COLUMN]
        or "선로" in header[_SEOUL_DEPTH_COLUMN]
    ):
        raise SystemExit(f"서울교통공사 역사 심도 자료의 열 구성이 바뀜: {header}")
    for row in rows:
        line = f"{row[_SEOUL_LINE_COLUMN].strip()}호선"
        yield (_to_station(row[_SEOUL_STATION_COLUMN], line), line), row


def read_incheon_depths(text: str) -> dict[tuple[str, str], float]:
    """인천교통공사 자료의 (역 이름, 노선) → 지하 승강장 깊이(m).

    지상역은 무엇의 높이인지 알 수 없어 뺀다. 반지하인 운연역도 지상 7.8m 로 적혀 있다.
    """
    rows = csv.DictReader(text.splitlines())
    if missing := {"호선", "역 명", "심도및높이", "비고"} - set(rows.fieldnames or ()):
        raise SystemExit(f"인천교통공사 역사 심도 자료에 없는 열: {sorted(missing)}")
    depths = {}
    for row in rows:
        if row["비고"].strip() != "지하":
            continue
        line = _INCHEON_LINES[row["호선"].strip()]
        depths[_to_station(row["역 명"], line), line] = float(row["심도및높이"]) - _PLATFORM_ABOVE_RAIL_METERS
    return depths


def _to_station(name: str, line: str) -> str:
    name = name.split("(")[0].replace(" ", "")
    return _STATION_NAMES_BY_LINE.get((line, name)) or _STATION_NAMES.get(name, name)


def _load_tracks() -> dict[str, list[_Track]]:
    points = defaultdict(list)
    underground = {}
    with open(_RAIL_WAYS_PATH, encoding="utf-8") as f:
        for row in csv.DictReader(f):
            key = row["ref"], row["way_id"]
            points[key].append((float(row["lat"]), float(row["lon"])))
            underground[key] = row["surface"] == "0"
    tracks = defaultdict(list)
    for key, way_points in points.items():
        line = _LINES_BY_REFERENCE.get(key[0], f"{key[0]}호선")
        tracks[line].append(_Track(tuple(way_points), underground[key]))
    return tracks


def _is_underground(platform: _Platform, tracks: Iterable[_Track]) -> bool:
    key = platform.station, platform.line
    if key in _UNDERGROUND_OVERRIDES:
        return _UNDERGROUND_OVERRIDES[key]
    here = platform.latitude, platform.longitude
    meters, underground = min((_measure_track_meters(here, track), track.underground) for track in tracks)
    if meters > _FAR_TRACK_METERS:
        level = "지하" if underground else "지상"
        print(f"  선로가 {meters:.0f}m 떨어져 확인할 곳: {platform.station} {platform.line} ({level})")
    return underground


def _measure_track_meters(here: tuple[float, float], track: _Track) -> float:
    segments = zip(track.points, track.points[1:], strict=False)
    return min((_measure_segment_meters(here, start, end) for start, end in segments), default=math.inf)


def _measure_segment_meters(here: tuple[float, float], start: tuple[float, float], end: tuple[float, float]) -> float:
    (start_x, start_y), (end_x, end_y) = (
        ((point[1] - here[1]) * _METERS_PER_LONGITUDE, (point[0] - here[0]) * _METERS_PER_LATITUDE)
        for point in (start, end)
    )
    along_x, along_y = end_x - start_x, end_y - start_y
    length_squared = along_x**2 + along_y**2
    ratio = -(start_x * along_x + start_y * along_y) / length_squared if length_squared else 0
    ratio = max(0, min(1, ratio))
    return math.hypot(start_x + ratio * along_x, start_y + ratio * along_y)


def _fetch_depths() -> dict[tuple[str, str], list[float]]:
    depths, grounds = {}, {}
    for dataset_id in _SEOUL_DATASET_IDS:
        with data_portal.open_current_file(dataset_id) as response:
            text = response.read().decode("cp949")
        depths |= read_seoul_depths(text)
        grounds |= read_seoul_grounds(text)
    with data_portal.open_current_file(_INCHEON_DATASET_ID) as response:
        depths |= read_incheon_depths(response.read().decode("cp949"))
    return list_entrance_depths(depths, grounds)


def list_entrance_depths(
    depths: dict[tuple[str, str], float], grounds: dict[tuple[str, str], float]
) -> dict[tuple[str, str], list[float]]:
    """승강장마다 그 노선 출입구에서 잰 깊이와, 지면 높이가 앱의 허용폭 넘게 다른 다른 노선 출입구에서 잰 깊이(m)."""
    lines_by_station = defaultdict(list)
    for station, line in grounds:
        lines_by_station[station].append(line)
    entrance_depths = {}
    for key, depth_meters in depths.items():
        ground_meters = grounds.get(key)
        other_lines = [] if ground_meters is None else lines_by_station[key[0]]
        rises = [grounds[key[0], line] - ground_meters for line in other_lines]
        others = [depth_meters + rise_meters for rise_meters in rises if abs(rise_meters) > _DEPTH_TOLERANCE_METERS]
        entrance_depths[key] = [depth_meters, *others]
    return entrance_depths


def _write_platforms(
    platforms: list[_Platform], depths: dict[tuple[str, str], list[float]], tracks: dict[str, list[_Track]]
) -> None:
    unknown = {True: 0, False: 0}
    with open(_OUTPUT_PATH, "w", encoding="utf-8", newline="") as f:
        writer = csv.writer(f, lineterminator="\n")
        writer.writerow(("name", "line", "depth_meters", "underground"))
        for platform in platforms:
            underground = _is_underground(platform, tracks[platform.line])
            texts = [f"{depth_meters:.2f}" for depth_meters in depths.get((platform.station, platform.line), [])]
            if not texts:
                unknown[underground] += 1
            for text in texts or [""]:
                writer.writerow((platform.station, platform.line, text, int(underground)))
    print(f"승강장 {len(platforms)}곳 → {_OUTPUT_PATH}")
    print(f"깊이를 모르는 곳: 지하 {unknown[True]}곳, 지상 {unknown[False]}곳")


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    for path in (_GTFS_PATH, _RAIL_WAYS_PATH):
        if not os.path.exists(path):
            print(f"입력 없음: {path}", file=sys.stderr)
            return 1
    platforms = _load_platforms()
    tracks = _load_tracks()
    if missing := {platform.line for platform in platforms} - set(tracks):
        print(f"선로가 없는 노선(_LINES_BY_REFERENCE 확인): {sorted(missing)}", file=sys.stderr)
        return 1
    depths = _fetch_depths()
    if unmatched := set(depths) - {(platform.station, platform.line) for platform in platforms}:
        print(f"GTFS 에 없는 역(_STATION_NAMES 확인): {sorted(unmatched)}", file=sys.stderr)
        return 1
    _write_platforms(platforms, depths, tracks)
    return 0


if __name__ == "__main__":
    sys.exit(main())
