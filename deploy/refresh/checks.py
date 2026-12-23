"""받은 데이터가 쓸 만한지 판정한다: 수치 읽기, 급감 검사, 대조일 고르기."""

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
# 상위 3개 일치가 이만큼까지 빠지는 것은 받아들인다. ODsay 1순위와 같은 길을 가는 더 빠른 노선이 올라와도 빠진 것으로 센다.
_ALLOWED_MISMATCHES = 3
_WEDNESDAY = 2


@dataclass(frozen=True)
class BuildCounts:
    bus_routes: int
    entrances: int
    stops: int


def count_lines(path: Path) -> int:
    if not path.exists():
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


def check_accuracy(summary: str) -> str:
    """정확도 대조 요약을 읽어 기준에 못 미치면 멈추고, 통과하면 로그에 남길 문구를 돌려준다."""
    pairs = re.search(r"OD (\d+)쌍, 유효 (\d+)", summary)
    matches = re.search(r"상위 3개 안: (\d+)/(\d+)", summary)
    if not pairs or not matches:
        raise RefreshError("정확도 대조 결과를 읽지 못했다")
    total, valid = int(pairs[1]), int(pairs[2])
    matched, compared = int(matches[1]), int(matches[2])
    text = f"OD {total} 유효 {valid}, 상위 3개 일치 {matched}/{compared}"
    if valid != total or matched < compared - _ALLOWED_MISMATCHES:
        raise RefreshError(f"정확도 대조 기준 미달(경로 없는 OD 또는 상위 3개 일치 부족): {text}")
    return text


def find_skipped_overrides(patch_log: str) -> list[str]:
    return re.findall(r"건너뜀\(OSM 에 대상 없음\): (.+)", patch_log)


def count_failed_bus_lookups(fetch_log: str) -> int:
    """gtfsgen fetch 가 끝까지 실패한 조회마다 남기는 "  <노선>(<id>): …", "  <노선>(<id>) 경로: …" 줄 수."""
    return sum(1 for line in fetch_log.splitlines() if re.search(r"\(\d+\)( 경로)?: ", line))


def find_bus_fetch_totals(fetch_log: str) -> list[str]:
    return [line for line in fetch_log.splitlines() if re.match(r"(정류장|경로) \d+건 조회", line)]


def find_missing_bus_caches(gtfs_report: str) -> list[str]:
    """이전 파일도 없어 빠지거나 직선 경로선이 된 노선 수를 적은 문구."""
    patterns = (r"정류장 캐시 없는 노선 \d+개", r"노선 경로 캐시 없는 노선 \d+개")
    return [match[0] for pattern in patterns if (match := re.search(pattern, gtfs_report))]


def parse_holidays(source: str) -> set[str]:
    """GTFS 생성기의 공휴일 목록(holidays.go)에서 YYYYMMDD 를 읽는다."""
    return set(re.findall(r'"(20\d{6})"', source))


def find_comparison_date(today: date, holidays: Collection[str]) -> date:
    """정확도를 대조할 날: 내일부터 처음 오는, 공휴일이 아닌 수요일. 공휴일에는 지하철이 일요일 시간표로 다닌다."""
    day = today + timedelta(days=1)
    while day.weekday() != _WEDNESDAY or f"{day:%Y%m%d}" in holidays:
        day += timedelta(days=1)
    return day
