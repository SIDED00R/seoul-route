"""KRIC API에서 코레일·민자 노선의 역과 요일별 시각표를 CSV로 저장한다."""

import argparse
import csv
import http.client
import json
import os
import ssl
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

import certifi

# 레일포털의 루트 인증서(DigiCert TLS RSA4096 Root G5)가 Windows 저장소에 아직 없는 PC 가 있다. Windows 는 자기 인증서 검증
# 기능을 쓰는 프로그램이 접속할 때에만 새 루트를 받아 와, 저장소를 읽기만 하는 파이썬은 검증에 실패한다.
_TLS_CONTEXT = ssl.create_default_context(cafile=certifi.where())
_BASE_URL = "https://openapi.kric.go.kr/openapi/"
_ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
_OUT_STATIONS = os.path.join(_ROOT, "otp", "data", "kric-stations.csv")
_OUT_TIMETABLE = os.path.join(_ROOT, "otp", "data", "kric-timetable.csv")
_PAUSE_SECONDS = 0.15  # 레일포털은 "과도한 트래픽 시 제한" 만 명시(한도 미공개)

# (파일럿 route_id 의 노선 코드 RR_ACC1_S-1-<code>-…, 레일포털 운영기관 코드, 선 코드)
_TARGETS = [
    ("KJ", "KR", "K4"),  # 경의중앙
    ("SD", "KR", "K1"),  # 수인분당
    ("GC", "KR", "K2"),  # 경춘
    ("KK", "KR", "K5"),  # 경강
    ("AP", "AR", "A1"),  # 공항철도
    ("SB", "DX", "D1"),  # 신분당
    ("UI", "UL", "U1"),  # 의정부경전철
    ("SL", "SL", "L1"),  # 신림선
    ("WS", "UI", "UI"),  # 우이신설
    ("KP", "GM", "G1"),  # 김포골드라인
    ("I1", "IC", "I1"),  # 인천1호선
    ("I2", "IC", "I2"),  # 인천2호선
    ("SH", "KR", "WS"),  # 서해선 일산~부천종합운동장
    ("SH", "SW", "WS"),  # 서해선 소사~원시
]
_DAYS = ("8", "7", "9")  # dayCd: 8 평일, 7 토요일, 9 휴일


def _read_api_key() -> str:
    with open(os.path.join(_ROOT, ".env"), encoding="utf-8") as f:
        for line in f:
            if line.startswith("KRIC_API_KEY="):
                value = line.split("=", 1)[1].strip()
                # 값을 감싼 따옴표는 벗긴다(backend config·deploy/release.ps1 과 같은 규칙).
                if len(value) >= 2 and value[0] == value[-1] and value[0] in "'\"":
                    value = value[1:-1]
                if value:
                    return value
    print("KRIC_API_KEY 가 .env 에 없다", file=sys.stderr)
    sys.exit(1)


def _call(key: str, path: str, **parameters: str) -> list:
    parameters.update(serviceKey=key, format="json")
    url = _BASE_URL + path + "?" + urllib.parse.urlencode(parameters)
    shown = {name: value for name, value in parameters.items() if name != "serviceKey"}
    for attempt in range(3):
        try:
            with urllib.request.urlopen(url, timeout=60, context=_TLS_CONTEXT) as response:
                payload = json.loads(response.read().decode("utf-8"))
            # resultCode 00은 성공, 03은 정상적인 빈 결과이며 나머지는 오류다.
            header = payload.get("header") or {}
            code = str(header.get("resultCode", ""))
            if code == "03":
                return []
            if code == "00":
                body = payload.get("body")
                return body if isinstance(body, list) else []
            raise RuntimeError(f"resultCode {code} {header.get('resultMsg', '')}")
        except (OSError, http.client.HTTPException, json.JSONDecodeError, RuntimeError) as e:
            message = str(e).replace(key, "***")
            is_rejected = isinstance(e, urllib.error.HTTPError) and e.code < 500 and e.code != 429
            if is_rejected or attempt == 2:
                raise RuntimeError(f"{path} {shown}: {message}") from e
            print(f"{path} {shown} 다시 시도({attempt + 1}/3): {message}", file=sys.stderr)
            time.sleep(2)


def _fetch_station_timetable(key: str, pilot: str, operator_code: str, line_code: str, station_code: str) -> list[list]:
    """역 하나의 요일별 시각표 행을 받는다."""
    rows = []
    for day in _DAYS:
        for record in _call(
            key,
            "convenientInfo/stationTimetable",
            railOprIsttCd=operator_code,
            lnCd=line_code,
            stinCd=station_code,
            dayCd=day,
        ):
            rows.append(
                [
                    pilot,
                    day,
                    record["trnNo"],
                    station_code,
                    record.get("arvTm") or "",
                    record.get("dptTm") or "",
                    record.get("orgStinCd") or "",
                    record.get("tmnStinCd") or "",
                ]
            )
        time.sleep(_PAUSE_SECONDS)
    return rows


def _fetch_line(key: str, pilot: str, operator_code: str, line_code: str) -> tuple[list[list], list[list]]:
    """노선 하나의 역 행과 시각표 행을 받는다."""
    started_at = time.time()
    route = [
        station
        for station in _call(key, "trainUseInfo/subwayRouteInfo", mreaWideCd="01", lnCd=line_code)
        if station.get("railOprIsttCd") == operator_code
    ]
    route.sort(key=lambda station: int(station["stinConsOrdr"]))
    station_info_by_code = {
        station["stinCd"]: station
        for station in _call(key, "convenientInfo/stationInfo", railOprIsttCd=operator_code, lnCd=line_code)
    }
    name = route[0]["routNm"] if route else ""
    station_rows, timetable_rows = [], []
    for station in route:
        station_info = station_info_by_code.get(station["stinCd"], {})
        station_rows.append(
            [
                pilot,
                operator_code,
                line_code,
                name,
                station["stinCd"],
                station["stinConsOrdr"],
                station["stinNm"].strip(),
                station_info.get("stinLocLat") or "",
                station_info.get("stinLocLon") or "",
            ]
        )
        timetable_rows += _fetch_station_timetable(key, pilot, operator_code, line_code, station["stinCd"])
    print(
        f"{pilot} {name}: 역 {len(route)}, "
        f"좌표 {sum(1 for station in route if station['stinCd'] in station_info_by_code)}, "
        f"시각표 행 {len(timetable_rows)} ({time.time() - started_at:.0f}초)",
        flush=True,
    )
    return station_rows, timetable_rows


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    key = _read_api_key()
    stations_rows = []
    timetables_rows = []
    for pilot, operator_code, line_code in _TARGETS:
        station_rows, timetable_rows = _fetch_line(key, pilot, operator_code, line_code)
        # 행이 적은 노선은 통째로 비어도 전체가 조금만 줄어 갱신의 급감 검사에 걸리지 않는다.
        if not station_rows or not timetable_rows:
            print(f"{pilot}({operator_code} {line_code}) 응답이 비어 이전 파일을 그대로 둔다", file=sys.stderr)
            return 1
        stations_rows += station_rows
        timetables_rows += timetable_rows
    with open(_OUT_STATIONS, "w", encoding="utf-8", newline="") as f:
        writer = csv.writer(f)
        writer.writerow(["line", "opr", "ln_cd", "ln_name", "stin_cd", "order", "name", "lat", "lon"])
        writer.writerows(stations_rows)
    with open(_OUT_TIMETABLE, "w", encoding="utf-8", newline="") as f:
        writer = csv.writer(f)
        writer.writerow(["line", "day", "trn_no", "stin_cd", "arv", "dep", "org", "tmn"])
        writer.writerows(timetables_rows)
    print(f"역 {len(stations_rows)}행 → {_OUT_STATIONS}\n시각표 {len(timetables_rows)}행 → {_OUT_TIMETABLE}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
