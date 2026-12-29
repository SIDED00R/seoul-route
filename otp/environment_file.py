"""레포 루트 .env 의 값을 읽는다."""

import os

_PATH = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), ".env")


def read_environment_file(path: str = _PATH) -> dict[str, str]:
    """KEY=값 줄을 모은다. 파일이 없으면 비어 있다. backend/internal/config/config.go 의 readEnvironmentFile 과 같은 규칙이다."""
    if not os.path.exists(path):
        return {}
    values = {}
    with open(path, encoding="utf-8") as f:
        for line in f:
            key, separator, value = line.strip().partition("=")
            if not separator or key.startswith("#"):
                continue
            value = value.strip()
            if len(value) >= 2 and value[0] == value[-1] and value[0] in "'\"":
                value = value[1:-1]
            values[key.strip()] = value
    return values


def require_environment_value(name: str) -> str:
    """.env 에서 name 의 값을 읽는다. 없거나 비어 있으면 알리고 종료 코드 1 로 끝낸다."""
    value = read_environment_file().get(name)
    if not value:
        raise SystemExit(f"{name} 가 .env 에 없다")
    return value
