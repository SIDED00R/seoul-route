"""시간표 되돌리기 검증. 받기만 대역이고 파일은 임시 폴더에서 실제로 바꾼다.

실행: cd deploy/refresh && python -m unittest discover tests
"""

import tempfile
import unittest
from pathlib import Path
from unittest import mock

import steps

_PREVIOUS_ROWS = "이전\n" * 10


class FetchTimetablesTest(unittest.TestCase):
    def setUp(self):
        temporary_directory = tempfile.TemporaryDirectory()
        self.addCleanup(temporary_directory.cleanup)
        root = Path(temporary_directory.name)
        self.record = mock.Mock(backup_directory=root / "backup")
        self.record.backup_directory.mkdir()
        self.timetable_path = root / "kric-timetable.csv"
        (self.record.backup_directory / self.timetable_path.name).write_text(_PREVIOUS_ROWS, encoding="utf-8")
        patcher = mock.patch.object(steps, "DATA_DIRECTORY", root)
        patcher.start()
        self.addCleanup(patcher.stop)

    def fetch(self, rows: str, exit_code: int) -> str:
        """받기가 rows 를 쓰고 exit_code 로 끝났을 때 남는 시간표 내용."""

        def write_timetable(*_) -> int:
            self.timetable_path.write_text(rows, encoding="utf-8")
            return exit_code

        self.record.run_step = write_timetable
        steps.fetch_timetables(self.record)
        return self.timetable_path.read_text(encoding="utf-8")

    def test_fetch_timetables_rows_at_limit_keeps_new_file(self):
        self.assertEqual(self.fetch("새것\n" * 9, exit_code=0), "새것\n" * 9)
        self.record.warn.assert_not_called()

    def test_fetch_timetables_rows_below_limit_restores_previous_file(self):
        self.assertEqual(self.fetch("새것\n" * 8, exit_code=0), _PREVIOUS_ROWS)
        self.record.warn.assert_called_once()

    def test_fetch_timetables_script_fails_restores_previous_file(self):
        self.assertEqual(self.fetch("새것\n" * 10, exit_code=1), _PREVIOUS_ROWS)


if __name__ == "__main__":
    unittest.main()
