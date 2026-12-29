"""경로 데이터를 새로 받아 GTFS 와 OTP 그래프를 다시 만들고, 검사를 통과하면 운영에 올린다.

실패하면 받기 전 파일로 되돌리고 새 데이터로 띄운 컨테이너를 다시 띄운다. 순서와 기록 형식은 docs/data-refresh.md 에 있다.
종료 코드: 0 성공, 3 성공했지만 경고 있음(refresh.log 의 '경고:' 줄), 1 실패.
"""

import argparse
import logging
import os
import subprocess
import sys
import traceback
from datetime import datetime
from pathlib import Path

import backup
import checks
import notification
import steps
from run_record import (
    CREATION_FLAGS,
    REFRESH_DIRECTORY,
    ROOT,
    AlreadyRunningError,
    RefreshError,
    RunRecord,
    find_latest_log,
    find_unfinished_run,
    format_now,
    hold_lock,
    mark_run_done,
    read_last_success,
    remove_old_runs,
    write_last_success,
)
from stacks import (
    DEVELOPMENT,
    PRODUCTION,
    Stack,
    compose_or_stop,
    is_docker_running,
    restart_with_restored_data,
    wait_until_healthy,
)

_logger = logging.getLogger(__name__)

# 서울시 노선정보조회의 기능별 하루 한도 1,000건에서 손으로 확인할 몫을 남긴 값이다. 한도나 노선 수가 바뀌면 다시 정한다.
_DEFAULT_BUS_BUDGET = 950
# 2 는 파이썬이 스크립트 파일을 찾지 못했거나 인자가 틀렸을 때 쓴다.
_WARNING_EXIT_CODE = 3


def _write_bus_only_log(header: str, output: bytes = b"") -> None:
    (REFRESH_DIRECTORY / "bus-only.log").write_bytes(f"{format_now()} {header}\n".encode() + output)


def _fetch_bus_routes_only(budget: int) -> int:
    """gtfs/cache 만 새로 받는다. 성공한 응답만 파일을 덮어쓰므로 백업이 필요 없다."""
    completed = subprocess.run(
        steps.build_bus_fetch_command(budget),
        cwd=ROOT / "gtfs",
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        creationflags=CREATION_FLAGS,
    )
    _write_bus_only_log(f"버스 노선만 받기(-budget {budget}), 종료 코드 {completed.returncode}", completed.stdout)
    if completed.returncode:
        return 1
    failed_count = checks.count_failed_bus_lookups(completed.stdout.decode("utf-8", errors="replace"))
    return _WARNING_EXIT_CODE if failed_count else 0


def _restore(record: RunRecord, backup_directory: Path) -> bool:
    """백업을 제자리에 복사한다. 하나라도 되돌리지 못하면 실패로 남기고 False 를 돌려준다."""
    failures = backup.restore(backup_directory)
    if failures:
        record.log(
            f"실패: 되돌리지 못한 파일 {', '.join(failures)} — 파일을 연 프로그램을 닫고 refresh_data.py --recover 를 실행한다"
            f"(백업 {backup_directory})"
        )
    return not failures


def _recover(record: RunRecord, unfinished_run: Path) -> bool:
    """끝나지 못한 실행의 백업으로 되돌린다. 재부팅으로 컨테이너가 새 데이터를 읽었을 수 있어 둘 다 다시 띄운다.

    되돌리지 못한 파일이 있으면 끝 표시를 남기지 않아 다음 실행이 다시 되돌린다. 그동안 컨테이너는 다시 띄우지 않는다.
    """
    record.warn(f"이전 실행이 끝나지 못했다({unfinished_run}) — 그 실행의 백업으로 되돌린다")
    if not _restore(record, unfinished_run / "backup"):
        return False  # 지금 다시 띄우면 이전 그래프로 돌던 운영까지 검사받지 않은 그래프를 읽을 수 있다
    mark_run_done(unfinished_run, "recovered")
    if not is_docker_running():
        raise RefreshError("Docker 가 꺼져 있다")  # 컨테이너는 다음에 뜰 때 되돌린 파일을 읽는다
    return restart_with_restored_data(record, [DEVELOPMENT, PRODUCTION])


def _refresh(record: RunRecord, arguments: argparse.Namespace, touched_stacks: list[Stack]) -> checks.BuildCounts:
    """갱신 단계를 차례로 돈다. 새 데이터로 띄운 스택은 touched_stacks 에 넣어 실패했을 때 되돌리게 한다."""
    if not is_docker_running():
        raise RefreshError("Docker 가 꺼져 있다")
    last_success = read_last_success()  # 손상됐으면 받기 전에 멈춘다
    backup.back_up(record.backup_directory)
    record.mark_backed_up()
    record.log("백업 완료")

    steps.download_osm(record)
    steps.fetch_crosswalks(record)
    steps.extract_osm(record)
    steps.fetch_timetables(record)
    steps.fetch_bus_routes(record, arguments.bus_budget)
    steps.fetch_places(record)
    counts = steps.build_graph(record)
    record.log(f"버스 노선 {counts.bus_routes}, 출입구 {counts.entrances}, 정류장 {counts.stops}")
    if last_success:
        checks.check_count_drop(counts, last_success)
    steps.build_rail_guides(record)

    touched_stacks.append(DEVELOPMENT)
    steps.compare_accuracy(record)
    steps.check_entrance_references(record)
    steps.check_station_names(record)
    if arguments.skip_production:
        record.log("운영 교체 건너뜀(--skip-production)")
        return counts
    touched_stacks.append(PRODUCTION)
    compose_or_stop(PRODUCTION, "up", "-d", "--force-recreate", "otp")
    compose_or_stop(PRODUCTION, "restart", "api")
    wait_until_healthy(PRODUCTION)
    record.log("운영 교체 완료")
    return counts


def _roll_back(record: RunRecord, touched_stacks: list[Stack]) -> bool:
    """받기 전 파일로 되돌린다. 되돌리지 못한 파일이 있으면 False 를 돌려준다."""
    if not record.is_backed_up():  # 아직 아무것도 바꾸지 않았다
        return True
    restored = _restore(record, record.backup_directory)
    if restored:
        record.log("받기 전 파일로 되돌림")
    restart_with_restored_data(record, touched_stacks)
    return restored


def _record_success(record: RunRecord, counts: checks.BuildCounts) -> int:
    record.mark_done("ok")
    write_last_success(
        {
            "date": datetime.now().isoformat(timespec="seconds"),
            "busRoutes": counts.bus_routes,
            "entrances": counts.entrances,
            "stops": counts.stops,
            "run": str(record.directory),
        }
    )
    if record.warning_count:
        record.log(f"갱신 완료(경고 {record.warning_count}개 — 위 '경고:' 줄)")
        return _WARNING_EXIT_CODE
    record.log("갱신 완료")
    return 0


def _run(arguments: argparse.Namespace) -> int:
    unfinished_run = find_unfinished_run()
    if arguments.recover and not unfinished_run:
        return 0
    record = RunRecord()
    record.log(f"{'복구' if arguments.recover else '갱신'} 시작 → {record.directory}")
    touched_stacks = []
    try:
        recovered = _recover(record, unfinished_run) if unfinished_run else True
        if arguments.recover:
            record.log("복구 완료" if recovered else "복구를 끝내지 못했다(위 '실패:' 줄)")
            record.mark_done("recover")
            return _WARNING_EXIT_CODE if recovered else 1
        if find_unfinished_run():  # 덜 되돌린 파일을 백업하면 하나뿐인 정상 백업을 잃는다
            raise RefreshError("이전 실행을 되돌리지 못해 새로 받지 않는다")
        counts = _refresh(record, arguments, touched_stacks)
    except Exception as e:
        # 이 기록에서 알림에 실리는 것은 '실패:' 가 붙은 첫 줄뿐이라(트레이스백은 빠진다) 원인을 그 줄에 쓴다.
        reason = e if isinstance(e, RefreshError) else f"{type(e).__name__}: {e}\n{traceback.format_exc()}"
        record.log(f"실패: {reason}")
        if _roll_back(record, touched_stacks):
            record.mark_done("failed")
        raise
    else:
        return _record_success(record, counts)
    finally:
        remove_old_runs(arguments.keep_runs)


def _notify(exit_code: int, is_bus_only: bool) -> None:
    """작업 스케줄러로 돌면 화면이 없으므로 실패와 경고를 Windows 알림으로 알린다. 알림이 안 떠도 결과는 그대로다."""
    result = "경고" if exit_code == _WARNING_EXIT_CODE else "실패"
    title = f"{'버스 노선 받기' if is_bus_only else '경로 데이터 갱신'} {result}"
    log_path = REFRESH_DIRECTORY / "bus-only.log" if is_bus_only else find_latest_log()
    try:
        problems = checks.find_problem_lines(log_path.read_text(encoding="utf-8", errors="replace"))
        shown = notification.show(title, problems[:2] or [str(log_path)], log_path)
    except OSError:
        shown = False
    if not shown:
        print(f"알림을 띄우지 못했다: {title}({log_path})", file=sys.stderr)


def _parse_positive(text: str) -> int:
    value = int(text)
    if value < 1:
        raise argparse.ArgumentTypeError("1 이상이어야 한다")
    return value


def _parse_arguments() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument(
        "--skip-production",
        action="store_true",
        help="개발 OTP 검사까지만 한다. 디스크의 데이터는 새것이라 운영 컨테이너가 다시 뜨면 새 데이터를 읽는다",
    )
    mode.add_argument("--recover", action="store_true", help="끝나지 못한 이전 실행의 백업으로 되돌리기만 한다")
    mode.add_argument("--bus-only", action="store_true", help="버스 노선만 받는다(기록 otp/refresh/bus-only.log)")
    parser.add_argument("--keep-runs", type=_parse_positive, default=2, help="남길 실행 기록 폴더 수")
    parser.add_argument(
        "--bus-budget", type=_parse_positive, default=_DEFAULT_BUS_BUDGET, help="버스 조회를 기능마다 부를 최대 건수"
    )
    return parser.parse_args()


def main() -> int:
    arguments = _parse_arguments()
    if sys.stdout:
        sys.stdout.reconfigure(errors="replace")  # 파일로 넘긴 출력(cp949)에 없는 글자가 갱신을 멈추지 않게 한다
    # 개발 OTP 도 이 체크아웃의 그래프를 읽게 한다. 셸 값이 compose 의 --env-file 보다 우선한다.
    os.environ.update(OTP_DIR="../otp", PYTHONIOENCODING="utf-8")
    try:
        if arguments.bus_only:
            # 잠금을 쥐고 있으면 그동안 복구 작업이 돌지 못하므로 겹치는지만 보고 놓는다.
            with hold_lock():
                pass
            exit_code = _fetch_bus_routes_only(arguments.bus_budget)
        else:
            with hold_lock():
                exit_code = _run(arguments)
    except AlreadyRunningError:
        print("중단: 다른 갱신이 돌고 있다", file=sys.stderr)
        if arguments.bus_only:
            _write_bus_only_log("버스 노선만 받기 건너뜀 — 다른 갱신이 돌고 있다")
        return 1
    except Exception:
        # pythonw 로 돌면 stderr 가 없어 파일에 남기지 않은 오류는 사라진다.
        log_path = REFRESH_DIRECTORY / ("bus-only.log" if arguments.bus_only else "error.log")
        logging.basicConfig(
            filename=log_path, filemode="w", encoding="utf-8", format="%(asctime)s %(message)s", force=True
        )
        _logger.exception("실패")
        print(f"실패: {log_path} 에 오류를 남겼다", file=sys.stderr)
        exit_code = 1
    if exit_code:
        _notify(exit_code, arguments.bus_only)
    return exit_code


if __name__ == "__main__":
    sys.exit(main())
