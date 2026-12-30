"""경기도와 인천의 시군구가 공공데이터포털에 낸 횡단보도를 받아 점과 길이, 신호 유무를 CSV로 저장한다.

실행: cd otp && python -m osm.fetch_local_crosswalks   (키와 로그인이 필요 없다)
모든 파일을 받은 뒤에만 이전 파일을 바꾼다.
"""

import argparse
import csv
import http.client
import io
import itertools
import os
import re
import sys
import time
import urllib.error
import urllib.request
from collections.abc import Callable
from concurrent.futures import ThreadPoolExecutor

import data_portal

_OUTPUT_PATH = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data", "local-crosswalks.csv")
_STANDARD_DATASET_ID = "15028201"  # 전국횡단보도표준데이터. 시군구마다 파일이 하나다
_ANYANG_DATASET_ID = "15042415"  # 안양시는 표준데이터에 없고 따로 낸다. 신호등 열이 없고 길이 열의 이름이 다르다
_LIST_URL = "https://www.data.go.kr/tcs/dss/stdFileList.do?publicDataPk={}&pageIndex={}"
_FILE_PATTERN = re.compile(r'data-public-pk="(uddi:[^"]+)"[^>]*>\s*<span[^>]*>[^<]*</span>\s*(\S+)_횡단보도')
_PROVINCES = ("경기도_", "인천광역시_")
_SIGNALS = {"Y": "1", "N": "0"}
_WORKER_COUNT = 4
_MAXIMUM_ATTEMPTS = 3


def _read(label: str, open_response: Callable[[], http.client.HTTPResponse]) -> bytes:
    """응답을 열어 끝까지 읽는다. 통신 오류와 서버 오류는 다시 시도하고, 429 를 뺀 4xx 는 바로 실패한다."""
    for attempt in itertools.count(1):
        try:
            with open_response() as response:
                return response.read()
        except (OSError, http.client.HTTPException) as e:
            is_rejected = isinstance(e, urllib.error.HTTPError) and e.code < 500 and e.code != 429
            if is_rejected or attempt == _MAXIMUM_ATTEMPTS:
                raise SystemExit(f"{label} 받기 실패: {type(e).__name__}: {e}") from e
            print(f"{label} 다시 시도({attempt}/{_MAXIMUM_ATTEMPTS}): {type(e).__name__}: {e}", file=sys.stderr)
            time.sleep(2 ** (attempt - 1))


def _list_standard_files() -> dict[str, str]:
    """표준데이터에 파일을 낸 경기도와 인천의 시군구 이름마다 파일 번호."""
    files = {}
    for page_number in itertools.count(1):
        url = _LIST_URL.format(_STANDARD_DATASET_ID, page_number)
        request = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"})
        page = _read(f"목록 {page_number}쪽", lambda request=request: urllib.request.urlopen(request, timeout=60))
        found = _FILE_PATTERN.findall(page.decode("utf-8"))
        if not found:
            return files
        files |= {region: detail_id for detail_id, region in found if region.startswith(_PROVINCES)}


def _parse_crosswalks(region: str, content: bytes) -> list[tuple[str, float, float, float, str]]:
    """(시군구, 위도, 경도, 길이 m, 신호 유무) 목록. 길이를 적지 않았으면 0, 신호 유무를 적지 않았으면 빈 문자열이다."""
    crosswalks = []
    for row in csv.DictReader(io.StringIO(content.decode("utf-8-sig"))):
        length = row["횡단보도연장" if "횡단보도연장" in row else "횡단보도길이"] or "0"
        signal = _SIGNALS.get(row.get("보행자신호등유무", ""), "")
        try:
            crosswalks.append((region, float(row["위도"]), float(row["경도"]), float(length), signal))
        except ValueError:  # 좌표나 길이를 빠뜨리거나 잘못 적은 행
            continue
    if not crosswalks:
        # 행이 적은 시군구는 통째로 비어도 전체가 조금만 줄어 월간 갱신의 급감 검사에 걸리지 않는다.
        raise SystemExit(f"{region} 파일에서 횡단보도를 한 곳도 읽지 못했다")
    return crosswalks


def fetch_crosswalks(output_path: str) -> int:
    """모든 파일을 받은 뒤에만 output_path 를 쓰고 종료 코드를 돌려준다."""
    files = _list_standard_files()
    if not files:
        print("표준데이터 목록에서 경기도와 인천의 파일을 찾지 못했다", file=sys.stderr)
        return 1

    def fetch(region: str) -> list[tuple[str, float, float, float, str]]:
        content = _read(region, lambda: data_portal.open_file(_STANDARD_DATASET_ID, files[region]))
        return _parse_crosswalks(region, content)

    with ThreadPoolExecutor(_WORKER_COUNT) as executor:
        crosswalks = list(itertools.chain.from_iterable(executor.map(fetch, sorted(files))))
    content = _read("경기도_안양시", lambda: data_portal.open_current_file(_ANYANG_DATASET_ID))
    crosswalks += _parse_crosswalks("경기도_안양시", content)
    with open(output_path, "w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["region", "lat", "lon", "length_meters", "signal"])
        writer.writerows(sorted(crosswalks))
    print(f"시군구 {len(files) + 1}곳의 횡단보도 {len(crosswalks)}곳 → {output_path}")
    return 0


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    return fetch_crosswalks(_OUTPUT_PATH)


if __name__ == "__main__":
    sys.exit(main())
