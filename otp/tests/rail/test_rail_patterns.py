"""rail_patterns 검증. 실행: cd otp && python -m pytest"""

import zipfile
from pathlib import Path

from rail.rail_patterns import RailPattern, find_express_patterns, load_rail_patterns

_GTFS_FILES = {
    "routes.txt": "route_id,route_short_name,route_type\nM1,1호선,1\nB1,143,3\n",
    "trips.txt": "route_id,trip_id\nM1,local\nM1,later\nM1,express\nB1,bus\n",
    "stops.txt": "stop_id,stop_name\nS1,서울역\nS2,시청(1호선)\nS3,종각\n",
    "stop_times.txt": (
        "trip_id,arrival_time,stop_id,stop_sequence\n"
        "local,23:58:00,S1,1\nlocal,24:00:00,S2,2\nlocal,24:02:00,S3,3\n"
        "later,10:04:00,S3,30\nlater,10:00:00,S1,10\nlater,10:02:00,S2,20\n"
        "express,11:00:00,S1,1\nexpress,11:03:00,S3,2\n"
        "bus,09:00:00,S1,1\nbus,09:09:00,S3,2\n"
    ),
}


def test_load_rail_patterns_trips_with_same_stops_grouped(tmp_path: Path):
    path = tmp_path / "gtfs.zip"
    with zipfile.ZipFile(path, "w") as archive:
        for name, text in _GTFS_FILES.items():
            archive.writestr(name, text)
    patterns, index_by_trip = load_rail_patterns(str(path))
    assert patterns == [
        RailPattern("1호선", ("서울", "시청", "종각"), (0, 120, 240)),
        RailPattern("1호선", ("서울", "종각"), (0, 180)),
    ]
    assert index_by_trip == {"local": 0, "later": 0, "express": 1}


def test_find_express_patterns_reverse_loop_not_express():
    # 순환선을 거꾸로 돌면 이웃한 두 역이 바로 도는 열차에서는 한 바퀴 떨어져 있다.
    loop = (*(f"역{number}" for number in range(20)), "역0")
    patterns = [
        RailPattern("2호선", loop, ()),
        RailPattern("2호선", loop[::-1], ()),
        RailPattern("2호선", (loop[0], loop[3], loop[4], loop[7]), ()),
        RailPattern("5호선", (loop[0], loop[3], loop[4], loop[7]), ()),
    ]
    assert find_express_patterns(patterns) == {2}


def test_find_express_patterns_single_gap_is_missing_station():
    patterns = [
        RailPattern("5호선", ("화곡", "까치산", "신정", "목동", "오목교", "양평"), ()),
        RailPattern("5호선", ("화곡", "까치산", "목동", "오목교", "양평"), ()),
        RailPattern("5호선", ("화곡", "신정", "오목교"), ()),
    ]
    assert find_express_patterns(patterns) == {2}


def test_find_express_patterns_airport_nonstop_is_express():
    patterns = [
        RailPattern("공항철도", ("서울", "공덕", "홍대입구", "인천공항1터미널"), ()),
        RailPattern("공항철도", ("서울", "인천공항1터미널"), ()),
    ]
    assert find_express_patterns(patterns) == {1}


def test_find_express_patterns_station_visited_twice_not_express():
    patterns = [RailPattern("6호선", ("응암", "역촌", "불광", "구산", "응암", "새절", "증산"), ())]
    assert find_express_patterns(patterns) == set()
