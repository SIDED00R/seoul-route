"""경기도와 인천 버스 자료 읽기 검증. 받은 파일의 형식이 바뀌면 여기서 드러난다. 실행: cd otp && python -m pytest"""

import io

import openpyxl
import pytest
from bus import fetch_gyeonggi_buses, fetch_incheon_buses
from bus.bus_routes import BusStop

_ROUTE_ROW = {
    "ROUTE_ID": "200000085",
    "ROUTE_NM": "98",
    "ROUTE_TP": "13",
    "UP_FIRST_TIME": "05:00",
    "UP_LAST_TIME": "23:00",
    "DOWN_FIRST_TIME": "06:00",
    "DOWN_LAST_TIME": "23:50",
    "PEEK_ALLOC": "8",
    "NPEEK_ALLOC": "10",
}


def test_parse_rows_caret_separated_file_read_as_rows():
    assert list(fetch_gyeonggi_buses.parse_rows("A|B|^1|가|^2|나|^", ("A", "B"))) == [
        {"A": "1", "B": "가", "": ""},
        {"A": "2", "B": "나", "": ""},
    ]


def test_parse_rows_missing_column_stops():
    with pytest.raises(SystemExit, match="열 구성"):
        list(fetch_gyeonggi_buses.parse_rows("A|B|^1|가|^", ("C",)))


@pytest.mark.parametrize(
    ("change", "is_usable"),
    [
        ({}, True),
        ({"NPEEK_ALLOC": "0"}, True),
        ({"NPEEK_ALLOC": "0", "PEEK_ALLOC": "0"}, False),
        ({"ROUTE_TP": "43"}, False),
        ({"UP_LAST_TIME": ""}, False),
    ],
)
def test_is_usable_only_with_hours_and_headway_and_boardable_kind(change, is_usable):
    assert fetch_gyeonggi_buses.is_usable({**_ROUTE_ROW, **change}) is is_usable


def _build_route_inputs() -> tuple[list[dict[str, str]], list[dict[str, str]], dict[str, dict[str, str]]]:
    stop_rows = [
        {"STATION_ID": "3", "UPDOWN": "부", "STA_ORDER": "3"},
        {"STATION_ID": "1", "UPDOWN": "정", "STA_ORDER": "1"},
        {"STATION_ID": "2", "UPDOWN": "정", "STA_ORDER": "2"},
    ]
    points = [("1", "1", "0"), ("3", "", "300"), ("1", "2", "500"), ("1", "3", "900")]
    point_rows = [
        {
            "LOCATION_SEQ": str(i),
            "LOCATION_TP": kind,
            "LOCATION_ID": station,
            "SUM_LENGTH": meters,
            "X": "127",
            "Y": "37",
        }
        for i, (kind, station, meters) in enumerate(points)
    ]
    locations = {i: {"STATION_NM": f"정류장{i}", "X": f"127.{i}", "Y": f"37.{i}"} for i in "123"}
    return stop_rows, point_rows, locations


def test_build_route_stop_without_location_skipped_and_distance_added_to_next():
    stop_rows, point_rows, locations = _build_route_inputs()
    del locations["2"]

    route = fetch_gyeonggi_buses.build_route(_ROUTE_ROW, stop_rows, point_rows, locations)

    assert route.stops == [
        BusStop("1", "정류장1", "37.1", "127.1", 0, is_turnaround=True),
        BusStop("3", "정류장3", "37.3", "127.3", 900, "06:00", "23:50"),
    ]


def test_build_route_reads_distances_and_turnaround_from_station_points():
    stop_rows, point_rows, locations = _build_route_inputs()

    route = fetch_gyeonggi_buses.build_route(_ROUTE_ROW, stop_rows, point_rows, locations)

    assert route.stops == [
        BusStop("1", "정류장1", "37.1", "127.1", 0),
        BusStop("2", "정류장2", "37.2", "127.2", 500, is_turnaround=True),
        BusStop("3", "정류장3", "37.3", "127.3", 400, "06:00", "23:50"),
    ]
    assert (route.term_minutes, len(route.points)) == (10, 4)


def test_build_route_station_points_unlike_stops_raises():
    stop_rows, point_rows, locations = _build_route_inputs()
    with pytest.raises(ValueError, match="다르다"):
        fetch_gyeonggi_buses.build_route(_ROUTE_ROW, stop_rows[1:], point_rows, locations)


def test_build_route_unknown_return_times_left_blank():
    unknown_return = {**_ROUTE_ROW, "DOWN_FIRST_TIME": "00:00", "DOWN_LAST_TIME": "00:00"}
    route = fetch_gyeonggi_buses.build_route(unknown_return, *_build_route_inputs())
    assert (route.stops[2].first_time, route.stops[2].last_time) == ("", "")


@pytest.mark.parametrize(
    ("text", "number"),
    [("16-1", "16-1"), ("02월 01일", "2-1"), ("01월 16일", "16-1"), ("Jan-43", "43-1"), ("인천e음21", "인천e음21")],
)
def test_restore_route_number_text_turned_into_date_restored(text, number):
    assert fetch_incheon_buses.restore_route_number(text) == number


def _build_schedule_file(rows: list[list], first_heading: str = "첫차시간") -> bytes:
    workbook = openpyxl.Workbook()
    sheet = workbook.active
    sheet.title = "운행계통"
    sheet.append(["인천시 시내버스"])
    sheet.append(
        ["노선\n유형", "노선번호", "", "기점", "", "종점", first_heading, "막차시간", "", "", "", "", "배차간격", ""]
    )
    sheet.append(["", "", "", "", "", "", "", "", "", "", "", "", "최소(분)", "최대(분)"])
    for row in rows:
        sheet.append(row)
    buffer = io.BytesIO()
    workbook.save(buffer)
    return buffer.getvalue()


def test_read_schedules_uses_starting_stop_times_and_average_headway():
    rows = [
        ["간선", "86\n(구300)", 1, "가", "", "나", "05:00\n05:30", "22:00\n23:10", 100, 20, "", "", 10, 15],
        ["지선", "501", 1, "가", "", "나", "05:10\n05:30", "22:00\n23:10", 100, 20, "", "", "", ""],
    ]
    assert fetch_incheon_buses.read_schedules(_build_schedule_file(rows)) == {"86": ("간선", "05:00", "22:00", 12)}


def test_read_schedules_changed_heading_stops():
    with pytest.raises(SystemExit, match="열 구성"):
        fetch_incheon_buses.read_schedules(_build_schedule_file([], first_heading="운행시간"))


def _build_stops(rows: list[tuple[str, ...]]) -> list[BusStop]:
    locations = fetch_incheon_buses.StopLocations(
        [
            {"정류장번호": "ICB165000001", "모바일단축번호": "36001", "위도": "37.41", "경도": "126.71"},
            {"정류장번호": "ICB199000002", "모바일단축번호": "36002", "위도": "37.42", "경도": "126.72"},
            {"정류장번호": "SEB100000003", "모바일단축번호": "1003", "위도": "37.43", "경도": "126.73"},
        ]
    )
    columns = ("순번", "정류소아이디", "정류소번호", "정류소명", "정류소구간거리", "상_하행")
    return fetch_incheon_buses.build_stops([dict(zip(columns, row, strict=True)) for row in rows], locations)


def test_build_stops_finds_renumbered_stop_and_skips_unknown_stop_keeping_distance():
    rows = [
        ("4", "100000003", "01003", "서울 정류장", "300", "하행"),
        ("1", "165000001", "36001", "기점", "0", "상행"),
        ("2", "165000009", "39999", "모르는 정류장", "200", "상행"),
        ("3", "165000002", "36002", "번호로 찾는 정류장", "400", "상행"),
    ]
    assert _build_stops(rows) == [
        BusStop("165000001", "기점", "37.41", "126.71", 0),
        BusStop("165000002", "번호로 찾는 정류장", "37.42", "126.72", 600, is_turnaround=True),
        BusStop("100000003", "서울 정류장", "37.43", "126.73", 300),
    ]


def test_build_stops_repeated_rows_read_once_and_keep_turnaround():
    rows = [
        ("1", "165000001", "36001", "기점", "0", "상행"),
        ("2", "165000001", "36001", "기점", "0", "상행"),
        ("3", "165000002", "36002", "회차", "400", "상행"),
        ("4", "165000002", "36002", "회차", "400", "상행"),
        ("5", "100000003", "01003", "서울 정류장", "300", "하행"),
        ("6", "100000003", "01003", "서울 정류장", "300", "하행"),
    ]
    assert _build_stops(rows) == [
        BusStop("165000001", "기점", "37.41", "126.71", 0),
        BusStop("165000002", "회차", "37.42", "126.72", 400, is_turnaround=True),
        BusStop("100000003", "서울 정류장", "37.43", "126.73", 300),
    ]


def test_build_stops_unknown_turnaround_marks_previous_stop():
    rows = [
        ("1", "165000001", "36001", "기점", "0", "상행"),
        ("2", "165000009", "39999", "모르는 회차 정류장", "200", "상행"),
        ("3", "100000003", "01003", "서울 정류장", "300", "하행"),
    ]
    assert [(stop.name, stop.is_turnaround) for stop in _build_stops(rows)] == [("기점", True), ("서울 정류장", False)]
