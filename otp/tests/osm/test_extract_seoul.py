"""extract_seoul 검증. 스크립트는 otp/data 를 읽고 쓰므로 임시 폴더에 복사해 돌린다. 실행: cd otp && python -m pytest"""

import shutil
import subprocess
import sys
from pathlib import Path

import osmium
import pytest


def _run_script(directory: Path, options: list[str]) -> subprocess.CompletedProcess:
    script_directory = directory / "osm"
    script_directory.mkdir()
    script = shutil.copy(Path(__file__).parents[2] / "osm" / "extract_seoul.py", script_directory)
    return subprocess.run([sys.executable, script, *options], capture_output=True, check=False)


@pytest.fixture
def data_directory(tmp_path):
    directory = tmp_path / "data"
    directory.mkdir()
    (directory / "seoul.osm.pbf").write_bytes(b"existing map")
    return directory


@pytest.mark.parametrize(("options", "exit_code"), [(["--help"], 0), (["--dry-run"], 2), ([], 1)])
def test_main_help_unknown_option_or_broken_source_keeps_existing_output(tmp_path, data_directory, options, exit_code):
    (data_directory / "south-korea-latest.osm.pbf").write_bytes(b"broken source")

    completed = _run_script(tmp_path, options)

    output_path = data_directory / "seoul.osm.pbf"
    assert output_path.exists(), completed.stderr
    assert (completed.returncode, output_path.read_bytes()) == (exit_code, b"existing map")


def test_main_valid_source_replaces_existing_output(tmp_path, data_directory):
    with osmium.SimpleWriter(str(data_directory / "south-korea-latest.osm.pbf")) as writer:
        writer.add(osmium.osm.mutable.Node(id=1, location=(126.98, 37.56)))
        writer.add(osmium.osm.mutable.Node(id=2, location=(129.07, 35.18)))  # 서울 밖
    (data_directory / "seoul.extracting.osm.pbf").write_bytes(b"left by an interrupted run")

    completed = _run_script(tmp_path, [])

    assert completed.returncode == 0, completed.stderr
    nodes = osmium.FileProcessor(str(data_directory / "seoul.osm.pbf"), osmium.osm.NODE)
    assert [node.id for node in nodes] == [1]
    assert not (data_directory / "seoul.extracting.osm.pbf").exists()
