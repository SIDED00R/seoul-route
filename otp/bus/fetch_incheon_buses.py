"""인천 버스 노선을 받아 incheon-buses.jsonl 로 저장한다. 길 모양은 없다.

운행 시간과 배차 간격은 인천시 누리집의 노선현황 엑셀, 정류장 순서는 공공데이터포털 노선별 정류장 현황, 좌표는 국토교통부
전국 버스정류장 위치에서 읽는다. 셋 다 키가 없다. 엑셀을 읽으려면 openpyxl 이 필요하다.
"""

import argparse
import csv
import io
import os
import re
import sys
import urllib.request
from collections import defaultdict

import data_portal
import openpyxl

from bus.bus_routes import BusRoute, BusStop, write_routes

_BOARD_URL = "https://www.incheon.go.kr/traffic/TR060002"
_ATTACHMENT_URL = "https://www.incheon.go.kr/comm/getFile?srvcId=BBSTY1&upperNo={}&fileTy=ATTACH&fileNo=1"
_STOP_ORDERS_ID = "15048265"
_STOP_LOCATIONS_ID = "15067528"
_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "incheon-buses.jsonl")
_TYPE_CODE = "7"
_EXPRESS_KINDS = {"광역", "광역급행", "직행좌석", "좌석"}
_MONTHS = ("Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")
_SCHEDULE_HEADER = {0: "노선유형", 1: "노선번호", 3: "기점", 6: "첫차시간", 7: "막차시간", 12: "배차간격최소(분)"}

_Location = tuple[str, str]  # 위도, 경도


def _open(url: str) -> bytes:
    request = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"})
    with urllib.request.urlopen(request, timeout=120) as response:
        return response.read()


def _download_schedule() -> bytes:
    """자료실 첫 쪽에서 가장 최근의 노선현황 글을 찾아 첨부 엑셀을 받는다."""
    page = re.sub(r"<!--.*?-->", "", _open(_BOARD_URL).decode("utf-8", "replace"), flags=re.DOTALL)
    match = re.search(r'TR060002/(\d+)">\s*인천시 시내버스 노선현황', page)
    if not match:
        raise SystemExit(f"인천시 자료실에서 노선현황 글을 찾지 못함: {_BOARD_URL}")
    return _open(_ATTACHMENT_URL.format(match.group(1)))


def _read_portal_rows(dataset_id: str) -> list[dict[str, str]]:
    with data_portal.open_current_file(dataset_id) as response:
        content = response.read()
    try:
        text = content.decode("utf-8-sig")
    except UnicodeDecodeError:
        text = content.decode("cp949")
    return list(csv.DictReader(io.StringIO(text)))


def restore_route_number(text: str) -> str:
    """엑셀이 날짜로 바꿔 버린 노선 번호를 되돌린다: "02월 01일" → "2-1", "01월 16일" → "16-1", "Jan-43" → "43-1"."""
    if match := re.fullmatch(r"(\d+)월 (\d+)일", text):
        month, day = int(match.group(1)), int(match.group(2))
        return f"{month}-{day}" if day <= 12 else f"{day}-{month}"
    if match := re.fullmatch(r"([A-Z][a-z]{2})-(\d+)", text):
        return f"{match.group(2)}-{_MONTHS.index(match.group(1)) + 1}"
    return text


def read_schedules(content: bytes) -> dict[str, tuple[str, str, str, int]]:
    """노선 번호 → (노선 유형, 기점 첫차, 기점 막차, 배차 간격(분)). 셋 중 하나라도 없는 노선은 뺀다."""
    sheet = openpyxl.load_workbook(io.BytesIO(content), data_only=True, read_only=True)["운행계통"]
    rows = [["" if cell is None else str(cell) for cell in row] for row in sheet.iter_rows(values_only=True)]
    top = next((i for i, row in enumerate(rows) if re.sub(r"\s", "", row[0]) == "노선유형"), None)
    if top is None:
        raise SystemExit("노선현황 엑셀에서 머리줄을 찾지 못함")
    header = [re.sub(r"\s", "", upper + lower) for upper, lower in zip(rows[top], rows[top + 1], strict=True)]
    if any(name not in header[i] for i, name in _SCHEDULE_HEADER.items()):
        raise SystemExit(f"노선현황 엑셀의 열 구성이 바뀜: {header}")
    schedules = {}
    for row in rows[top + 2 :]:
        number = re.sub(r"\s|\(.*?\)", "", row[1])
        first, last = (re.match(r"\d{1,2}:\d{2}", row[i].strip()) for i in (6, 7))  # "기점\n종점" 순서로 적혀 있다
        terms = [int(row[i]) for i in (12, 13) if row[i].isdigit() and int(row[i])]
        if number and first and last and terms:
            schedules[number] = (row[0], first.group(), last.group(), round(sum(terms) / len(terms)))
    return schedules


class StopLocations:
    """정류장 ID 나 짧은 번호로 좌표를 찾는다. 구가 나뉘며 ID 가 바뀐 정류장이 있어 번호로도 찾는다."""

    def __init__(self, rows: list[dict[str, str]]):
        self._by_id: dict[str, _Location] = {}
        self._by_number: dict[str, list[_Location]] = defaultdict(list)
        for row in rows:
            location = row["위도"], row["경도"]
            self._by_id[row["정류장번호"]] = location
            if row["정류장번호"].startswith("ICB"):
                self._by_number[row["모바일단축번호"].strip()].append(location)

    def find(self, station_id: str, number: str) -> _Location | None:
        prefix = {"1": "ICB" if station_id.startswith("16") else "SEB", "2": "GGB"}.get(station_id[:1], "ICB")
        if location := self._by_id.get(prefix + station_id):
            return location
        candidates = self._by_number.get(number.strip().zfill(5), [])
        return candidates[0] if len(candidates) == 1 else None


def build_stops(rows: list[dict[str, str]], locations: StopLocations) -> list[BusStop]:
    """노선 하나의 정류장을 순서대로 만든다.

    좌표를 모르는 정류장은 빼고 그 거리를 다음 정류장에 더한다. 그곳이 회차 지점이면 앞 정류장을 회차 지점으로 둔다.
    원본에는 정류장마다 같은 행이 연달아 두 번 든 노선이 있어 앞 행과 정류장이 같은 행은 뺀다.
    """
    rows = sorted(rows, key=lambda row: int(row["순번"]))
    rows = [
        row
        for previous, row in zip([None, *rows], rows, strict=False)
        if not previous or row["정류소아이디"] != previous["정류소아이디"]
    ]
    stops, skipped_meters = [], 0
    for row, next_row in zip(rows, [*rows[1:], None], strict=True):
        meters = skipped_meters + int(row["정류소구간거리"] or 0)
        location = locations.find(row["정류소아이디"], row["정류소번호"])
        is_turnaround = bool(next_row) and row["상_하행"] == "상행" and next_row["상_하행"] == "하행"
        if not location:
            skipped_meters = meters
            if is_turnaround and stops:
                stops[-1].is_turnaround = True
            continue
        skipped_meters = 0
        stops.append(BusStop(row["정류소아이디"], row["정류소명"], *location, meters, is_turnaround=is_turnaround))
    return stops


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    schedules = read_schedules(_download_schedule())
    locations = StopLocations(_read_portal_rows(_STOP_LOCATIONS_ID))
    rows_by_route = defaultdict(list)
    for row in _read_portal_rows(_STOP_ORDERS_ID):
        rows_by_route[row["노선아이디"]].append(row)
    routes, found = [], set()
    for route_id, rows in rows_by_route.items():
        number = restore_route_number(rows[0]["노선번호"])
        stops = build_stops(rows, locations)
        if number not in schedules or len(stops) < 2:
            continue
        kind, first, last, term_minutes = schedules[number]
        found.add(number)
        routes.append(BusRoute(route_id, number, _TYPE_CODE, kind in _EXPRESS_KINDS, first, last, term_minutes, stops))
    count = write_routes(_OUTPUT_PATH, routes)
    print(f"인천 버스 노선 {count}개(운행 시간을 모르는 {len(rows_by_route) - count}개 제외) → {_OUTPUT_PATH}")
    if missing := sorted(set(schedules) - found):
        print(f"정류장 순서가 없는 노선 {len(missing)}개: {', '.join(missing)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
