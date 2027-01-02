"""데이터를 받아 GTFS 와 그래프를 만들고 개발 OTP 에서 검사하는 단계들. 단계가 실패하면 RefreshError 로 멈춘다."""

import os
import shutil
import tempfile
import time
import urllib.request
from collections.abc import Sequence
from datetime import date
from pathlib import Path

import checks
from backup import DATA_DIRECTORY, GTFS_OUTPUT_PATH
from run_record import REFRESH_DIRECTORY, ROOT, RefreshError, RunRecord
from stacks import DEVELOPMENT, PRODUCTION, compose_or_stop, wait_until_healthy

_OSM_URL = "https://download.geofabrik.de/asia/south-korea-latest.osm.pbf"
_OSM_MINIMUM_BYTES = 200 * 1024 * 1024
_DEFAULT_JAVA = Path.home() / "tools" / "jdk-25.0.4.1+1" / "bin" / "java.exe"
_GTFS_DIRECTORY = ROOT / "gtfs"
_OTP_DIRECTORY = ROOT / "otp"
_EVALUATION_DIRECTORY = ROOT / "docs" / "eval"
_DEVELOPMENT_OTP_URL = "http://127.0.0.1:8083"
_PRODUCTION_OTP_URL = "http://127.0.0.1:8080"
# 실행 폴더는 최근 것만 남으므로 다음 달에 견줄 보고서는 따로 둔다.
_LAST_ENTRANCE_REPORT_PATH = REFRESH_DIRECTORY / "entrance-check.md"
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
    """서울, 경기도, 인천을 잘라 오버라이드를 적용하고 출입구, 역, 횡단보도, 선로를 뽑은 뒤 그래프를 빌드할 OSM 을 만든다."""
    _run_required_script(record, "osm.extract_seoul")
    _run_required_script(record, "osm.patch_osm", "--skip-missing")
    if skipped := checks.find_skipped_overrides(record.read_step_log("patch_osm.py")):
        record.warn(f"대상이 없어 건너뛴 OSM 오버라이드 {len(skipped)}개 — {', '.join(skipped)}")
    for module in ("osm.extract_entrances", "osm.extract_stations", "osm.extract_crossings", "osm.extract_rail"):
        _run_required_script(record, module)
    if regions := checks.find_newly_dropped_regions(record.read_step_log("extract_crossings.py")):
        record.warn(f"좌표가 차도에서 벗어나 횡단보도를 뺀 시군구 — {', '.join(regions)}")
    for name in ("subway-stations.csv", "crossings.csv", "rail-ways.csv"):
        if drop := _find_drop(record, name, _MINIMUM_EXTRACT_RATIO):
            raise RefreshError(f"급감: {drop}")
    _run_required_script(record, "osm.split_sidewalks")


def _run_required_script(record: RunRecord, module: str, *options: str) -> None:
    record.run_required_step(_to_step_name(module), ["python", "-m", module, *options], _OTP_DIRECTORY)


def _to_step_name(module: str) -> str:
    """otp 폴더의 모듈을 돌리는 단계의 이름("osm.patch_osm" → "patch_osm.py")."""
    return f"{module.rpartition('.')[2]}.py"


def _find_drop(record: RunRecord, name: str, minimum_ratio: float) -> str | None:
    """행 수가 받기 전의 minimum_ratio 밑으로 줄었으면 그 변화를 적은 문구를 돌려준다."""
    previous = checks.count_entries(record.backup_directory / name)
    current = checks.count_entries(DATA_DIRECTORY / name)
    return f"{name} {previous} → {current}행" if current < minimum_ratio * previous else None


def fetch_crosswalks(record: RunRecord) -> None:
    """서울시와 시군구의 횡단보도를 받는다. extract_osm 이 OSM 횡단보도와 합치므로 그보다 먼저 부른다."""
    _fetch_script_or_keep_previous(record, "osm.fetch_seoul_crosswalks", ["seoul-crosswalks.csv"], "서울시 횡단보도")
    _fetch_script_or_keep_previous(record, "osm.fetch_local_crosswalks", ["local-crosswalks.csv"], "시군구 횡단보도")


def fetch_timetables(record: RunRecord) -> None:
    _fetch_script_or_keep_previous(
        record, "rail.fetch_metro_timetable", ["seoul-metro-timetable.csv"], "서울교통공사 시간표"
    )
    _fetch_script_or_keep_previous(
        record, "rail.fetch_kric_timetable", ["kric-stations.csv", "kric-timetable.csv"], "레일포털 시간표"
    )


def fetch_places(record: RunRecord) -> None:
    """역 안 설비(빠른 하차, 에스컬레이터)와 상가 목록을 받고 알려진 장소 이름을 뽑는다. api 가 기동 때 읽는다."""
    names = ["fast-exit.json", "escalator.json"]
    command = ["go", "run", "./cmd/fastexit"]
    _fetch_or_keep_previous(record, "fastexit", command, names, "빠른 하차·에스컬레이터", ROOT / "backend")
    _fetch_script_or_keep_previous(record, "places.fetch_shop_places", ["shop-places-seoul.csv"], "상가")
    # 새 OSM 의 장소 이름을 새 상가 목록에서 세므로 extract_osm 과 상가 받기 뒤에 뽑는다.
    _fetch_script_or_keep_previous(record, "places.extract_popular_places", ["popular-places.csv"], "알려진 장소")


def _fetch_script_or_keep_previous(record: RunRecord, module: str, names: Sequence[str], label: str) -> bool:
    command = ["python", "-m", module]
    return _fetch_or_keep_previous(record, _to_step_name(module), command, names, label, _OTP_DIRECTORY)


def _fetch_or_keep_previous(
    record: RunRecord, step: str, command: Sequence[str], names: Sequence[str], label: str, directory: Path
) -> bool:
    """파일을 받아 새 파일을 쓰는지 돌려준다. 실패하거나 키 만료 등으로 행이 크게 줄면 이전 파일로 이어 간다."""
    exit_code = record.run_step(step, command, directory)
    drops = [drop for name in names if (drop := _find_drop(record, name, _MINIMUM_FETCH_RATIO))]
    if exit_code == 0 and not drops:
        return True
    for name in names:
        backup_path = record.backup_directory / name
        if backup_path.exists():
            shutil.copy2(backup_path, DATA_DIRECTORY / name)
    record.warn(f"{label} 이전 파일 사용 — 종료 코드 {exit_code}, 급감 {', '.join(drops) or '없음'}")
    return False


def build_bus_fetch_command(budget: int) -> list[str]:
    return ["go", "run", "./cmd/gtfsgen", "fetch", "-budget", str(budget)]


def fetch_bus_routes(record: RunRecord, budget: int) -> None:
    """버스 노선을 받는다. 실패한 노선은 이전 파일을 쓴다.

    서울 버스 API 는 노선 목록은 새로, 정류장과 경로는 오래 받은 노선부터 budget 건까지 받는다. 경기도와 인천은 전부 받는다.
    """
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
    gyeonggi_module = "bus.fetch_gyeonggi_buses"
    if _fetch_script_or_keep_previous(record, gyeonggi_module, ["gyeonggi-buses.jsonl"], "경기도 버스 노선"):
        for text in checks.find_skipped_gyeonggi_buses(record.read_step_log(_to_step_name(gyeonggi_module))):
            record.warn(f"경기도 버스: {text}")
    _fetch_script_or_keep_previous(record, "bus.fetch_incheon_buses", ["incheon-buses.jsonl"], "인천 버스 노선")


def build_graph(record: RunRecord) -> checks.BuildCounts:
    """GTFS 와 OTP 그래프를 만들고 노선, 출입구, 정류장 수를 돌려준다."""
    record.run_required_step("gtfsgen_build", ["go", "run", "./cmd/gtfsgen", "build"], _GTFS_DIRECTORY)
    report = record.read_step_log("gtfsgen_build")
    for text in checks.find_missing_bus_caches(report) + checks.find_unplaced_stations(report):
        record.warn(f"GTFS 생성: {text}")
    for text in checks.find_station_changes(report):
        record.log(text)
    shutil.copy2(GTFS_OUTPUT_PATH, DATA_DIRECTORY / "seoul-gtfs.zip")

    java = os.environ.get("JAVA25") or str(_DEFAULT_JAVA)
    command = [java, "-Xmx8G", "-jar", "otp-shaded-2.10.0.jar", "--build", "--save", "."]
    record.run_required_step("otp_build", command, _OTP_DIRECTORY)
    return checks.parse_build_counts(report, record.read_step_log("otp_build"))


def build_rail_guides(record: RunRecord) -> None:
    """열차 정차 순서와 승강장 번호, 빠른 환승 자료를 만든다. 새 GTFS 를 읽으므로 build_graph 뒤에 부른다. api 가 기동 때 읽는다."""
    # 열차 번호(trip_id)가 GTFS 와 맞아야 하므로 이전 파일로 이어 갈 수 없다.
    _run_required_script(record, "rail.rail_patterns")
    if not _fetch_script_or_keep_previous(record, "rail.fetch_fast_transfers", ["fast-transfer.json"], "빠른 환승"):
        return
    if outdated := checks.find_outdated_transfer_overrides(record.read_step_log("fetch_fast_transfers.py")):
        record.warn(f"원본이 바뀌어 건너뛴 빠른 환승 오버라이드 {len(outdated)}개 — {', '.join(outdated)}")


def compare_accuracy(record: RunRecord) -> None:
    """개발 OTP 를 새 그래프로 띄워 대표 OD 를 ODsay 와 대조하고, 통과하면 개발 api 도 새 파일을 읽게 한다.

    ODsay 결과도 달마다 바뀌므로, 아직 이전 그래프를 쓰는 운영 OTP 를 같은 ODsay 값으로 재서 그보다 나빠졌을 때만 멈춘다.
    """
    # OTP 는 따릉이 피드를 개발 api 에서 읽으므로 postgres 와 api 를 먼저 띄운다.
    compose_or_stop(DEVELOPMENT, "up", "-d", "postgres", "api")
    compose_or_stop(DEVELOPMENT, "up", "-d", "--force-recreate", "otp")
    wait_until_healthy(DEVELOPMENT)
    time.sleep(_BIKE_FEED_SECONDS)

    day = _choose_comparison_date(record)
    report_path = _compare_with_odsay(record, day)
    current = checks.parse_accuracy(report_path.read_text(encoding="utf-8"))
    checks.check_routes_found(current)
    wait_until_healthy(PRODUCTION)
    previous_report_path = _run_comparison(
        record, "odcompare_production", _PRODUCTION_OTP_URL, day, report_path.with_suffix(".json")
    )
    previous = checks.parse_accuracy(previous_report_path.read_text(encoding="utf-8"))
    record.log(f"정확도 대조: {current} (이전 데이터 {previous.matched}/{previous.valid})")
    checks.check_accuracy_loss(current, previous)
    if checks.is_below_expected(current):
        record.warn(f"ODsay 와 다른 길이 평소보다 많다: {current}({report_path})")
    compose_or_stop(DEVELOPMENT, "restart", "api")


def _choose_comparison_date(record: RunRecord) -> date:
    source_path = _GTFS_DIRECTORY / "internal" / "build" / "holidays.go"
    holidays = checks.parse_holidays(source_path.read_text(encoding="utf-8"))
    if not holidays:
        record.warn(f"공휴일 목록({source_path})을 읽지 못했다 — 대조일이 공휴일일 수 있다")
    return checks.find_comparison_date(date.today(), holidays)


def _compare_with_odsay(record: RunRecord, day: date) -> Path:
    """개발 OTP 를 새로 받은 ODsay 값과 대조한다(20콜). 하루 한도 등으로 못 받으면 레포에 있는 가장 최근 값을 쓴다."""
    try:
        report_path = _run_comparison(record, "odcompare", _DEVELOPMENT_OTP_URL, day)
        if not checks.has_odsay_errors(report_path.read_text(encoding="utf-8")):
            return report_path
        reason = str(report_path)
    except RefreshError as e:  # ODSAY_API_KEY 가 없으면 보고서 없이 끝난다
        reason = str(e)
    reference_path = max(path for path in _EVALUATION_DIRECTORY.iterdir() if path.suffix == ".json")
    record.warn(f"ODsay 값을 새로 받지 못해 {reference_path.name} 의 값으로 대조({reason})")
    return _run_comparison(record, "odcompare_reference", _DEVELOPMENT_OTP_URL, day, reference_path)


def _run_comparison(record: RunRecord, step: str, otp_url: str, day: date, reference_path: Path | None = None) -> Path:
    """odcompare 를 돌리고 결과 파일을 기록 폴더에 eval-<이름> 으로 두고 요약(md) 경로를 돌려준다.

    reference_path 를 주면 ODsay 를 부르지 않고 그 결과의 값을 다시 쓴다.
    """
    command = ["go", "run", "./cmd/odcompare", "-at", "08:30", "-on", day.isoformat()]
    if reference_path:
        command += ["-ref", str(reference_path)]
    environment = {**os.environ, "OTP_URL": otp_url}
    # 이번 대조가 쓴 파일만 골라내도록 빈 폴더에 쓰게 한다.
    with tempfile.TemporaryDirectory(dir=record.directory, ignore_cleanup_errors=True) as output_directory:
        command += ["-output", output_directory]
        exit_code = record.run_step(step, command, ROOT / "backend", environment)
        moved_paths = [
            Path(shutil.move(path, record.directory / f"eval-{path.name}")) for path in Path(output_directory).iterdir()
        ]
    report_paths = [path for path in moved_paths if path.suffix == ".md"]
    if exit_code or not report_paths:
        raise RefreshError(f"정확도 대조 실행 실패(종료 코드 {exit_code})")
    return report_paths[0]


def check_entrance_references(record: RunRecord) -> None:
    """출구 번호를 카카오 장소와 대조하고 지난번에 없던 어긋남만 경고한다. 실패해도 갱신은 이어 간다."""
    name = "check_entrance_refs.py"  # 지난 실행의 로그와 이름이 이어지도록 모듈 이름과 다르게 둔다
    report_path = record.directory / "entrance-check.md"
    command = ["python", "-m", "rail.check_entrance_references", "--out", str(report_path)]
    if record.run_step(name, command, _OTP_DIRECTORY):
        record.warn(f"출구 번호 대조 실패(로그 {record.get_step_log_path(name)})")
        return
    record.log(f"출구 번호 대조: {_read_last_line(record, name)}")
    if _LAST_ENTRANCE_REPORT_PATH.exists():
        mismatches = checks.find_new_mismatches(
            _LAST_ENTRANCE_REPORT_PATH.read_text(encoding="utf-8"), report_path.read_text(encoding="utf-8")
        )
        if mismatches:
            record.warn(f"새로 어긋난 출구 {len(mismatches)}곳 — {', '.join(mismatches)}")
    shutil.copy2(report_path, _LAST_ENTRANCE_REPORT_PATH)


def check_station_names(record: RunRecord) -> None:
    """역을 실시간 도착 API 와 OSM 에 대조해 빠지거나 이름이 다른 역을 경고한다. 실패해도 갱신은 이어 간다."""
    module = "rail.check_station_names"
    name = _to_step_name(module)
    if record.run_step(name, ["python", "-m", module], _OTP_DIRECTORY):
        record.warn(f"역 이름 대조 실패(로그 {record.get_step_log_path(name)})")
        return
    for text in checks.find_stations_to_check(record.read_step_log(name)):
        record.warn(text)
    record.log(f"역 이름 대조: {_read_last_line(record, name)}")


def _read_last_line(record: RunRecord, step: str) -> str:
    return record.read_step_log(step).rstrip().rpartition("\n")[2]
