"""소상공인시장진흥공단 상가(상권)정보에서 서울 상가를 뽑아 장소 부분 일치 검색용 CSV 로 저장한다.

실행: python otp/fetch_shop_places.py [내려받은.zip]
zip 을 주지 않으면 공공데이터포털에서 현재 판을 내려받는다(로그인 불필요, 전국 약 350MB).
"""

import _csv
import argparse
import csv
import io
import os
import re
import sys
import tempfile
import urllib.parse
import urllib.request
import zipfile
from collections.abc import Iterable

_PAGE = "https://www.data.go.kr/data/15083033/fileData.do"
_META_URL = "https://www.data.go.kr/tcs/dss/selectFileDataDownload.do"
_FILE_URL = "https://www.data.go.kr/cmm/cmm/fileDownload.do?atchFileId={}&fileDetailSn={}"
_OUTPUT_PATH = os.path.join(os.path.dirname(__file__), "data", "shop-places-seoul.csv")
_REQUEST_HEADERS = {"User-Agent": "Mozilla/5.0", "Referer": _PAGE}

# 원본 열(0부터): 상가업소번호 0, 상호명 1, 지점명 2, 상권업종소분류명 8, 시도명 12, 지번주소 24, 도로명주소 31, 경도 37, 위도 38
_COLUMNS = {"id": 0, "name": 1, "branch": 2, "category": 8, "sido": 12, "jibun": 24, "road": 31, "lon": 37, "lat": 38}


def _download(path: str) -> None:
    with urllib.request.urlopen(urllib.request.Request(_PAGE, headers=_REQUEST_HEADERS), timeout=60) as response:
        page = response.read().decode("utf-8", "replace")
    # 분기마다 새 판이 나오면서 파일 ID 가 바뀌므로 페이지에서 그때그때 찾는다.
    match = re.search(r"fn_fileDataDown\('15083033',\s*'(uddi:[0-9a-f-]+)'", page)
    if not match:
        raise SystemExit(f"데이터 페이지에서 파일 정보를 찾지 못함: {_PAGE}")
    form = urllib.parse.urlencode(
        {
            "publicDataPk": "15083033",
            "publicDataDetailPk": match.group(1),
            "atchFileId": "",
            "fileDetailSn": "1",
            "publicDataTyCode": "PR0051",
        }
    ).encode()
    request = urllib.request.Request(
        _META_URL, data=form, headers={**_REQUEST_HEADERS, "X-Requested-With": "XMLHttpRequest"}
    )
    with urllib.request.urlopen(request, timeout=60) as response:
        meta = response.read().decode("utf-8")
    file_id = re.search(r'"atchFileId"\s*:\s*"(FILE_\d+)"', meta)
    detail_number = re.search(r'"fileDetailSn"\s*:\s*"?(\d+)', meta)
    if not file_id or not detail_number:
        raise SystemExit("내려받기 정보 응답에 파일 ID 가 없음")
    print("내려받는 중:", file_id.group(1))
    request = urllib.request.Request(
        _FILE_URL.format(file_id.group(1), detail_number.group(1)), headers=_REQUEST_HEADERS
    )
    with urllib.request.urlopen(request, timeout=600) as response, open(path, "wb") as f:
        while chunk := response.read(1 << 20):
            f.write(chunk)


def _decode_zip_name(entry: zipfile.ZipInfo) -> str:
    # 파일 이름은 cp949 로 적혀 있어 zipfile 이 cp437 로 잘못 읽는다. 유니코드 경로 확장 필드가 있는 항목은 이미
    # 제대로 읽혀 cp437 로 되돌릴 수 없다.
    try:
        return entry.filename.encode("cp437").decode("cp949")
    except (UnicodeEncodeError, UnicodeDecodeError):
        return entry.filename


def _write_seoul_rows(rows: Iterable[list[str]], writer: _csv.Writer) -> tuple[int, int]:
    """좌표와 이름이 있는 서울 상가 행만 쓰고 (쓴 행 수, 건너뛴 행 수)를 돌려준다."""
    kept = skipped = 0
    writer.writerow(["id", "name", "branch", "category", "address", "lon", "lat"])
    for row in rows:
        try:
            longitude, latitude = float(row[_COLUMNS["lon"]]), float(row[_COLUMNS["lat"]])
        except (ValueError, IndexError):
            skipped += 1
            continue
        if row[_COLUMNS["sido"]] != "서울특별시" or not row[_COLUMNS["name"]].strip():
            skipped += 1
            continue
        address = row[_COLUMNS["road"]].strip() or row[_COLUMNS["jibun"]].strip()
        writer.writerow(
            [
                row[_COLUMNS["id"]],
                row[_COLUMNS["name"]].strip(),
                row[_COLUMNS["branch"]].strip(),
                row[_COLUMNS["category"]].strip(),
                address,
                f"{longitude:.7f}",
                f"{latitude:.7f}",
            ]
        )
        kept += 1
    return kept, skipped


def _convert(source_path: str) -> None:
    """zip 의 서울 CSV 를 _OUTPUT_PATH.part 에 끝까지 쓴 뒤 _OUTPUT_PATH 로 바꿔 넣는다. 도중에 실패하면 기존 파일은 그대로다."""
    part = _OUTPUT_PATH + ".part"
    try:
        with zipfile.ZipFile(source_path) as archive:
            seoul = [
                entry
                for entry in archive.infolist()
                if "_서울_" in _decode_zip_name(entry) and _decode_zip_name(entry).endswith(".csv")
            ]
            if len(seoul) != 1:
                raise SystemExit(f"zip 안에 서울 CSV 가 하나가 아님: {[_decode_zip_name(entry) for entry in seoul]}")
            name = _decode_zip_name(seoul[0])
            with archive.open(seoul[0]) as f, open(part, "w", encoding="utf-8", newline="") as out:
                rows = csv.reader(io.TextIOWrapper(f, encoding="utf-8-sig"))
                head = next(rows)
                if head[_COLUMNS["name"]] != "상호명" or head[_COLUMNS["lat"]] != "위도":
                    raise SystemExit(f"열 구성이 바뀜: {head}")
                kept, skipped = _write_seoul_rows(rows, csv.writer(out))
        if kept == 0:
            raise SystemExit(f"{name}: 서울 상가가 0곳(열 구성이 바뀌었을 수 있음)")
        # 쓰기 파일을 닫은 뒤에 바꾼다. Windows 는 열린 파일을 바꿔 넣지 못한다.
        os.replace(part, _OUTPUT_PATH)
    except BaseException:
        if os.path.exists(part):
            os.remove(part)
        raise
    print(f"{name}: {kept}곳 → {_OUTPUT_PATH} (좌표·이름 없음·서울 밖 {skipped}곳 제외)")


def main() -> int:
    parser = argparse.ArgumentParser(description="서울 상가를 뽑아 장소 부분 일치 검색용 CSV 로 저장한다")
    parser.add_argument("zip_path", nargs="?", help="내려받은 zip. 주지 않으면 공공데이터포털에서 받는다(약 350MB)")
    source_path = parser.parse_args().zip_path
    temporary_path = None
    try:
        if source_path is None:
            file_descriptor, temporary_path = tempfile.mkstemp(suffix=".zip")
            os.close(file_descriptor)
            _download(temporary_path)
            source_path = temporary_path
        _convert(source_path)
    finally:
        if temporary_path and os.path.exists(temporary_path):
            os.remove(temporary_path)
    return 0


if __name__ == "__main__":
    sys.exit(main())
