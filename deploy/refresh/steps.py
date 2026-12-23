"""데이터를 받아 GTFS 와 그래프를 만들고 개발 OTP 에서 검사하는 단계들. 단계가 실패하면 RefreshError 로 멈춘다."""

import os
import shutil
import time
import urllib.request
from collections.abc import Sequence
from datetime import date
from pathlib import Path

import checks
from backup import DATA_DIRECTORY, GTFS_OUTPUT_PATH
from run_record import ROOT, RefreshError, RunRecord
from stacks import DEVELOPMENT, compose_or_stop, wait_until_healthy

_OSM_URL = "https://download.geofabrik.de/asia/south-korea-latest.osm.pbf"
_OSM_MINIMUM_BYTES = 200 * 1024 * 1024
_DEFAULT_JAVA = Path.home() / "tools" / "jdk-25.0.4.1+1" / "bin" / "java.exe"
_GTFS_DIRECTORY = ROOT / "gtfs"
_EVALUATION_DIRECTORY = ROOT / "docs" / "eval"
# 추출 결과와 받은 파일이 이 비율 밑으로 줄면 빈 응답이나 잘린 파일로 본다. 측정 없이 정한 값이다.
_MINIMUM_EXTRACT_RATIO = 0.95
_MINIMUM_FETCH_RATIO = 0.9
# OTP 가 첫 질의를 받기 전에 따릉이 피드를 읽는 시간.
_BIKE_FEED_SECONDS = 20


def download_osm(record: RunRecord) -> None:
    """남한 OSM 을 받는다. 다 받은 뒤에만 원본을 바꾼다."""
    osm_path = DATA_DIRECTORY / "south-korea-latest.osm.pbf"
    partial_path = osm_path.with_name(osm_path.name + ".part")
    try:
        with urllib.request.urlopen(_OSM_URL, timeout=60) as response, partial_path.open("wb") as f:
            shutil.copyfileobj(response, f)
            expected_size = int(response.headers["Content-Length"])
        size = partial_path.stat().st_size
        if size != expected_size or size < _OSM_MINIMUM_BYTES:
            raise RefreshError(f"OSM 파일이 잘렸거나 너무 작다: {size} / {expected_size}바이트")
        partial_path.replace(osm_path)
    finally:
        partial_path.unlink(missing_ok=True)
    record.log(f"OSM 받음 ({size // (1024 * 1024)} MB)")


def extract_osm(record: RunRecord) -> None:
    """서울을 잘라 오버라이드를 적용하고 출입구, 역, 횡단보도, 선로를 뽑은 뒤 그래프를 빌드할 OSM 을 만든다."""
    record.run_required_step("extract_seoul.py", ["python", "otp/extract_seoul.py"])
    record.run_required_step("patch_osm.py", ["python", "otp/patch_osm.py", "--skip-missing"])
    if skipped := checks.find_skipped_overrides(record.read_step_log("patch_osm.py")):
        record.warn(f"대상이 없어 건너뛴 OSM 오버라이드 {len(skipped)}개 — {', '.join(skipped)}")
    for script in ("extract_entrances.py", "extract_stations.py", "extract_crossings.py", "extract_rail.py"):
        record.run_required_step(script, ["python", f"otp/{script}"])
    for name in ("subway-stations.csv", "crossings.csv", "rail-ways.csv"):
        if drop := _find_drop(record, name, _MINIMUM_EXTRACT_RATIO):
            raise RefreshError(f"급감: {drop}")
    record.run_required_step("split_sidewalks.py", ["python", "otp/split_sidewalks.py"])


def _find_drop(record: RunRecord, name: str, minimum_ratio: float) -> str | None:
    """줄 수가 받기 전의 minimum_ratio 밑으로 줄었으면 그 변화를 적은 문구를 돌려준다."""
    previous = checks.count_lines(record.backup_directory / name)
    current = checks.count_lines(DATA_DIRECTORY / name)
    return f"{name} {previous} → {current}줄" if current < minimum_ratio * previous else None


def fetch_crosswalks(record: RunRecord) -> None:
    """서울시 횡단보도를 받는다. extract_osm 이 OSM 횡단보도와 합치므로 그보다 먼저 부른다."""
    _fetch_or_keep_previous(record, "fetch_seoul_crosswalks.py", ["seoul-crosswalks.csv"], "서울시 횡단보도")


def fetch_timetables(record: RunRecord) -> None:
    _fetch_or_keep_previous(record, "fetch_metro_timetable.py", ["seoul-metro-timetable.csv"], "서울교통공사 시간표")
    _fetch_or_keep_previous(
        record, "fetch_kric_timetable.py", ["kric-stations.csv", "kric-timetable.csv"], "레일포털 시간표"
    )


def _fetch_or_keep_previous(record: RunRecord, script: str, names: Sequence[str], label: str) -> None:
    """파일을 받는다. 실패하거나 키 만료 등으로 행이 크게 줄면 이전 파일로 이어 간다."""
    exit_code = record.run_step(script, ["python", f"otp/{script}"])
    drops = [drop for name in names if (drop := _find_drop(record, name, _MINIMUM_FETCH_RATIO))]
    if exit_code == 0 and not drops:
        return
    for name in names:
        backup_path = record.backup_directory / name
        if backup_path.exists():
            shutil.copy2(backup_path, DATA_DIRECTORY / name)
    record.warn(f"{label} 이전 파일 사용 — 종료 코드 {exit_code}, 급감 {', '.join(drops) or '없음'}")


def build_bus_fetch_command(budget: int) -> list[str]:
    return ["go", "run", "./cmd/gtfsgen", "fetch", "-budget", str(budget)]


def fetch_bus_routes(record: RunRecord, budget: int) -> None:
    """버스 노선 목록은 새로, 정류장과 경로는 오래 받은 노선부터 budget 건까지 받는다. 실패한 노선은 이전 파일을 쓴다."""
    exit_code = record.run_step("gtfsgen_fetch", build_bus_fetch_command(budget), _GTFS_DIRECTORY)
    log_path = record.get_step_log_path("gtfsgen_fetch")
    log_text = record.read_step_log("gtfsgen_fetch")
    if exit_code:
        record.warn(
            f"버스 노선 받기 실패(종료 코드 {exit_code}) — 그때까지 받은 노선만 새것이고 나머지는 이전 파일({log_path})"
        )
    if failed_count := checks.count_failed_bus_lookups(log_text):
        record.warn(f"버스 노선 조회 {failed_count}건 실패(이전 파일이 있는 노선은 그것을 씀, {log_path})")
    record.log(f"버스 노선: {' / '.join(checks.find_bus_fetch_totals(log_text))}")


def build_graph(record: RunRecord) -> checks.BuildCounts:
    """GTFS 와 OTP 그래프를 만들고 노선, 출입구, 정류장 수를 돌려준다."""
    record.run_required_step("gtfsgen_build", ["go", "run", "./cmd/gtfsgen", "build"], _GTFS_DIRECTORY)
    report = record.read_step_log("gtfsgen_build")
    for text in checks.find_missing_bus_caches(report):
        record.warn(f"GTFS 생성: {text}")
    shutil.copy2(GTFS_OUTPUT_PATH, DATA_DIRECTORY / "seoul-gtfs.zip")

    java = os.environ.get("JAVA25") or str(_DEFAULT_JAVA)
    command = [java, "-Xmx8G", "-jar", "otp-shaded-2.10.0.jar", "--build", "--save", "."]
    record.run_required_step("otp_build", command, ROOT / "otp")
    return checks.parse_build_counts(report, record.read_step_log("otp_build"))


def compare_accuracy(record: RunRecord) -> None:
    """개발 OTP 를 새 그래프로 띄워 대표 OD 를 대조하고, 통과하면 개발 api 도 새 파일을 읽게 한다."""
    # OTP 는 따릉이 피드를 개발 api 에서 읽으므로 postgres 와 api 를 먼저 띄운다.
    compose_or_stop(DEVELOPMENT, "up", "-d", "postgres", "api")
    compose_or_stop(DEVELOPMENT, "up", "-d", "--force-recreate", "otp")
    wait_until_healthy(DEVELOPMENT)
    time.sleep(_BIKE_FEED_SECONDS)

    report_path = _run_comparison(record, _choose_comparison_date(record))
    record.log(f"정확도 대조: {checks.check_accuracy(report_path.read_text(encoding='utf-8'))}")
    compose_or_stop(DEVELOPMENT, "restart", "api")


def _choose_comparison_date(record: RunRecord) -> date:
    source_path = _GTFS_DIRECTORY / "internal" / "build" / "holidays.go"
    holidays = checks.parse_holidays(source_path.read_text(encoding="utf-8"))
    if not holidays:
        record.warn(f"공휴일 목록({source_path})을 읽지 못했다 — 대조일이 공휴일일 수 있다")
    return checks.find_comparison_date(date.today(), holidays)


def _run_comparison(record: RunRecord, day: date) -> Path:
    """odcompare 를 돌리고 결과 파일을 docs/eval 에서 기록 폴더로 옮겨 요약(md) 경로를 돌려준다."""
    previous_paths = set(_EVALUATION_DIRECTORY.iterdir())
    # ODsay 값은 가장 최근 결과를 다시 쓴다. 새로 부르지 않는다.
    reference_path = max(path for path in previous_paths if path.suffix == ".json")
    command = ["go", "run", "./cmd/odcompare", "-at", "08:30", "-on", day.isoformat(), "-ref", str(reference_path)]
    environment = {**os.environ, "OTP_URL": "http://127.0.0.1:8083"}
    exit_code = record.run_step("odcompare", command, ROOT / "backend", environment)
    moved_paths = [
        Path(shutil.move(path, record.directory / f"eval-{path.name}"))
        for path in set(_EVALUATION_DIRECTORY.iterdir()) - previous_paths
    ]
    report_paths = [path for path in moved_paths if path.suffix == ".md"]
    if exit_code or not report_paths:
        raise RefreshError(f"정확도 대조 실행 실패(종료 코드 {exit_code})")
    return report_paths[0]


def check_entrance_references(record: RunRecord) -> None:
    """출구 번호를 카카오 장소와 대조한다. 보고서만 남기고 실패해도 갱신은 이어 간다."""
    name = "check_entrance_refs.py"
    report_path = record.directory / "entrance-check.md"
    if record.run_step(name, ["python", f"otp/{name}", "--out", str(report_path)]):
        record.warn(f"출구 번호 대조 실패(로그 {record.get_step_log_path(name)})")
        return
    summary = record.read_step_log(name).rstrip().rpartition("\n")[2]
    record.log(f"출구 번호 대조: {summary}")
