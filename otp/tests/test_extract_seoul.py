"""extract_seoul 검증. 실행: cd otp && python -m pytest"""

import shutil
import subprocess
import sys
from pathlib import Path

import pytest


@pytest.mark.parametrize(("option", "exit_code"), [("--help", 0), ("--dry-run", 2)])
def test_main_help_or_unknown_option_keeps_existing_output(tmp_path, option, exit_code):
    # 스크립트는 자기 옆의 data/ 를 읽고 쓰므로 임시 폴더에 복사해 돌린다
    script = shutil.copy(Path(__file__).parents[1] / "extract_seoul.py", tmp_path)
    data_directory = tmp_path / "data"
    data_directory.mkdir()
    (data_directory / "south-korea-latest.osm.pbf").write_bytes(b"source")
    output_path = data_directory / "seoul.osm.pbf"
    output_path.write_bytes(b"existing map")

    completed = subprocess.run([sys.executable, script, option], capture_output=True, check=False)

    assert (completed.returncode, output_path.read_bytes()) == (exit_code, b"existing map")
