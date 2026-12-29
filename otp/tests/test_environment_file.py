"""environment_file 검증. 백엔드가 읽는 .env 를 같은 값으로 읽는지 본다. 실행: cd otp && python -m pytest"""

from pathlib import Path

import pytest
from environment_file import read_environment_file


@pytest.mark.parametrize(
    ("line", "value"),
    [
        ("KEY=a=b", "a=b"),
        ("  KEY = a ", "a"),
        ("KEY='a b'", "a b"),
        ('KEY="a"', "a"),
        ("KEY=\"a'", "\"a'"),
        ("KEY=a'", "a'"),
        ("KEY=", ""),
        ("KEY=old\nKEY=new", "new"),
        ("#KEY=a", None),
        ("KEY", None),
        ("KEY_OLD=a", None),
    ],
)
def test_read_environment_file_line_read_like_backend(tmp_path: Path, line: str, value: str | None):
    path = tmp_path / ".env"
    path.write_text(f"# 주석\n\n{line}\n", encoding="utf-8")
    assert read_environment_file(str(path)).get("KEY") == value


def test_read_environment_file_missing_file_returns_empty(tmp_path: Path):
    assert read_environment_file(str(tmp_path / ".env")) == {}
