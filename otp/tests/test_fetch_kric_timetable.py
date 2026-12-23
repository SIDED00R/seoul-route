"""fetch_kric_timetable 검증. 레일포털 응답만 대역이다. 실행: cd otp && python -m pytest"""

import sys

import fetch_kric_timetable


def test_main_operator_without_rows_keeps_previous_files(tmp_path, monkeypatch):
    paths = [tmp_path / "kric-stations.csv", tmp_path / "kric-timetable.csv"]
    for path in paths:
        path.write_text("이전", encoding="utf-8")
    monkeypatch.setattr(fetch_kric_timetable, "_OUT_STATIONS", str(paths[0]))
    monkeypatch.setattr(fetch_kric_timetable, "_OUT_TIMETABLE", str(paths[1]))
    monkeypatch.setattr(fetch_kric_timetable, "_read_api_key", lambda: "key")
    monkeypatch.setattr(fetch_kric_timetable, "_TARGETS", [("SH", "KR", "WS"), ("SH", "SW", "WS")])
    rows_by_operator = {"KR": ([["역"]], [["시각"]]), "SW": ([], [])}
    monkeypatch.setattr(fetch_kric_timetable, "_fetch_line", lambda key, pilot, operator, _: rows_by_operator[operator])
    monkeypatch.setattr(sys, "argv", ["fetch_kric_timetable.py"])

    assert fetch_kric_timetable.main() == 1
    assert [path.read_text(encoding="utf-8") for path in paths] == ["이전", "이전"]
