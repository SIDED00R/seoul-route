"""서울시 횡단보도 위치를 열린데이터광장에서 받아 양 끝 좌표를 CSV로 저장한다.

.env 의 SEOUL_OPENAPI_KEY 가 필요하다. 모든 쪽을 받은 뒤에만 이전 파일을 바꾼다.
"""

import argparse
import csv
import http.client
import itertools
import json
import os
import re
import sys
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor

_DIRECTORY = os.path.dirname(os.path.abspath(__file__))
_DOTENV_PATH = os.path.join(os.path.dirname(_DIRECTORY), ".env")
_OUTPUT_PATH = os.path.join(_DIRECTORY, "data", "seoul-crosswalks.csv")
_SERVICE = "tbTraficCrsng"
_PAGE_SIZE = 1000  # 한 번에 받을 수 있는 최대 행 수
_WORKER_COUNT = 4
_LINE_PATTERN = re.compile(r"LINESTRING\s*\((.+)\)")


def _read_api_key() -> str:
    with open(_DOTENV_PATH, encoding="utf-8") as f:
        for line in f:
            name, _, value = line.strip().partition("=")
            if name.strip() == "SEOUL_OPENAPI_KEY" and (value := value.strip().strip("'\"")):
                return value
    raise SystemExit("SEOUL_OPENAPI_KEY 가 .env 에 없다")


def _fetch_page(key: str, first: int) -> dict:
    """first 번째 행부터 한 쪽을 받는다. 통신 오류와 서버 오류 응답은 3번까지 시도하고, 429 를 뺀 4xx 는 바로 실패한다.

    주소에 키가 들어 있어 오류 문구에는 주소를 넣지 않는다.
    """
    url = f"http://openapi.seoul.go.kr:8088/{key}/json/{_SERVICE}/{first}/{first + _PAGE_SIZE - 1}/"
    for attempt in range(3):
        try:
            with urllib.request.urlopen(url, timeout=60) as response:
                payload = json.load(response)
            if _SERVICE in payload:
                return payload[_SERVICE]
            reason = str(payload.get("RESULT", payload))
        except ValueError as e:  # 잘못된 키는 JSON 요청에도 XML 로 온다
            raise SystemExit(f"{first}번째 행부터 JSON 이 아닌 응답이 왔다. SEOUL_OPENAPI_KEY 를 확인한다") from e
        except (OSError, http.client.HTTPException) as e:
            reason = f"{type(e).__name__}: {e}".replace(key, "***")
            if isinstance(e, urllib.error.HTTPError) and e.code < 500 and e.code != 429:
                break
        if attempt < 2:
            print(f"{first}번째 행부터 다시 시도({attempt + 1}/3): {reason}", file=sys.stderr)
            time.sleep(2**attempt)
    raise SystemExit(f"{first}번째 행부터 받지 못했다: {reason}")


def _parse_ends(row: dict) -> tuple[str, str, str, str] | None:
    """횡단보도 선의 (시작 위도, 시작 경도, 끝 위도, 끝 경도). 선이 아니라 점인 행은 None."""
    match = _LINE_PATTERN.match(row.get("LNKG_WKT") or "")
    if not match:
        return None
    points = [point.split() for point in match[1].split(",")]
    (start_longitude, start_latitude), (end_longitude, end_latitude) = points[0], points[-1]
    return start_latitude, start_longitude, end_latitude, end_longitude


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    key = _read_api_key()
    first_page = _fetch_page(key, 1)
    total = int(first_page["list_total_count"])
    with ThreadPoolExecutor(_WORKER_COUNT) as executor:
        pages = executor.map(lambda first: _fetch_page(key, first), range(1 + _PAGE_SIZE, total + 1, _PAGE_SIZE))
        rows = list(itertools.chain.from_iterable(page["row"] for page in [first_page, *pages]))
    crosswalks = sorted({ends for row in rows if (ends := _parse_ends(row))})
    if len(rows) != total or not crosswalks:
        print(f"덜 받았다: {total}행 중 {len(rows)}행, 횡단보도 {len(crosswalks)}곳", file=sys.stderr)
        return 1
    with open(_OUTPUT_PATH, "w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["start_lat", "start_lon", "end_lat", "end_lon"])
        writer.writerows(crosswalks)
    print(f"횡단보도 {len(crosswalks)}곳 → {_OUTPUT_PATH}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
