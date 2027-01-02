"""받은 데이터가 쓸 만한지 판정한다: 수치 읽기, 급감 검사, 정확도 비교, 대조일 고르기."""

import json
import re
from collections.abc import Collection, Mapping
from dataclasses import dataclass
from datetime import date, timedelta
from pathlib import Path
from typing import Any

from run_record import RefreshError

# 급감 기준은 측정 없이 정한 값이다. 정상 갱신이 걸리면 그 달 변화량을 보고 다시 정한다.
_MINIMUM_BUS_ROUTE_RATIO = 0.9
_MINIMUM_ENTRANCE_RATIO = 0.95
_MINIMUM_STOP_RATIO = 0.95
# 상위 3개 일치가 이만큼까지 빠지면 경고하지 않는다. ODsay 1순위와 같은 길을 가는 더 빠른 노선이 올라와도 빠진 것으로 센다.
_EXPECTED_MISMATCHES = 3
# 같은 ODsay 값으로 잰 이전 데이터보다 일치가 이만큼까지 줄어도 받아들인다. 측정 없이 정한 값이다.
_ALLOWED_MATCH_LOSS = 2
_WEDNESDAY = 2
# 횡단보도 좌표가 차도에서 벗어나 늘 빠지는 시군구.
_KNOWN_DROPPED_REGIONS = {"경기도_광명시", "경기도_성남시", "경기도_수원시", "경기도_파주시"}


@dataclass(frozen=True)
class BuildCounts:
    bus_routes: int
    entrances: int
    stops: int


@dataclass(frozen=True)
class Accuracy:
    total: int
    valid: int
    matched: int

    def __str__(self) -> str:
        return f"OD {self.total} 유효 {self.valid}, 상위 3개 일치 {self.matched}/{self.valid}"


def count_entries(path: Path) -> int:
    """줄 수. JSON 은 한 줄에 다 있으므로 배열의 항목 수를 센다. 파일이 없거나 JSON 이 깨졌으면 0 이다."""
    if not path.exists():
        return 0
    if path.suffix == ".json":
        try:
            return len(json.loads(path.read_bytes()))
        except ValueError:
            return 0
    with path.open("rb") as f:
        return sum(1 for _ in f)


def _find_number(pattern: str, text: str) -> int:
    match = re.search(pattern, text)
    return int(match[1].replace(",", "")) if match else 0


def parse_build_counts(gtfs_report: str, graph_log: str) -> BuildCounts:
    counts = BuildCounts(
        bus_routes=_find_number(r"버스 노선 (\d+)", gtfs_report),
        entrances=_find_number(r"출입구 (\d+)\(", gtfs_report),
        stops=_find_number(r"\|Stops\|=([\d,]+)", graph_log),
    )
    if min(counts.bus_routes, counts.entrances, counts.stops) <= 0:
        raise RefreshError(f"빌드 수치를 읽지 못했다: {counts}")
    return counts


def check_count_drop(counts: BuildCounts, last_success: Mapping[str, Any]) -> None:
    """이전 성공보다 크게 줄었으면 RefreshError. last_success 는 last-success.json 의 내용이다."""
    for label, current, previous, minimum_ratio in (
        ("버스 노선", counts.bus_routes, last_success["busRoutes"], _MINIMUM_BUS_ROUTE_RATIO),
        ("출입구", counts.entrances, last_success["entrances"], _MINIMUM_ENTRANCE_RATIO),
        ("정류장", counts.stops, last_success["stops"], _MINIMUM_STOP_RATIO),
    ):
        if current < previous * minimum_ratio:
            raise RefreshError(f"{label} 급감: {previous} → {current}")


def parse_accuracy(report: str) -> Accuracy:
    """odcompare 보고서(md)의 요약을 읽는다."""
    pairs = re.search(r"OD (\d+)쌍, 유효 (\d+)", report)
    matches = re.search(r"상위 3개 안: (\d+)/\d+", report)
    if not pairs or not matches:
        raise RefreshError("정확도 대조 결과를 읽지 못했다")
    return Accuracy(int(pairs[1]), int(pairs[2]), int(matches[1]))


def check_routes_found(accuracy: Accuracy) -> None:
    if accuracy.valid != accuracy.total:
        raise RefreshError(f"정확도 대조에 경로를 못 찾은 OD 가 있다: {accuracy}")


def has_odsay_errors(report: str) -> bool:
    return re.search(r"\| 오류: .*\bodsay: ", report) is not None


def check_accuracy_loss(current: Accuracy, previous: Accuracy) -> None:
    if current.matched < previous.matched - _ALLOWED_MATCH_LOSS:
        raise RefreshError(f"정확도가 이전 데이터보다 나빠졌다: {previous} → {current}")


def is_below_expected(accuracy: Accuracy) -> bool:
    return accuracy.matched < accuracy.valid - _EXPECTED_MISMATCHES


def find_new_mismatches(previous_report: str, current_report: str) -> list[str]:
    """출구 대조 보고서에서 이전 보고서에 없던 "역: 어긋남". 거리와 좌표만 달라진 것은 새것이 아니다."""
    known = {_drop_measurements(mismatch) for mismatch in _list_mismatches(previous_report)}
    return [mismatch for mismatch in _list_mismatches(current_report) if _drop_measurements(mismatch) not in known]


def _list_mismatches(report: str) -> list[str]:
    """ "- 역: 어긋남 / 어긋남" 줄을 "역: 어긋남" 여러 개로 나눈다."""
    mismatches = []
    for station, issues in re.findall(r"^- (.+?): (.+)$", report, re.MULTILINE):
        mismatches += [f"{station}: {issue}" for issue in issues.split(" / ")]
    return mismatches


def _drop_measurements(mismatch: str) -> str:
    return re.sub(r"\(-?[\d.]+,-?[\d.]+\)|\d+m", "", mismatch)


def find_skipped_overrides(patch_log: str) -> list[str]:
    return re.findall(r"건너뜀\(OSM 에 대상 없음\): (.+)", patch_log)


def find_newly_dropped_regions(extract_log: str) -> list[str]:
    """extract_crossings 가 횡단보도 자료를 뺀 시군구 가운데 이미 아는 곳이 아닌 것."""
    dropped = re.findall(r"^뺀 시군구: (\S+)\. ", extract_log, re.MULTILINE)
    return [region for region in dropped if region not in _KNOWN_DROPPED_REGIONS]


def find_outdated_transfer_overrides(fetch_log: str) -> list[str]:
    return re.findall(r"건너뜀\(원본이 바뀜\): (.+)", fetch_log)


def count_failed_bus_lookups(fetch_log: str) -> int:
    """gtfsgen fetch -budget 이 끝까지 실패한 조회마다 남기는 "  <노선>(<id>): …", "  <노선>(<id>) 경로: …" 줄 수."""
    return sum(1 for line in fetch_log.splitlines() if re.search(r"\(\d+\)( 경로)?: ", line))


def find_bus_fetch_totals(fetch_log: str) -> list[str]:
    return [line for line in fetch_log.splitlines() if re.match(r"(정류장|경로) \d+건 조회", line)]


def find_missing_bus_caches(gtfs_report: str) -> list[str]:
    """이전 파일도 없어 빠지거나 직선 경로선이 된 노선 수를 적은 문구."""
    patterns = (r"정류장 캐시 없는 노선 \d+개", r"노선 경로 캐시 없는 노선 \d+개")
    return [match[0] for pattern in patterns if (match := re.search(pattern, gtfs_report))]


def find_station_changes(gtfs_report: str) -> list[str]:
    """시각표에서 새로 넣은 역과 이름을 고친 역을 적은 줄."""
    return re.findall(r"^시각표(?:에서 새로 넣은| 이름으로 고친) 역 .+$", gtfs_report, re.MULTILINE)


def find_unplaced_stations(gtfs_report: str) -> list[str]:
    return re.findall(r"^경고: (위치를 몰라 넣지 못한 역 .+)$", gtfs_report, re.MULTILINE)


def find_skipped_gyeonggi_buses(fetch_report: str) -> list[str]:
    """경기도 버스 받기에서 뺀 정류장과 노선을 적은 줄."""
    return re.findall(r"^경고: (.+)$", fetch_report, re.MULTILINE)


def find_stations_to_check(station_report: str) -> list[str]:
    return re.findall(r"^확인할 역: .+$", station_report, re.MULTILINE)


def find_problem_lines(refresh_log: str) -> list[str]:
    """refresh.log 의 경고와 실패를 시각을 떼고 돌려준다. 실패를 앞에 둔다."""
    lines = re.findall(r"^\S+ \S+ ((?:경고|실패): .+)$", refresh_log, re.MULTILINE)
    return sorted(lines, key=lambda line: not line.startswith("실패"))


def parse_holidays(source: str) -> set[str]:
    """GTFS 생성기의 공휴일 목록(holidays.go)에서 YYYYMMDD 를 읽는다."""
    return set(re.findall(r'"(20\d{6})"', source))


def find_comparison_date(today: date, holidays: Collection[str]) -> date:
    """정확도를 대조할 날: 내일부터 처음 오는, 공휴일이 아닌 수요일. 공휴일에는 지하철이 일요일 시간표로 다닌다."""
    day = today + timedelta(days=1)
    while day.weekday() != _WEDNESDAY or f"{day:%Y%m%d}" in holidays:
        day += timedelta(days=1)
    return day
