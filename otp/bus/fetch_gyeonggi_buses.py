"""경기도 버스 노선을 받아 gyeonggi-buses.jsonl(노선, 정류장, 길 모양)로 저장한다.

경기버스정보가 날마다 새로 올리는 기반정보 파일을 쓴다(키 없음). 노선 API 는 노선마다 불러야 해 하루 한도에 걸린다.
"""

import argparse
import os
import sys
import urllib.error
import urllib.request
from collections import defaultdict
from collections.abc import Iterator
from datetime import date, timedelta

from bus.bus_routes import BusRoute, BusStop, write_routes

_FILE_URL = "http://openapi.gbis.go.kr/ws/download?{}{:%Y%m%d}.txt"
_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "gyeonggi-buses.jsonl")
_TYPE_CODE = "8"
# ROUTE_TP: 11 직행좌석, 12 좌석, 14 광역급행, 21·22 농어촌 직행좌석, 51~53 공항
_EXPRESS_KINDS = {"11", "12", "14", "21", "22", "51", "52", "53"}
# 43 시외버스와 50 호출 버스(똑버스)는 정류장에서 바로 탈 수 없다. 이름으로만 알 수 있는 예약 버스 등은 GTFS 생성기가 뺀다
# (gtfs/internal/build/area_buses.go).
_EXCLUDED_KINDS = {"43", "50"}
_STATION_POINT = "1"  # routeline LOCATION_TP: 정류장 자리의 점
# 노선마다 센 정류장 가운데 위치를 모르는 것의 비율이 이보다 크면 위치 파일이 덜 만들어진 것으로 본다. 측정 없이 정한 값이라
# 온전한 파일이 걸리면 그때의 비율을 보고 다시 정한다.
_MAXIMUM_UNKNOWN_STOP_SHARE = 0.01
_MAXIMUM_LISTED_COUNT = 10

_Row = dict[str, str]


def _read_file(name: str) -> str:
    """기반정보 파일 하나를 받는다. 오늘 파일이 아직 없으면 빈 응답이 오므로 어제 파일을 받는다."""
    for day in (date.today(), date.today() - timedelta(days=1)):
        try:
            with urllib.request.urlopen(_FILE_URL.format(name, day), timeout=120) as response:
                content = response.read()
        except urllib.error.HTTPError as e:
            print(f"경기 버스 {name} {day} 파일: HTTP {e.code}", file=sys.stderr)
            continue
        if content:
            return content.decode("utf-8-sig")
    raise SystemExit(f"경기 버스 {name} 파일을 받지 못함")


def parse_rows(content: str, columns: tuple[str, ...]) -> Iterator[_Row]:
    """행은 ^ 로, 열은 | 로 나뉜 기반정보 파일을 읽는다. columns 가 머리줄에 없으면 형식이 바뀐 것으로 보고 멈춘다."""
    header_line, *lines = content.split("^")
    header = header_line.strip().split("|")
    if missing := [column for column in columns if column not in header]:
        raise SystemExit(f"열 구성이 바뀜: {missing} 없음 ({header})")
    for line in lines:
        values = line.strip().split("|")
        if len(values) > 1:
            yield dict(zip(header, values, strict=False))


def _read_term_minutes(row: _Row) -> int:
    """평시 배차 간격(분). 없으면 출퇴근 때 간격이고, 둘 다 없으면 0 이다."""
    for column in ("NPEEK_ALLOC", "PEEK_ALLOC"):
        if row[column].isdigit() and int(row[column]):
            return int(row[column])
    return 0


def is_usable(row: _Row) -> bool:
    """시외버스와 호출 버스가 아니고 첫차와 막차, 배차 간격을 아는 노선인지."""
    has_hours = bool(row["UP_FIRST_TIME"] and row["UP_LAST_TIME"]) and row["UP_FIRST_TIME"] != row["UP_LAST_TIME"]
    return row["ROUTE_TP"] not in _EXCLUDED_KINDS and has_hours and _read_term_minutes(row) > 0


def _pair_known_stops(
    stop_rows: list[_Row], point_rows: list[_Row], locations: dict[str, _Row]
) -> list[tuple[_Row, _Row]]:
    """정류장을 길 모양의 정류장 점과 순서대로 짝짓는다. locations 에 없는 정류장은 뺀다."""
    stop_rows = sorted(stop_rows, key=lambda stop_row: int(stop_row["STA_ORDER"]))
    marks = [point_row for point_row in point_rows if point_row["LOCATION_TP"] == _STATION_POINT]
    if [mark["LOCATION_ID"] for mark in marks] != [stop_row["STATION_ID"] for stop_row in stop_rows]:
        raise ValueError("길 모양의 정류장이 정류장 순서와 다르다")
    known = [pair for pair in zip(stop_rows, marks, strict=True) if pair[0]["STATION_ID"] in locations]
    if len(known) < 2:
        raise ValueError("위치를 아는 정류장이 둘보다 적다")
    return known


def build_route(row: _Row, stop_rows: list[_Row], point_rows: list[_Row], locations: dict[str, _Row]) -> BusRoute:
    """노선 하나를 만든다. 정류장 사이 거리는 길 모양의 정류장 점에 적힌 누적 거리로 잰다.

    정류장과 길 모양으로 노선을 만들 수 없으면 ValueError 를 던진다. 기점의 위치를 몰라 빼면 첫차와 막차가 첫 구간 소요만큼
    이르고, 다음 정류장이 멀면 가는 방향의 경로선이 없다.
    """
    point_rows = sorted(point_rows, key=lambda point_row: int(point_row["LOCATION_SEQ"]))
    known = _pair_known_stops(stop_rows, point_rows, locations)
    stops, previous_meters = [], int(known[0][1]["SUM_LENGTH"])
    for stop_row, mark in known:
        meters = int(mark["SUM_LENGTH"])
        location = locations[stop_row["STATION_ID"]]
        stops.append(
            BusStop(
                station_id=stop_row["STATION_ID"],
                name=location["STATION_NM"],
                latitude=location["Y"],
                longitude=location["X"],
                section_meters=meters - previous_meters,
            )
        )
        previous_meters = meters
    outbound_count = sum(stop_row["UPDOWN"] == "정" for stop_row, _ in known)
    if 0 < outbound_count < len(stops):
        stops[outbound_count - 1].is_turnaround = True
        # 되돌아오는 차의 첫차와 막차는 회차 지점 다음 정류장에 적는다. 회차 지점에 적으면 가는 방향까지 좁아진다. 모르는 노선은
        # 둘 다 비었거나 "00:00" 이라(실측) 다를 때만 적는다.
        if row["DOWN_FIRST_TIME"] != row["DOWN_LAST_TIME"]:
            stops[outbound_count].first_time = row["DOWN_FIRST_TIME"]
            stops[outbound_count].last_time = row["DOWN_LAST_TIME"]
    return BusRoute(
        route_id=row["ROUTE_ID"],
        name=row["ROUTE_NM"],
        type_code=_TYPE_CODE,
        is_express=row["ROUTE_TP"] in _EXPRESS_KINDS,
        first_time=row["UP_FIRST_TIME"],
        last_time=row["UP_LAST_TIME"],
        term_minutes=_read_term_minutes(row),
        stops=stops,
        points=[(point_row["Y"], point_row["X"]) for point_row in point_rows],
    )


def _group_by_route(rows: Iterator[_Row], route_ids: set[str]) -> dict[str, list[_Row]]:
    rows_by_route = defaultdict(list)
    for row in rows:
        if row["ROUTE_ID"] in route_ids:
            rows_by_route[row["ROUTE_ID"]].append(row)
    return rows_by_route


def _build_routes(
    rows: list[_Row],
    stops: dict[str, list[_Row]],
    points: dict[str, list[_Row]],
    locations: dict[str, _Row],
) -> Iterator[BusRoute]:
    """노선을 차례로 만든다. 만들 수 없는 노선은 건너뛰고 끝에 경고로 적는다."""
    rejected = []
    for row in rows:
        try:
            yield build_route(row, stops[row["ROUTE_ID"]], points[row["ROUTE_ID"]], locations)
        except ValueError as e:
            rejected.append(f"{row['ROUTE_NM']}({row['ROUTE_ID']}): {e}")
    if rejected:
        _warn(f"만들지 못해 뺀 노선 {len(rejected)}개", rejected)


def _find_unknown_stops(
    rows: list[_Row], stops: dict[str, list[_Row]], locations: dict[str, _Row]
) -> dict[str, list[str]]:
    """위치를 모르는 정류장마다 그곳을 지나는 노선의 이름. 한 노선이 두 번 지나면 두 번 적는다."""
    names = defaultdict(list)
    for row in rows:
        for stop_row in stops[row["ROUTE_ID"]]:
            if stop_row["STATION_ID"] not in locations:
                names[stop_row["STATION_ID"]].append(row["ROUTE_NM"])
    return names


def _warn(message: str, items: list[str]) -> None:
    """월간 갱신(deploy/refresh)이 '경고:' 로 시작하는 줄을 읽어 알린다."""
    more = " 등" if len(items) > _MAXIMUM_LISTED_COUNT else ""
    print(f"경고: {message}: {', '.join(items[:_MAXIMUM_LISTED_COUNT])}{more}")


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    route_columns = ("ROUTE_ID", "ROUTE_NM", "ROUTE_TP", "UP_FIRST_TIME", "UP_LAST_TIME", "DOWN_FIRST_TIME")
    route_columns += ("DOWN_LAST_TIME", "PEEK_ALLOC", "NPEEK_ALLOC")
    every_row = list(parse_rows(_read_file("route"), route_columns))
    rows = [row for row in every_row if is_usable(row)]
    route_ids = {row["ROUTE_ID"] for row in rows}
    stations = parse_rows(_read_file("station"), ("STATION_ID", "STATION_NM", "X", "Y"))
    locations = {station["STATION_ID"]: station for station in stations}
    stop_columns = ("ROUTE_ID", "STATION_ID", "UPDOWN", "STA_ORDER")
    stops = _group_by_route(parse_rows(_read_file("routestation"), stop_columns), route_ids)
    point_columns = ("ROUTE_ID", "LOCATION_SEQ", "LOCATION_TP", "LOCATION_ID", "SUM_LENGTH", "X", "Y")
    points = _group_by_route(parse_rows(_read_file("routeline"), point_columns), route_ids)
    rows = [row for row in rows if len(stops[row["ROUTE_ID"]]) > 1]
    visit_count = sum(len(stops[row["ROUTE_ID"]]) for row in rows)
    unknown_stops = _find_unknown_stops(rows, stops, locations)
    unknown_count = sum(len(route_names) for route_names in unknown_stops.values())
    if unknown_count > visit_count * _MAXIMUM_UNKNOWN_STOP_SHARE:
        raise SystemExit(
            f"노선별 정류장 {visit_count}개 중 {unknown_count}개의 위치를 모른다. 위치 파일이 덜 만들어졌다"
        )
    if unknown_stops:
        items = [f"{station_id}({', '.join(dict.fromkeys(names))})" for station_id, names in unknown_stops.items()]
        _warn(f"위치를 몰라 뺀 정류장 {len(items)}곳", items)
    count = write_routes(_OUTPUT_PATH, _build_routes(rows, stops, points, locations))
    print(
        f"경기 버스 노선 {count}개(시외·호출 버스와 배차 정보 없는 {len(every_row) - len(rows)}개 제외) → {_OUTPUT_PATH}"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
