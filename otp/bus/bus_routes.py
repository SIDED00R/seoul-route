"""경기도와 인천 버스 노선을 서울 버스 API 와 같은 열 이름의 JSON 으로 적는다. GTFS 생성기가 세 자료를 같은 코드로 읽는다."""

import json
import os
from collections.abc import Iterable
from dataclasses import dataclass, field

# 구간 길이(m)가 이보다 짧은 구간의 버스 속도(km/h). 서울 버스 API 가 경기·인천 노선에 준 구간 속도의 중앙값이다.
# gtfsgen fetch 로 캐시를 새로 받으면 다시 잰다.
_CITY_SPEEDS = ((300, 15), (600, 17), (1000, 22), (2000, 28), (4000, 36), (float("inf"), 42))
_EXPRESS_SPEEDS = ((300, 16), (600, 18), (1000, 21), (2000, 32), (4000, 71), (float("inf"), 76))


@dataclass
class BusStop:
    station_id: str
    name: str
    latitude: str
    longitude: str
    section_meters: int  # 직전 정류장부터 길을 따라 잰 거리
    first_time: str = ""  # 이 정류장의 첫차와 막차("HH:MM"). 모르면 비운다
    last_time: str = ""
    is_turnaround: bool = False


@dataclass
class BusRoute:
    route_id: str
    name: str
    type_code: str  # 서울 버스 API 의 routeType
    is_express: bool  # 고속도로를 타는 노선. 정류장 사이가 멀면 빠르게 본다
    first_time: str  # 기점 첫차와 막차("HH:MM")
    last_time: str
    term_minutes: int
    stops: list[BusStop]
    points: list[tuple[str, str]] = field(default_factory=list)  # 길의 점(위도, 경도). 없으면 정류장을 직선으로 잇는다


def _to_api_time(clock: str) -> str:
    """ "HH:MM" 을 yyyyMMddHHmmss 로 바꾼다. 생성기는 시각만 읽으므로 날짜는 아무 값이나 된다."""
    hours, minutes = clock.split(":")
    return f"20260101{int(hours):02d}{int(minutes):02d}00"


def _to_api_stop(sequence: int, stop: BusStop, is_express: bool) -> dict[str, str]:
    speeds = _EXPRESS_SPEEDS if is_express else _CITY_SPEEDS
    return {
        "seq": str(sequence),
        "station": stop.station_id,
        "stationNm": stop.name,
        "gpsX": stop.longitude,
        "gpsY": stop.latitude,
        "fullSectDist": str(stop.section_meters),
        "sectSpd": str(next(speed for limit, speed in speeds if stop.section_meters < limit)),
        "beginTm": stop.first_time or ":",
        "lastTm": stop.last_time or ":",
        "transYn": "Y" if stop.is_turnaround else "N",
    }


def _to_api_route(route: BusRoute) -> dict[str, dict | list]:
    return {
        "route": {
            "busRouteId": route.route_id,
            "busRouteNm": route.name,
            "routeType": route.type_code,
            "stStationNm": route.stops[0].name,
            "edStationNm": route.stops[-1].name,
            "firstBusTm": _to_api_time(route.first_time),
            "lastBusTm": _to_api_time(route.last_time),
            "term": str(route.term_minutes),
        },
        "stops": [_to_api_stop(i, stop, route.is_express) for i, stop in enumerate(route.stops, start=1)],
        "path": [{"no": str(i), "gpsX": x, "gpsY": y} for i, (y, x) in enumerate(route.points, start=1)],
    }


def write_routes(path: str, routes: Iterable[BusRoute]) -> int:
    """노선을 한 줄에 하나씩 쓰고 노선 수를 돌려준다. 끝까지 쓴 뒤에 path 를 바꾸므로 실패하면 이전 파일이 남는다."""
    part = path + ".part"
    count = 0
    try:
        with open(part, "w", encoding="utf-8", newline="\n") as f:
            for route in routes:
                f.write(json.dumps(_to_api_route(route), ensure_ascii=False, separators=(",", ":")) + "\n")
                count += 1
        if not count:
            raise SystemExit("노선이 0개다. 원본의 열 구성이 바뀌었을 수 있다")
        os.replace(part, path)
    finally:
        if os.path.exists(part):
            os.remove(part)
    return count
