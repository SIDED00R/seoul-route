"""공공데이터포털의 도시철도 빠른 환승 자료를 받아, 어느 역에서 와서 어느 노선으로 갈아탈 때 몇 번째 칸-문인지 저장한다.

원본은 열차 방면을 종착역으로 적는데 서버는 직전 역으로 방향을 안다. 그래서 rail_patterns.py 의 운행 순서에서 직전 역을 찾는다.
"""

import argparse
import csv
import io
import json
import os
import sys
from collections import Counter, defaultdict
from collections.abc import Iterable
from dataclasses import dataclass

import data_portal

from rail.rail_names import normalize_station
from rail.subway_overrides import apply_transfers, load_overrides

_DATASET_ID = "15151816"
_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_PATTERNS_PATH = os.path.join(_DATA_DIRECTORY, "rail-patterns.json")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "fast-transfer.json")
_COLUMNS = (
    "철도운영기관명",
    "노선명",
    "역명",
    "종착역명",
    "환승선명",
    "환승이후역명",
    "환승기점역명",
    "차량순서",
    "차량출입문번호",
)
# 노선 이름이 수도권 노선과 같은 다른 지역 운영 기관.
_OTHER_REGIONS = ("부산교통공사", "대구교통공사")
_LINE_NAMES = {
    "경의중앙": "경의중앙선",
    "수인분당": "수인분당선",
    "경춘": "경춘선",
    "경강": "경강선",
    "우이신설": "우이신설경전철",
}
# 노선이 연장되기 전의 종착역 → 지금의 종착역. 원본은 그 역에 내리는 열차의 방면을 옛 종착역으로 적는다.
_EXTENDED_TERMINALS = {
    ("신분당선", "강남"): "신사",
    ("7호선", "부평구청"): "석남",
    ("9호선", "종합운동장"): "중앙보훈병원",
}


@dataclass(frozen=True)
class _Row:
    """원본의 한 행. terminal 은 내리는 열차의 종착역, next_station 과 next_terminal 은 갈아탄 열차의 다음 역과 종착역이다."""

    line: str
    station: str
    terminal: str
    transfer_line: str
    next_station: str
    next_terminal: str
    door: str


class _Directions:
    """종착역으로 적힌 방면을 이웃 역으로 바꾼다."""

    def __init__(self, rows: list[_Row], stations_by_line: dict[str, list[list[str]]]):
        self._stations_by_line = stations_by_line
        self._stated = defaultdict(set)
        for row in rows:
            if row.next_station and row.next_terminal:
                self._stated[row.transfer_line, row.station, row.next_terminal].add(row.next_station)

    def find_next(self, line: str, station: str, terminal: str) -> str:
        """station 에서 terminal 방면으로 떠난 열차의 다음 역. 모르면 빈 문자열."""
        return self._find_neighbor(line, station, terminal, 1)

    def find_previous(self, line: str, station: str, terminal: str) -> str:
        """station 을 지나 terminal 방면으로 가는 열차의 직전 역. 모르면 빈 문자열."""
        return self._find_neighbor(line, station, terminal, -1)

    def _find_neighbor(self, line: str, station: str, terminal: str, offset: int) -> str:
        """순환선은 양쪽 어디로 돌아도 terminal 이 나오므로 원본이 terminal 과 함께 적은 다음 역이 있으면 그쪽으로 간다.

        원본이 나온 뒤 사이에 새 역이 생기기도 해서, 그 역까지 가장 적게 서는 열차를 본다.
        """
        stated = self._stated[line, station, terminal]
        target = next(iter(stated)) if len(stated) == 1 else terminal
        neighbors = Counter()
        for stations, at in self._find_visits(line, station):
            if at + offset >= 0 and target in stations[at + 1 :]:
                neighbors[stations.index(target, at + 1) - at, stations[at + offset]] += 1
        return min(neighbors, key=lambda item: (item[0], -neighbors[item]))[1] if neighbors else ""

    def find_last_previous(self, line: str, station: str) -> set[str]:
        """station 이 종착역인 열차들의 직전 역."""
        return {stations[-2] for stations in self._stations_by_line[line] if stations[-1] == station}

    def find_previous_stations(self, line: str, station: str) -> set[str]:
        """station 으로 들어오는 열차들의 직전 역."""
        return {stations[at - 1] for stations, at in self._find_visits(line, station) if at > 0}

    def _find_visits(self, line: str, station: str) -> Iterable[tuple[list[str], int]]:
        for stations in self._stations_by_line[line]:
            if station in stations:
                yield stations, stations.index(station)


def _read_rows(lines: Iterable[str]) -> list[_Row]:
    reader = csv.DictReader(lines)
    if missing := set(_COLUMNS) - set(reader.fieldnames or ()):
        raise SystemExit(f"열 구성이 바뀜, 없는 열: {sorted(missing)}")
    rows = []
    for values in reader:
        if values["철도운영기관명"] in _OTHER_REGIONS or not values["차량순서"] or not values["차량출입문번호"]:
            continue
        line, station = _to_line(values["노선명"]), normalize_station(values["역명"])
        terminal = normalize_station(values["종착역명"])
        if terminal == station:
            terminal = _EXTENDED_TERMINALS.get((line, station), terminal)
        next_station = normalize_station(values["환승이후역명"])
        rows.append(
            _Row(
                line=line,
                station=station,
                terminal=terminal,
                transfer_line=_to_line(values["환승선명"]),
                next_station="" if next_station == station else next_station,
                next_terminal=normalize_station(values["환승기점역명"]),
                door=f"{values['차량순서']}-{values['차량출입문번호']}",
            )
        )
    return rows


def _to_line(name: str) -> str:
    return _LINE_NAMES.get(name, name)


def _find_previous_stations(rows: list[_Row], directions: _Directions) -> dict[tuple[str, str, str], str]:
    """(노선, 역, 종착역) → 내리는 열차의 직전 역. 방향을 정할 수 없는 것은 넣지 않는다."""
    previous = {}
    keys = sorted({(row.line, row.station, row.terminal) for row in rows})
    for line, station, terminal in keys:
        if terminal and terminal != station and (found := directions.find_previous(line, station, terminal)):
            previous[line, station, terminal] = found
    # 그 역이 종착이거나 종착역이 비어 있으면 다른 행이 쓰지 않은 방향이 하나 남을 때만 정한다.
    ending = [key for key in keys if key[2] == key[1]]
    blank = [key for key in keys if not key[2]]
    for (line, station, terminal), find in [
        *((key, directions.find_last_previous) for key in ending),
        *((key, directions.find_previous_stations) for key in blank),
    ]:
        known = {previous[key] for key in keys if key[:2] == (line, station) and key in previous}
        remaining = find(line, station) - known
        if len(remaining) == 1:
            previous[line, station, terminal] = remaining.pop()
    return previous


def convert_rows(
    lines: Iterable[str], stations_by_line: dict[str, list[list[str]]]
) -> tuple[list[dict[str, str]], list[str]]:
    """원본 CSV 를 서버가 읽는 행으로 바꾸고, 방향을 정하지 못해 버린 행의 설명을 함께 돌려준다."""
    rows = [row for row in _read_rows(lines) if row.line in stations_by_line and row.transfer_line in stations_by_line]
    directions = _Directions(rows, stations_by_line)
    previous = _find_previous_stations(rows, directions)
    entries = {}
    dropped = []
    for row in rows:
        key = row.line, row.station, row.terminal
        if key not in previous:
            dropped.append(f"{row.line} {row.station} {row.terminal or '종착역 없음'}")
            continue
        next_station = row.next_station or directions.find_next(row.transfer_line, row.station, row.next_terminal)
        entry = {
            "line": row.line,
            "station": row.station,
            "previous": previous[key],
            "transfer_line": row.transfer_line,
            "next": next_station,
            "door": row.door,
        }
        entries[tuple(entry.values())] = entry
    return list(entries.values()), dropped


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    if not os.path.exists(_PATTERNS_PATH):
        print(f"입력 없음: {_PATTERNS_PATH} (먼저 rail_patterns.py 를 돌린다)", file=sys.stderr)
        return 1
    stations_by_line = defaultdict(list)
    with open(_PATTERNS_PATH, encoding="utf-8") as f:
        for pattern in json.load(f)["patterns"]:
            stations_by_line[pattern["line"]].append(pattern["stations"])
    with data_portal.open_current_file(_DATASET_ID) as response:
        text = response.read().decode("cp949")
    entries, dropped = convert_rows(io.StringIO(text), dict(stations_by_line))
    if not entries:
        print("빠른 환승 행이 0개", file=sys.stderr)
        return 1
    entries, skipped = apply_transfers(load_overrides()["transfers"], entries)
    with open(_OUTPUT_PATH, "w", encoding="utf-8") as f:
        json.dump(entries, f, ensure_ascii=False, indent=0)
    print(f"빠른 환승 {len(entries)}행 → {_OUTPUT_PATH} (방향을 정하지 못한 {len(dropped)}행 제외)")
    for text in sorted(set(dropped)):
        print(f"  제외: {text}")
    for text in skipped:
        print(f"  건너뜀(원본이 바뀜): {text}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
