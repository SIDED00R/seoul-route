"""fetch_local_crosswalks 검증. 공공데이터포털 응답만 대역이다. 실행: cd otp && python -m pytest"""

import io
import urllib.request

import data_portal
import pytest
from osm.fetch_local_crosswalks import fetch_crosswalks

_ITEM = """<a href="#" class="openFileDetailPopup" data-public-pk="uddi:{0}"
   data-target="modal" title="새창으로 이동">
     <span class="krds-badge">파일데이터</span> {1}_횡단보도
</a>"""
_FILES = {
    "uddi:gwacheon": "위도,경도,횡단보도연장,보행자신호등유무\n37.43,126.99,26,Y\n37.44,126.98,,N\n,126.98,10,N\n",
    "uddi:namdong": "위도,경도,횡단보도연장,보행자신호등유무\n37.46,126.73,12, \n",
}
_ANYANG = "관리번호,횡단보도길이,위도,경도\n1,22.11,37.39,126.92\n"


@pytest.fixture
def output_path(tmp_path):
    path = tmp_path / "local-crosswalks.csv"
    path.write_text("이전", encoding="utf-8")
    return path


def _answer_with(monkeypatch: pytest.MonkeyPatch, pages: list[str]) -> None:
    """목록의 쪽마다 pages 를, 그다음 쪽부터는 빈 표를 주는 포털."""
    answers = iter([*pages, "<table></table>"])
    monkeypatch.setattr(urllib.request, "urlopen", lambda *_, **__: io.BytesIO(next(answers).encode()))
    monkeypatch.setattr(data_portal, "open_file", lambda _, detail_id: io.BytesIO(_FILES[detail_id].encode()))
    monkeypatch.setattr(data_portal, "open_current_file", lambda _: io.BytesIO(("\ufeff" + _ANYANG).encode()))


def test_fetch_crosswalks_all_pages_written_with_length_and_signal(output_path, monkeypatch):
    first_page = _ITEM.format("gwacheon", "경기도_과천시") + _ITEM.format("cheonan", "충청남도_천안시")
    _answer_with(monkeypatch, [first_page, _ITEM.format("namdong", "인천광역시_남동구")])

    assert fetch_crosswalks(str(output_path)) == 0
    assert output_path.read_text(encoding="utf-8").splitlines() == [
        "region,lat,lon,length_meters,signal",
        "경기도_과천시,37.43,126.99,26.0,1",
        "경기도_과천시,37.44,126.98,0.0,0",
        "경기도_안양시,37.39,126.92,22.11,",
        "인천광역시_남동구,37.46,126.73,12.0,",
    ]


def test_fetch_crosswalks_no_files_listed_keeps_previous_file(output_path, monkeypatch):
    _answer_with(monkeypatch, [])

    assert fetch_crosswalks(str(output_path)) == 1
    assert output_path.read_text(encoding="utf-8") == "이전"


@pytest.mark.parametrize(
    ("content", "error"),
    [
        ("위도,경도,횡단보도연장,보행자신호등유무\n,,12,Y\n", SystemExit),
        ("위도,경도,횡단보도연장(m),보행자신호등유무\n37.46,126.73,12,Y\n", KeyError),
    ],
    ids=["no_usable_rows", "length_column_renamed"],
)
def test_fetch_crosswalks_unreadable_region_keeps_previous_file(content, error, output_path, monkeypatch):
    _answer_with(
        monkeypatch, [_ITEM.format("gwacheon", "경기도_과천시") + _ITEM.format("namdong", "인천광역시_남동구")]
    )
    monkeypatch.setitem(_FILES, "uddi:namdong", content)

    with pytest.raises(error):
        fetch_crosswalks(str(output_path))
    assert output_path.read_text(encoding="utf-8") == "이전"
