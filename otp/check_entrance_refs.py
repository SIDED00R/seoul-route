"""지하철 출입구 번호를 카카오 장소와 대조해 어긋난 곳을 보고한다(이슈 #189).

data/seoul-gtfs.zip 의 출입구("<역> N번 출구", OSM 출입구 + 오버라이드)를 역마다 카카오 키워드 검색
"<역>역 N번출구"(분류 '지하철출구')와 견준다. 우리 번호가 가리키는 자리와 카카오 같은 번호 자리가 _MATCH_METERS 넘게
떨어졌거나, 카카오에만 있거나 우리에만 있는 출구를 오버라이드 후보로 적는다. 결과는 보고서뿐이고 데이터는 고치지
않는다 — 고칠지는 사람이 보고 osm-overrides.json 에 근거와 함께 넣는다.

  python otp/check_entrance_refs.py --out <보고서.md> [--limit N]
.env 의 KAKAO_REST_API_KEY 가 필요하다. 역마다 1번부터 우리 최대 번호 + _EXTRA_NUMBERS 까지(우리에 없는 중간 번호 포함)와
우리 부번호(5-1 등)를 하나씩 조회한다. 조회가 끝내 실패하면 그때까지의 결과와 "중단:" 줄을 보고서에 남기고 1 로 끝난다.
"""

import argparse
import csv
import http.client
import io
import json
import math
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import zipfile
from dataclasses import dataclass, field

_DIRECTORY = os.path.dirname(os.path.abspath(__file__))
_GTFS = os.path.join(_DIRECTORY, "data", "seoul-gtfs.zip")
_DOTENV_PATH = os.path.join(os.path.dirname(_DIRECTORY), ".env")
_KAKAO_URL = "https://dapi.kakao.com/v2/local/search/keyword.json"
# 거리 기준. 보고서에 오탐(같은 출구를 다르다고 함)·누락이 나오면 그 사례 거리로 다시 정한다.
_MATCH_METERS = 40.0  # 같은 출구로 보는 거리. 길음 대조(실측)의 같은 출구 거리를 덮는 값
_SAME_SPOT_METERS = 20.0  # 번호만 다른 같은 출구로 보는 거리. 측정 없이 정한 값
_STATION_METERS = 800.0  # 역에서 이만큼 안의 카카오 출구만 그 역 것으로 본다. 측정 없이 정한 값
# 우리 최대 번호 뒤로 더 조회할 번호 수. 길음처럼 출구가 새로 생겨 번호가 밀리면 우리 최대 번호 + 1 이 카카오에만 있다.
# 측정 없이 정한 값. 보고서의 "카카오 N번(좌표)이 우리에 없음" 이 마지막 조회 번호에서 나오면 늘린다.
_EXTRA_NUMBERS = 2
_RETRY_STATUS = (429, 500, 502, 503)  # 다시 시도하는 HTTP 상태. 401·403 등은 키 문제라 바로 실패
_EXIT_NAME_PATTERN = re.compile(r"^(?P<base>.+) (?P<ref>\d+(?:-\d+)?)번 출구$")


@dataclass
class Station:
    base: str
    latitude: float
    longitude: float
    exits: dict[str, list[tuple[float, float]]] = field(default_factory=dict)  # 같은 번호 출입구가 여럿인 역이 있다


def _measure_distance_meters(latitude1: float, longitude1: float, latitude2: float, longitude2: float) -> float:
    latitude1_radians, latitude2_radians = math.radians(latitude1), math.radians(latitude2)
    haversine = (
        math.sin((latitude2_radians - latitude1_radians) / 2) ** 2
        + math.cos(latitude1_radians)
        * math.cos(latitude2_radians)
        * math.sin(math.radians(longitude2 - longitude1) / 2) ** 2
    )
    return 2 * 6371000 * math.asin(math.sqrt(haversine))


def _parse_exit_number(exit_number: str) -> tuple[int, int]:
    main, _, branch_number = exit_number.partition("-")
    return int(main), int(branch_number or 0)


def load_stations(path: str) -> dict[str, Station]:
    """GTFS 부모역 중 번호 붙은 출입구가 있는 역."""
    with zipfile.ZipFile(path) as archive:
        rows = list(csv.DictReader(io.TextIOWrapper(archive.open("stops.txt"), "utf-8-sig")))
    out = {
        row["stop_id"]: Station(row["stop_name"], float(row["stop_lat"]), float(row["stop_lon"]))
        for row in rows
        if row.get("location_type") == "1"
    }
    for row in rows:
        match = _EXIT_NAME_PATTERN.match(row["stop_name"])
        if row.get("location_type") == "2" and match and row.get("parent_station") in out:
            out[row["parent_station"]].exits.setdefault(match["ref"], []).append(
                (float(row["stop_lat"]), float(row["stop_lon"]))
            )
    return {station_id: station for station_id, station in out.items() if station.exits}


def compare(ours: dict[str, list[tuple[float, float]]], theirs: dict[str, tuple[float, float]]) -> list[str]:
    """어긋난 출구를 사람이 읽는 문장으로. 비면 맞다. 우리 번호 하나에 출입구가 여럿이면 가장 가까운 것으로 본다."""

    def find_nearest_meters(points: list[tuple[float, float]], latitude: float, longitude: float) -> float:
        return min(_measure_distance_meters(latitude, longitude, *point) for point in points)

    issues = []
    for exit_number in sorted(theirs, key=_parse_exit_number):
        latitude, longitude = theirs[exit_number]
        if exit_number in ours and find_nearest_meters(ours[exit_number], latitude, longitude) <= _MATCH_METERS:
            continue
        spot = [
            our_number
            for our_number, points in ours.items()
            if our_number != exit_number and find_nearest_meters(points, latitude, longitude) <= _SAME_SPOT_METERS
        ]
        if spot:
            issues.append(f"카카오 {exit_number}번 자리가 우리 {spot[0]}번")
        elif exit_number in ours:
            issues.append(
                f"{exit_number}번 위치가 {find_nearest_meters(ours[exit_number], latitude, longitude):.0f}m 다름"
            )
        else:
            issues.append(f"카카오 {exit_number}번({latitude:.6f},{longitude:.6f})이 우리에 없음")
    stale = [
        our_number
        for our_number, points in ours.items()
        if all(find_nearest_meters(points, *their_point) > _MATCH_METERS for their_point in theirs.values())
    ]
    if stale and theirs:
        issues.append("카카오에 없는 우리 출구 " + ",".join(sorted(stale, key=_parse_exit_number)))
    return issues


def _load_key(path: str) -> str:
    with open(path, encoding="utf-8") as f:
        for line in f:
            if line.startswith("KAKAO_REST_API_KEY="):
                value = line.split("=", 1)[1].strip()
                # 값을 감싼 따옴표는 벗긴다(backend config·deploy/release.ps1·fetch_kric_timetable.py 와 같은 규칙).
                if len(value) >= 2 and value[0] == value[-1] and value[0] in "'\"":
                    value = value[1:-1]
                return value
    raise SystemExit("KAKAO_REST_API_KEY 가 .env 에 없다")


def _search(key: str, query: str) -> list[dict]:
    """3번까지 시도한다. _RETRY_STATUS·네트워크 오류·타임아웃은 다시 시도하고, 마지막 시도의 오류는 그대로 낸다."""
    url = _KAKAO_URL + "?" + urllib.parse.urlencode({"query": query, "size": 15})
    request = urllib.request.Request(url, headers={"Authorization": "KakaoAK " + key})
    for attempt in range(3):
        try:
            with urllib.request.urlopen(request, timeout=20) as response:
                return json.load(response)["documents"]
        except urllib.error.HTTPError as e:  # URLError 의 하위라 먼저 본다
            if e.code not in _RETRY_STATUS or attempt == 2:
                raise
        except (urllib.error.URLError, TimeoutError, ConnectionError, http.client.IncompleteRead):
            if attempt == 2:
                raise
        time.sleep(2**attempt)
    raise AssertionError("마지막 시도는 돌려주거나 오류를 낸다")


def fetch_kakao_exits(key: str, station: Station) -> dict[str, tuple[float, float]]:
    """1번부터 우리 최대 번호 + _EXTRA_NUMBERS 까지와 우리 부번호를 조회해 카카오 출구 좌표를 모은다. 카카오 이름은
    "<역>역 <노선> N번출구" 이고 노선 없이 찾으면 상점 이름에 밀려 빠지기도 해서, 못 찾은 번호는 그 역 결과에서 본 노선
    이름을 붙여 다시 찾는다."""
    pattern = re.compile(r"^" + re.escape(station.base) + r"역\s*(?:(?P<line>\S+)\s+)?(?P<ref>\d+(?:-\d+)?)번\s*출구$")
    top = max(_parse_exit_number(number)[0] for number in station.exits)
    exit_numbers = sorted(
        set(station.exits) | {str(number) for number in range(1, top + _EXTRA_NUMBERS + 1)}, key=_parse_exit_number
    )
    found: dict[str, tuple[float, float]] = {}
    lines: list[str] = []

    def collect(query: str) -> None:
        for document in _search(key, query):
            match = pattern.match(document["place_name"])
            latitude, longitude = float(document["y"]), float(document["x"])
            if (
                match
                and "지하철출구" in document.get("category_name", "")
                and _measure_distance_meters(station.latitude, station.longitude, latitude, longitude)
                <= _STATION_METERS
            ):
                found.setdefault(match["ref"], (latitude, longitude))
                if match["line"] and match["line"] not in lines:
                    lines.append(match["line"])
        time.sleep(0.05)

    for exit_number in exit_numbers:
        collect(f"{station.base}역 {exit_number}번출구")
    for exit_number in exit_numbers:
        for line in lines:
            if exit_number in found:
                break
            collect(f"{station.base}역 {line} {exit_number}번출구")
    return found


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", required=True)
    parser.add_argument("--limit", type=int, default=0, help="앞에서 N 개 역만(시험용)")
    args = parser.parse_args()
    key = _load_key(_DOTENV_PATH)
    stations = sorted(load_stations(_GTFS).values(), key=lambda station: station.base)
    if args.limit:
        stations = stations[: args.limit]
    lines, bad, none, checked, stopped = [], 0, 0, 0, ""
    for station in stations:
        try:
            theirs = fetch_kakao_exits(key, station)
        except Exception as e:  # noqa: BLE001 항목별 처리(재시도를 다 쓴 네트워크 오류·인증 실패 등. 그때까지의 결과는 남긴다)
            stopped = f"중단: {station.base} 조회 실패 — {type(e).__name__}: {e}"
            break
        checked += 1
        if not theirs:
            none += 1
            continue
        issues = compare(station.exits, theirs)
        if issues:
            bad += 1
            lines.append(f"- {station.base}: " + " / ".join(issues))
    summary = f"역 {checked}/{len(stations)}곳 대조, 어긋남 {bad}곳, 카카오 출구를 못 찾은 역 {none}곳"
    if stopped:
        summary = f"{stopped} — 그 앞까지 {summary}"
    with open(args.out, "w", encoding="utf-8") as f:
        f.write(f"# 지하철 출입구 번호 대조 {time.strftime('%Y-%m-%d %H:%M')}\n\n{summary}\n\n")
        f.write("\n".join(lines) + ("\n" if lines else ""))
    print(summary)
    return 1 if stopped else 0


if __name__ == "__main__":
    sys.exit(main())
