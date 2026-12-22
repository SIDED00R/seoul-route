"""외부 API 표본 실측 (Phase 0). .env 의 키로 각 API 를 1~3회 호출해 응답 형식·건수를 요약한다.

실행: python otp/spike/probe_apis.py
출력: 콘솔 요약 + otp/spike/samples/*.json (응답 앞부분, 키는 URL 에만 있고 본문에는 없다)
키·URL 은 절대 출력하지 않는다.
"""

import json
import os
import sys
import urllib.parse
import urllib.request

_ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
_SAMPLES = os.path.join(_ROOT, "otp", "spike", "samples")


def _load_dotenv_values() -> dict[str, str]:
    dotenv_values = {}
    with open(os.path.join(_ROOT, ".env"), encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if line and not line.startswith("#") and "=" in line:
                name, value = line.split("=", 1)
                value = value.strip()
                if len(value) >= 2 and value[0] == value[-1] and value[0] in "'\"":
                    value = value[1:-1]
                dotenv_values[name] = value
    return dotenv_values


def _get_json(url: str, label: str) -> dict | None:
    try:
        with urllib.request.urlopen(url, timeout=60) as response:
            raw = response.read()
    except urllib.error.HTTPError as e:
        print(f"  [{label}] HTTP {e.code}: {e.read()[:200]!r}")
        return None
    try:
        data = json.loads(raw)
    except ValueError:
        print(f"  [{label}] JSON 아님, 앞 300자: {raw[:300]!r}")
        return None
    os.makedirs(_SAMPLES, exist_ok=True)
    with open(os.path.join(_SAMPLES, f"{label}.json"), "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=1)
    return data


# ws.bus.go.kr / openapi.seoul.go.kr 는 443 미개방(실측 2026-09-12) → http 유지.
def _probe_bikelist(key: str) -> None:
    print("## 따릉이 bikeList (열린데이터광장)")
    data = _get_json(f"http://openapi.seoul.go.kr:8088/{key}/json/bikeList/1/5/", "bikeList_p1")
    if not data:
        return
    body = data.get("rentBikeStatus") or data
    total = body.get("list_total_count")
    rows = body.get("row", [])
    print(f"  list_total_count={total}  1페이지 row={len(rows)}  RESULT={body.get('RESULT')}")
    if rows:
        print(f"  필드: {sorted(rows[0].keys())}")
        print(f"  예시: {rows[0]}")
    # list_total_count 는 전체가 아니라 요청 범위의 건수를 돌려준다(실측: 1/5 요청 → 5).
    # 전체 건수는 1,000행씩 넘기며 짧은 페이지가 나올 때까지 세야 한다.
    total_rows, ids = 0, set()
    for page in range(1, 10):
        page_data = _get_json(
            f"http://openapi.seoul.go.kr:8088/{key}/json/bikeList/{(page - 1) * 1000 + 1}/{page * 1000}/",
            f"bikeList_p{page}",
        )
        if not page_data:
            break
        rows = (page_data.get("rentBikeStatus") or page_data).get("row", [])
        total_rows += len(rows)
        ids.update(row["stationId"] for row in rows)
        if len(rows) < 1000:
            break
    print(f"  → 전체 row={total_rows} 고유 stationId={len(ids)} ({page}콜)")


def _probe_bus(key: str) -> None:
    print("## 서울 버스 노선정보 (공공데이터포털, ws.bus.go.kr)")
    query = urllib.parse.urlencode({"serviceKey": key, "strSrch": "271", "resultType": "json"})
    data = _get_json(f"http://ws.bus.go.kr/api/rest/busRouteInfo/getBusRouteList?{query}", "bus_getBusRouteList")
    if not data:
        return
    header = data.get("msgHeader", {})
    items = data.get("msgBody", {}).get("itemList") or []
    print(
        f"  getBusRouteList(strSrch=271): headerCd={header.get('headerCd')} {header.get('headerMsg')}  건수={len(items)}"
    )
    if not items:
        return
    print(f"  필드: {sorted(items[0].keys())}")
    print(f"  예시: {items[0]}")
    route_id = items[0]["busRouteId"]
    query = urllib.parse.urlencode({"serviceKey": key, "busRouteId": route_id, "resultType": "json"})
    data = _get_json(f"http://ws.bus.go.kr/api/rest/busRouteInfo/getRouteInfo?{query}", "bus_getRouteInfo")
    if data:
        route_information = (data.get("msgBody", {}).get("itemList") or [{}])[0]
        print(
            f"  getRouteInfo: 첫차={route_information.get('firstBusTm')} 막차={route_information.get('lastBusTm')} "
            f"배차={route_information.get('term')}분 "
            f"저상첫차={route_information.get('firstLowTm')} 노선길이={route_information.get('length')}km"
        )
    data = _get_json(f"http://ws.bus.go.kr/api/rest/busRouteInfo/getStaionByRoute?{query}", "bus_getStaionByRoute")
    if data:
        stops = data.get("msgBody", {}).get("itemList") or []
        print(f"  getStaionByRoute: 정류장 {len(stops)}개  필드: {sorted(stops[0].keys()) if stops else '-'}")
        if stops:
            stop = stops[0]
            print(
                f"  예시: seq={stop.get('seq')} {stop.get('stationNm')} gps=({stop.get('gpsY')},{stop.get('gpsX')}) "
                f"sectSpd={stop.get('sectSpd')} fullSectDist={stop.get('fullSectDist')} trnstnid={stop.get('trnstnid')}"
            )
    query = urllib.parse.urlencode({"serviceKey": key, "busRouteId": route_id, "resultType": "json"})
    data = _get_json(f"http://ws.bus.go.kr/api/rest/busRouteInfo/getRoutePath?{query}", "bus_getRoutePath")
    if data:
        points = data.get("msgBody", {}).get("itemList") or []
        print(f"  getRoutePath: 좌표점 {len(points)}개 (shapes.txt 용)")


def _probe_subway(key: str) -> None:
    print("## TAGO 지하철정보 (공공데이터포털)")
    # 2022-09 TAGO 개편 후 경로는 /1613000/SubwayInfo, 오퍼레이션명은 대문자 Get… 이다.
    # 구 경로(SubwayInfoService/getKwrd…)는 NO_OPENAPI_SERVICE_ERROR(12) 를 낸다(실측 2026-09-12).
    base_url = "https://apis.data.go.kr/1613000/SubwayInfo"
    station = _search_subway_stations(key, base_url)
    if station is None:
        return
    _probe_subway_timetable(key, base_url, station["subwayStationId"])


def _search_subway_stations(key: str, base_url: str) -> dict | None:
    query = urllib.parse.urlencode(
        {"serviceKey": key, "subwayStationName": "서울", "_type": "json", "numOfRows": 20, "pageNo": 1}
    )
    data = _get_json(f"{base_url}/GetKwrdFndSubwaySttnList?{query}", "subway_GetKwrdFndSubwaySttnList")
    if not data:
        return None
    response = data.get("response", {})
    header = response.get("header", {})
    items = response.get("body", {}).get("items", {}).get("item") or []
    if isinstance(items, dict):
        items = [items]
    print(
        f"  역 검색(서울): resultCode={header.get('resultCode')} {header.get('resultMsg')}  "
        f"totalCount={response.get('body', {}).get('totalCount')} 건수={len(items)}"
    )
    if not items:
        return None
    print(f"  필드: {sorted(items[0].keys())}  ← 좌표 없음: 역 좌표는 별도 소스 필요")
    for item in items[:5]:
        print(f"   - {item}")
    return items[0]


def _probe_subway_timetable(key: str, base_url: str, station_id: str) -> None:
    query = urllib.parse.urlencode(
        {
            "serviceKey": key,
            "subwayStationId": station_id,
            "dailyTypeCode": "01",
            "upDownTypeCode": "U",
            "_type": "json",
            "numOfRows": 500,
            "pageNo": 1,
        }
    )
    data = _get_json(f"{base_url}/GetSubwaySttnAcctoSchdulList?{query}", "subway_GetSubwaySttnAcctoSchdulList")
    if data:
        response = data.get("response", {})
        body = response.get("body", {})
        items = body.get("items", {}).get("item") or []
        if isinstance(items, dict):
            items = [items]
        print(f"  역별 시간표({station_id}, 평일, 상행): totalCount={body.get('totalCount')} 건수={len(items)}")
        if items:
            print(f"  필드: {sorted(items[0].keys())}")
            print(f"  예시: {items[0]}")


def main() -> int:
    dotenv_values = _load_dotenv_values()
    seoul_key = dotenv_values.get("SEOUL_OPENAPI_KEY", "")
    data_go_kr_key = dotenv_values.get("DATA_GO_KR_KEY", "")
    if "%" in data_go_kr_key:  # 공공데이터포털 Encoding 키면 디코딩해서 urlencode 에 맡긴다
        data_go_kr_key = urllib.parse.unquote(data_go_kr_key)
    if not seoul_key or not data_go_kr_key:
        print("키 없음: SEOUL_OPENAPI_KEY / DATA_GO_KR_KEY 를 .env 에 넣어라", file=sys.stderr)
        return 1
    _probe_bikelist(seoul_key)
    print()
    _probe_bus(data_go_kr_key)
    print()
    _probe_subway(data_go_kr_key)
    return 0


if __name__ == "__main__":
    sys.exit(main())
