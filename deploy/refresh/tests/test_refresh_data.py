"""refresh_data 의 되돌리기 검증. 받기와 docker 는 대역이고 파일은 임시 폴더에서 실제로 바꾼다.

실행: cd deploy/refresh && python -m unittest discover tests
"""

import contextlib
import itertools
import logging
import sys
import tempfile
import unittest
from datetime import datetime, timedelta
from pathlib import Path
from unittest import mock

import backup
import refresh_data
import run_record
from run_record import RefreshError
from stacks import DEVELOPMENT, PRODUCTION


class RefreshTest(unittest.TestCase):
    def setUp(self):
        temporary_directory = tempfile.TemporaryDirectory()
        self.addCleanup(temporary_directory.cleanup)
        self.addCleanup(logging.shutdown)  # 열린 error.log 가 임시 폴더 삭제를 막는다
        self.root = Path(temporary_directory.name)
        self.live_paths = {name: self.root / name for name in ("seoul.osm.pbf", "graph.obj")}
        for path in self.live_paths.values():
            path.write_text("이전")
        self.refresh_directory = self.root / "refresh"
        self.restart = mock.Mock(return_value=True)
        # 기록 폴더 이름이 초 단위 시각이라, 한 시험에서 두 번 돌려도 겹치지 않게 부를 때마다 1초씩 간다.
        clock = (datetime(2026, 1, 3) + timedelta(seconds=i) for i in itertools.count())
        self.patch(run_record, "datetime", mock.Mock(now=lambda: next(clock)))
        self.patch(run_record, "REFRESH_DIRECTORY", self.refresh_directory)
        self.patch(refresh_data, "REFRESH_DIRECTORY", self.refresh_directory)
        self.patch(backup, "LIVE_PATHS", self.live_paths)
        self.patch(backup, "GRAPH_PATH", self.live_paths["graph.obj"])
        # 되돌리기 코드가 잘못되어도 시험이 진짜 받기와 배포로 이어지지 않게 모두 대역으로 둔다.
        for name in ("steps", "compose_or_stop", "wait_until_healthy"):
            self.patch(refresh_data, name, mock.Mock())
        self.patch(refresh_data, "is_docker_running", lambda: True)
        self.patch(refresh_data, "restart_with_restored_data", self.restart)
        self.show_notification = mock.Mock(return_value=True)
        self.patch(refresh_data.notification, "show", self.show_notification)

    def patch(self, target: object, name: str, value: object) -> None:
        patcher = mock.patch.object(target, name, value)
        patcher.start()
        self.addCleanup(patcher.stop)

    def run_main(self, *options: str) -> int:
        with mock.patch.object(sys, "argv", ["refresh_data.py", *options]), mock.patch("builtins.print"):
            return refresh_data.main()

    def overwrite_live_files(self, *_) -> None:
        for path in self.live_paths.values():
            path.write_text("새것")

    def read_live_files(self) -> list[str]:
        return [path.read_text() for path in self.live_paths.values()]

    def make_run(self, name: str, *markers: str) -> Path:
        run_directory = self.refresh_directory / name
        (run_directory / "backup").mkdir(parents=True)
        for file_name in self.live_paths:
            (run_directory / "backup" / file_name).write_text("이전")
        for marker in markers:
            (run_directory / marker).touch()
        return run_directory

    def block_graph_restore(self) -> contextlib.AbstractContextManager:
        """백업은 되고 graph.obj 를 제자리에 되돌리는 복사만 실패하게 한다."""
        copy = backup.shutil.copy2

        def copy_unless_graph(source: Path, target: Path) -> None:
            if target == self.live_paths["graph.obj"]:
                raise PermissionError
            copy(source, target)

        return mock.patch.object(backup.shutil, "copy2", copy_unless_graph)

    def test_main_step_fails_after_overwrite_restores_files(self):
        self.patch(refresh_data.steps, "download_osm", self.overwrite_live_files)
        self.patch(refresh_data.steps, "extract_osm", mock.Mock(side_effect=RefreshError("급감")))
        self.assertEqual(self.run_main(), 1)
        self.assertEqual(self.read_live_files(), ["이전", "이전"])
        self.restart.assert_called_once_with(mock.ANY, [])
        self.show_notification.assert_called_once_with("경로 데이터 갱신 실패", ["실패: 급감"], mock.ANY)

    def test_main_production_fails_restores_and_restarts_both_stacks(self):
        self.patch(refresh_data, "steps", mock.Mock(download_osm=self.overwrite_live_files))
        self.patch(refresh_data, "read_last_success", lambda: None)
        self.patch(refresh_data, "compose_or_stop", mock.Mock(side_effect=RefreshError("compose")))
        self.assertEqual(self.run_main(), 1)
        self.assertEqual(self.read_live_files(), ["이전", "이전"])
        self.restart.assert_called_once_with(mock.ANY, [DEVELOPMENT, PRODUCTION])

    def test_main_backup_fails_changes_nothing(self):
        self.live_paths["graph.obj"].unlink()
        download = mock.Mock()
        self.patch(refresh_data.steps, "download_osm", download)
        self.assertEqual(self.run_main(), 1)
        download.assert_not_called()
        self.restart.assert_not_called()

    def test_main_recover_unfinished_run_restores_its_backup(self):
        run_directory = self.make_run("20260101-000000", "backup.ok")
        self.overwrite_live_files()
        self.assertEqual(self.run_main("--recover"), 3)
        self.assertEqual(self.read_live_files(), ["이전", "이전"])
        self.assertEqual((run_directory / "done").read_text(), "recovered")
        self.restart.assert_called_once_with(mock.ANY, [DEVELOPMENT, PRODUCTION])

    def test_main_recover_copy_fails_returns_failure_and_retries_next_time(self):
        self.make_run("20260101-000000", "backup.ok")
        self.overwrite_live_files()
        with self.block_graph_restore():
            self.assertEqual(self.run_main("--recover"), 1)
        self.restart.assert_not_called()
        self.assertIn("실패: 되돌리지 못한 파일", self.show_notification.call_args.args[1][0])
        self.assertEqual(self.run_main("--recover"), 3)
        self.assertEqual(self.read_live_files(), ["이전", "이전"])
        self.restart.assert_called_once_with(mock.ANY, [DEVELOPMENT, PRODUCTION])

    def test_main_unchanged_file_locked_leaves_nothing_to_recover(self):
        self.patch(refresh_data.steps, "download_osm", mock.Mock(side_effect=RefreshError("받기")))
        with self.block_graph_restore():
            self.assertEqual(self.run_main(), 1)
        self.assertEqual(self.run_main("--recover"), 0)

    def test_main_recovery_fails_starts_no_refresh_and_keeps_backup(self):
        run_directory = self.make_run("20260101-000000", "backup.ok")
        self.overwrite_live_files()
        download = mock.Mock()
        self.patch(refresh_data.steps, "download_osm", download)
        with self.block_graph_restore():
            self.assertEqual(self.run_main("--keep-runs", "1"), 1)
        download.assert_not_called()
        self.assertEqual((run_directory / "backup" / "graph.obj").read_text(), "이전")

    def test_main_rollback_copy_fails_next_recover_restores_files(self):
        self.patch(refresh_data.steps, "download_osm", self.overwrite_live_files)
        self.patch(refresh_data.steps, "fetch_crosswalks", mock.Mock(side_effect=RefreshError("급감")))
        with self.block_graph_restore():
            self.assertEqual(self.run_main(), 1)
        self.assertEqual(self.read_live_files(), ["이전", "새것"])
        self.assertEqual(self.run_main("--recover"), 3)
        self.assertEqual(self.read_live_files(), ["이전", "이전"])

    def test_main_recover_interrupted_keeps_unfinished_backup(self):
        run_directory = self.make_run("20260101-000000", "backup.ok")
        self.patch(backup.shutil, "copy2", mock.Mock(side_effect=KeyboardInterrupt))
        with self.assertRaises(KeyboardInterrupt):
            self.run_main("--recover", "--keep-runs", "1")
        self.assertEqual((run_directory / "backup" / "graph.obj").read_text(), "이전")

    def test_main_recover_finished_or_not_backed_up_run_keeps_files(self):
        self.make_run("20260101-000000", "backup.ok", "done")
        self.make_run("20260102-000000")
        self.overwrite_live_files()
        self.assertEqual(self.run_main("--recover"), 0)
        self.assertEqual(self.read_live_files(), ["새것", "새것"])

    def test_main_while_another_run_holds_lock_changes_nothing(self):
        self.make_run("20260101-000000", "backup.ok")
        self.overwrite_live_files()
        with run_record.hold_lock():
            self.assertEqual(self.run_main("--recover"), 1)
        self.assertEqual(self.read_live_files(), ["새것", "새것"])


if __name__ == "__main__":
    unittest.main()
