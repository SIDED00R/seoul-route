"""개발·운영 OTP 와 api 컨테이너를 다시 띄우고 상태를 기다린다."""

import http.client
import json
import subprocess
import time
import urllib.request
from dataclasses import dataclass

from run_record import CREATION_FLAGS, ROOT, RefreshError, RunRecord

_HEALTH_TIMEOUT_SECONDS = 300
_HEALTH_INTERVAL_SECONDS = 5


@dataclass(frozen=True)
class Stack:
    label: str
    environment_file: str
    compose_file: str
    api_url: str


DEVELOPMENT = Stack("개발", ".env.dev", "deploy/compose.dev.yml", "http://127.0.0.1:8082")
PRODUCTION = Stack("운영", ".env", "deploy/compose.yml", "http://127.0.0.1:8081")


def _run_docker(*arguments: str) -> subprocess.CompletedProcess:
    return subprocess.run(["docker", *arguments], cwd=ROOT, capture_output=True, creationflags=CREATION_FLAGS)


def is_docker_running() -> bool:
    return _run_docker("info").returncode == 0


def _is_development_otp_running() -> bool:
    return bool(_run_docker("ps", "-q", "-f", "name=seoul-route-dev-otp-1").stdout.strip())


def _run_compose(stack: Stack, *arguments: str) -> str | None:
    """성공하면 None, 실패하면 종료 코드와 오류 출력의 마지막 줄을 돌려준다."""
    file_options = ["--env-file", stack.environment_file, "-f", stack.compose_file]
    completed = _run_docker("compose", *file_options, *arguments)
    if completed.returncode == 0:
        return None
    last_line = completed.stderr.decode("utf-8", errors="replace").rstrip().rpartition("\n")[2]
    return f"종료 코드 {completed.returncode}: {last_line}"


def compose_or_stop(stack: Stack, *arguments: str) -> None:
    if failure := _run_compose(stack, *arguments):
        raise RefreshError(f"{stack.label} docker compose {' '.join(arguments)} {failure}")


def wait_until_healthy(stack: Stack) -> None:
    """api 가 OTP 와 DB 에 모두 붙을 때까지 기다린다."""
    deadline = time.monotonic() + _HEALTH_TIMEOUT_SECONDS
    while time.monotonic() < deadline:
        time.sleep(_HEALTH_INTERVAL_SECONDS)
        try:
            with urllib.request.urlopen(f"{stack.api_url}/health", timeout=5) as response:
                health = json.load(response)
        except (OSError, ValueError, http.client.HTTPException):  # 아직 뜨는 중이다
            continue
        if health.get("otp") == "ok" and health.get("db") == "ok":
            return
    raise RefreshError(f"{stack.label} api 가 {_HEALTH_TIMEOUT_SECONDS}초 안에 정상이 되지 않았다")


def restart_with_restored_data(record: RunRecord, stacks: list[Stack]) -> bool:
    """되돌린 파일을 읽도록 OTP 와 api 를 다시 띄운다. 꺼져 있던 개발 스택은 그대로 둔다."""
    succeeded = True
    for stack in stacks:
        if stack is DEVELOPMENT and not _is_development_otp_running():
            continue
        results = [
            _run_compose(stack, "up", "-d", "--force-recreate", "otp"),
            _run_compose(stack, "restart", "api"),
        ]
        if failures := [result for result in results if result]:
            reason = " / ".join(failures)
            record.log(f"실패: {stack.label} OTP·api 를 다시 띄우지 못했다({reason}) — docker compose 로 손으로 띄운다")
            succeeded = False
        else:
            record.log(f"{stack.label} OTP·api 를 이전 데이터로 다시 띄움")
    return succeeded
