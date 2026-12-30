"""공공데이터포털(data.go.kr) 파일 데이터의 현재 판을 내려받는다. 로그인이 필요 없는 데이터만 받을 수 있다."""

import re
import urllib.parse
import urllib.request
from http.client import HTTPResponse

_PAGE_URL = "https://www.data.go.kr/data/{}/fileData.do"
_META_URL = "https://www.data.go.kr/tcs/dss/selectFileDataDownload.do"
_FILE_URL = "https://www.data.go.kr/cmm/cmm/fileDownload.do?atchFileId={}&fileDetailSn={}"


def open_current_file(dataset_id: str) -> HTTPResponse:
    """데이터 번호의 현재 판을 내려받는 응답을 연다.

    새 판이 나오면 파일 ID 가 바뀌고 옛 ID 는 계속 옛 판을 주므로(실측), 페이지에서 그때그때 찾는다.
    """
    page_url = _PAGE_URL.format(dataset_id)
    headers = {"User-Agent": "Mozilla/5.0", "Referer": page_url}
    with urllib.request.urlopen(urllib.request.Request(page_url, headers=headers), timeout=60) as response:
        page = response.read().decode("utf-8", "replace")
    match = re.search(rf"fn_fileDataDown\('{dataset_id}',\s*'(uddi:[0-9a-f-]+)'", page)
    if not match:
        raise SystemExit(f"데이터 페이지에서 파일 정보를 찾지 못함: {page_url}")
    return open_file(dataset_id, match.group(1))


def open_file(dataset_id: str, detail_id: str) -> HTTPResponse:
    """데이터에 딸린 파일 하나를 내려받는 응답을 연다. detail_id 는 데이터 페이지에 있는 "uddi:" 로 시작하는 번호다."""
    headers = {"User-Agent": "Mozilla/5.0", "Referer": _PAGE_URL.format(dataset_id)}
    form = urllib.parse.urlencode(
        {
            "publicDataPk": dataset_id,
            "publicDataDetailPk": detail_id,
            "atchFileId": "",
            "fileDetailSn": "1",
            "publicDataTyCode": "PR0051",
        }
    ).encode()
    request = urllib.request.Request(_META_URL, data=form, headers={**headers, "X-Requested-With": "XMLHttpRequest"})
    with urllib.request.urlopen(request, timeout=60) as response:
        meta = response.read().decode("utf-8")
    file_id = re.search(r'"atchFileId"\s*:\s*"(FILE_\d+)"', meta)
    detail_number = re.search(r'"fileDetailSn"\s*:\s*"?(\d+)', meta)
    if not file_id or not detail_number:
        raise SystemExit("내려받기 정보 응답에 파일 ID 가 없음")
    print("내려받는 중:", file_id.group(1))
    file_url = _FILE_URL.format(file_id.group(1), detail_number.group(1))
    return urllib.request.urlopen(urllib.request.Request(file_url, headers=headers), timeout=600)
