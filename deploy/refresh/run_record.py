"""갱신 한 번의 기록 폴더(otp/refresh/<시각>)와 겹쳐 돌지 않게 하는 잠금."""

import contextlib
import json
import msvcrt
import re
import shutil
import subprocess
import sys
from collections.abc import Iterator, Mapping, Sequence
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
REFRESH_DIRECTORY = ROOT / "otp" / "refresh"
# pythonw(작업 스케줄러)로 돌면 콘솔이 없어 자식 프로그램마다 창이 뜬다.
CREATION_FLAGS = 0 if sys.stdout else subprocess.CREATE_NO_WINDOW


class RefreshError(Exception):
    """갱신을 멈추고 받기 전 파일로 되돌려야 하는 오류."""


class AlreadyRunningError(Exception):
    """다른 갱신이 돌고 있다."""


@contextlib.contextmanager
def hold_lock() -> Iterator[None]:
    """한 번에 하나만 돌게 한다. 강제 종료나 재부팅으로 끝나도 운영체제가 잠금을 푼다."""
    REFRESH_DIRECTORY.mkdir(parents=True, exist_ok=True)
    with (REFRESH_DIRECTORY / ".lock").open("a") as f:
        try:
            msvcrt.locking(f.fileno(), msvcrt.LK_NBLCK, 1)
        except OSError as e:
            raise AlreadyRunningError from e
        yield


def format_now() -> str:
    return f"{datetime.now():%Y-%m-%d %H:%M:%S}"


class RunRecord:
    """기록 폴더에 로그와 단계별 출력을 남긴다. backup.ok 는 백업이 온전함, done 은 되돌릴 것 없이 끝났음을 뜻한다."""

    def __init__(self) -> None:
        self.directory = REFRESH_DIRECTORY / f"{datetime.now():%Y%m%d-%H%M%S}"
        self.backup_directory = self.directory / "backup"
        self.backup_directory.mkdir(parents=True)
        self.warning_count = 0

    def log(self, message: str) -> None:
        line = f"{format_now()} {message}"
        print(line)
        # 다른 프로그램이 로그를 잡고 있어도 갱신은 이어 간다.
        with contextlib.suppress(OSError), (self.directory / "refresh.log").open("a", encoding="utf-8") as f:
            f.write(line + "\n")

    def warn(self, message: str) -> None:
        self.warning_count += 1
        self.log(f"경고: {message}")

    def get_step_log_path(self, name: str) -> Path:
        return self.directory / f"{re.sub(r'[^\w-]', '_', name)}.log"

    def read_step_log(self, name: str) -> str:
        return self.get_step_log_path(name).read_text(encoding="utf-8", errors="replace")

    def run_step(
        self, name: str, command: Sequence[str], directory: Path = ROOT, environment: Mapping[str, str] | None = None
    ) -> int:
        """명령을 돌려 출력을 단계 로그에 남기고 종료 코드를 돌려준다."""
        self.log(f"== {name}")
        with self.get_step_log_path(name).open("wb") as f:
            completed = subprocess.run(
                command,
                cwd=directory,
                env=environment,
                stdout=f,
                stderr=subprocess.STDOUT,
                creationflags=CREATION_FLAGS,
            )
        return completed.returncode

    def run_required_step(self, name: str, command: Sequence[str], directory: Path = ROOT) -> None:
        if exit_code := self.run_step(name, command, directory):
            raise RefreshError(f"{name} 종료 코드 {exit_code}(로그 {self.get_step_log_path(name)})")

    def mark_backed_up(self) -> None:
        (self.directory / "backup.ok").write_text("ok")

    def is_backed_up(self) -> bool:
        return (self.directory / "backup.ok").exists()

    def mark_done(self, result: str) -> None:
        mark_run_done(self.directory, result)


def mark_run_done(run_directory: Path, result: str) -> None:
    (run_directory / "done").write_text(result)


def _list_runs() -> list[Path]:
    """실행 폴더를 오래된 순으로 늘어놓는다. 폴더 이름이 시작 시각이다."""
    return sorted(path for path in REFRESH_DIRECTORY.iterdir() if path.is_dir())


def _is_unfinished(run_directory: Path) -> bool:
    return (run_directory / "backup.ok").exists() and not (run_directory / "done").exists()


def find_unfinished_run() -> Path | None:
    """PC 꺼짐이나 강제 종료, 되돌리기 실패로 검사받지 않은 데이터를 남긴 실행. 백업 전에 끊긴 실행은 바꾼 것이 없다."""
    for run_directory in _list_runs():
        if _is_unfinished(run_directory):
            return run_directory
    return None


def find_latest_log() -> Path:
    """가장 최근 실행의 refresh.log. 실행 기록이 하나도 없으면 error.log 다."""
    logs = [log_path for run_directory in _list_runs() if (log_path := run_directory / "refresh.log").exists()]
    return logs[-1] if logs else REFRESH_DIRECTORY / "error.log"


def remove_old_runs(keep_count: int) -> None:
    """최근 keep_count 개만 남긴다. 끝나지 못한 실행의 백업은 하나뿐인 정상 데이터라 복구가 끝 표시를 남길 때까지 둔다."""
    for run_directory in _list_runs()[::-1][keep_count:]:
        if not _is_unfinished(run_directory):
            shutil.rmtree(run_directory, ignore_errors=True)


def read_last_success() -> dict | None:
    """마지막 성공 실행의 수치. 이번 실행의 급감 검사 기준이 된다."""
    path = REFRESH_DIRECTORY / "last-success.json"
    return json.loads(path.read_text(encoding="utf-8-sig")) if path.exists() else None


def write_last_success(values: Mapping[str, object]) -> None:
    text = json.dumps(values, ensure_ascii=False, indent=2)
    (REFRESH_DIRECTORY / "last-success.json").write_text(text, encoding="utf-8")
