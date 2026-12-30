"""갱신이 바꾸는 파일의 백업과 되돌리기."""

import filecmp
import shutil
from pathlib import Path

from run_record import ROOT

DATA_DIRECTORY = ROOT / "otp" / "data"
GRAPH_PATH = ROOT / "otp" / "graph.obj"
GTFS_OUTPUT_PATH = ROOT / "gtfs" / "out" / "seoul-gtfs.zip"

# 원본 남한 OSM 은 받기가 성공했을 때만 바꾸므로 백업하지 않는다.
_DATA_FILE_NAMES = (
    "seoul.osm.pbf",
    "seoul-walk.osm.pbf",
    "subway-entrances.csv",
    "subway-stations.csv",
    "seoul-crosswalks.csv",
    "local-crosswalks.csv",
    "crossings.csv",
    "rail-ways.csv",
    "seoul-metro-timetable.csv",
    "kric-stations.csv",
    "kric-timetable.csv",
    "gyeonggi-buses.jsonl",
    "incheon-buses.jsonl",
    "fast-exit.json",
    "escalator.json",
    "rail-patterns.json",
    "fast-transfer.json",
    "shop-places-seoul.csv",
    "popular-places.csv",
    "seoul-gtfs.zip",
)
LIVE_PATHS = {
    **{name: DATA_DIRECTORY / name for name in _DATA_FILE_NAMES},
    "graph.obj": GRAPH_PATH,
    "gtfs-out.zip": GTFS_OUTPUT_PATH,
}


def back_up(backup_directory: Path) -> None:
    """있는 파일을 모두 복사한다. 그래프는 없으면 되돌릴 수 없으므로 오류로 멈춘다."""
    for name, live_path in LIVE_PATHS.items():
        if live_path.exists() or live_path == GRAPH_PATH:
            shutil.copy2(live_path, backup_directory / name)


def restore(backup_directory: Path) -> list[str]:
    """백업을 제자리에 되돌리고 되돌리지 못한 파일을 이유와 함께 돌려준다. 하나가 실패해도 나머지는 되돌린다.

    복사하지 못했어도 내용이 백업과 같으면 되돌린 것으로 본다.
    """
    failures = []
    for name, live_path in LIVE_PATHS.items():
        backup_path = backup_directory / name
        if not backup_path.exists():
            continue
        try:
            shutil.copy2(backup_path, live_path)
        except OSError as e:
            if not _has_same_content(backup_path, live_path):
                failures.append(f"{name}({e.strerror})")
    return failures


def _has_same_content(backup_path: Path, live_path: Path) -> bool:
    try:
        return filecmp.cmp(backup_path, live_path, shallow=False)
    except OSError:  # 파일이 없거나 읽지 못하면 같은지 알 수 없다
        return False
