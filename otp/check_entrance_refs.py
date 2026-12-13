"""지하철 출입구 번호를 카카오 장소와 대조해 어긋난 곳을 보고한다(이슈 #189).

data/seoul-gtfs.zip 의 출입구("<역> N번 출구", OSM 출입구 + 오버라이드)를 역마다 카카오 키워드 검색
"<역>역 N번출구"(분류 '지하철출구')와 견준다. 우리 번호가 가리키는 자리와 카카오 같은 번호 자리가 MATCH_METERS 넘게
떨어졌거나, 카카오에만 있거나 우리에만 있는 출구를 오버라이드 후보로 적는다. 결과는 보고서뿐이고 데이터는 고치지
않는다 — 고칠지는 사람이 보고 osm-overrides.json 에 근거와 함께 넣는다.

  python otp/check_entrance_refs.py --out <보고서.md> [--limit N]
.env 의 KAKAO_REST_API_KEY 가 필요하다. 역마다 1번부터 우리 최대 번호 + EXTRA_NUMBERS 까지(우리에 없는 중간 번호 포함)와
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

DIR = os.path.dirname(os.path.abspath(__file__))
GTFS = os.path.join(DIR, "data", "seoul-gtfs.zip")
ENV = os.path.join(os.path.dirname(DIR), ".env")
KAKAO_URL = "https://dapi.kakao.com/v2/local/search/keyword.json"
# 거리 기준. 보고서에 오탐(같은 출구를 다르다고 함)·누락이 나오면 그 사례 거리로 다시 정한다.
MATCH_METERS = 40.0  # 같은 출구로 보는 거리. 길음 대조에서 같은 출구는 2~11m 였다(2026-11-28)
SAME_SPOT_METERS = 20.0  # 번호만 다른 같은 출구로 보는 거리. 측정 없이 정한 값(2026-11-28)
STATION_METERS = 800.0  # 역에서 이만큼 안의 카카오 출구만 그 역 것으로 본다. 측정 없이 정한 값(2026-11-28)
# 우리 최대 번호 뒤로 더 조회할 번호 수. 길음처럼 출구가 새로 생겨 번호가 밀리면 우리 최대 번호 + 1 이 카카오에만 있다.
# 측정 없이 정한 값(2026-11-28). 보고서의 "카카오 N번(좌표)이 우리에 없음" 이 마지막 조회 번호에서 나오면 늘린다.
EXTRA_NUMBERS = 2
RETRY_STATUS = (429, 500, 502, 503)  # 다시 시도하는 HTTP 상태. 401·403 등은 키 문제라 바로 실패
REF_RE = re.compile(r"^(?P<base>.+) (?P<ref>\d+(?:-\d+)?)번 출구$")


@dataclass
class Station:
    base: str
    lat: float
    lon: float
    exits: dict[str, list[tuple[float, float]]] = field(default_factory=dict)  # 같은 번호 출입구가 여럿인 역이 있다


def distance_meters(lat1: float, lon1: float, lat2: float, lon2: float) -> float:
    p1, p2 = math.radians(lat1), math.radians(lat2)
    a = math.sin((p2 - p1) / 2) ** 2 + math.cos(p1) * math.cos(p2) * math.sin(math.radians(lon2 - lon1) / 2) ** 2
    return 2 * 6371000 * math.asin(math.sqrt(a))


def ref_key(ref: str) -> tuple[int, int]:
    main, _, sub = ref.partition("-")
    return int(main), int(sub or 0)


def load_stations(path: str) -> dict[str, Station]:
    """GTFS 부모역 중 번호 붙은 출입구가 있는 역."""
    with zipfile.ZipFile(path) as z:
        rows = list(csv.DictReader(io.TextIOWrapper(z.open("stops.txt"), "utf-8-sig")))
    out = {
        r["stop_id"]: Station(r["stop_name"], float(r["stop_lat"]), float(r["stop_lon"]))
        for r in rows
        if r.get("location_type") == "1"
    }
    for r in rows:
        m = REF_RE.match(r["stop_name"])
        if r.get("location_type") == "2" and m and r.get("parent_station") in out:
            out[r["parent_station"]].exits.setdefault(m["ref"], []).append((float(r["stop_lat"]), float(r["stop_lon"])))
    return {k: v for k, v in out.items() if v.exits}


def compare(ours: dict[str, list[tuple[float, float]]], theirs: dict[str, tuple[float, float]]) -> list[str]:
    """어긋난 출구를 사람이 읽는 문장으로. 비면 맞다. 우리 번호 하나에 출입구가 여럿이면 가장 가까운 것으로 본다."""

    def nearest(points: list[tuple[float, float]], lat: float, lon: float) -> float:
        return min(distance_meters(lat, lon, *p) for p in points)

    issues = []
    for ref in sorted(theirs, key=ref_key):
        lat, lon = theirs[ref]
        if ref in ours and nearest(ours[ref], lat, lon) <= MATCH_METERS:
            continue
        spot = [r for r, points in ours.items() if r != ref and nearest(points, lat, lon) <= SAME_SPOT_METERS]
        if spot:
            issues.append(f"카카오 {ref}번 자리가 우리 {spot[0]}번")
        elif ref in ours:
            issues.append(f"{ref}번 위치가 {nearest(ours[ref], lat, lon):.0f}m 다름")
        else:
            issues.append(f"카카오 {ref}번({lat:.6f},{lon:.6f})이 우리에 없음")
    stale = [r for r, points in ours.items() if all(nearest(points, *q) > MATCH_METERS for q in theirs.values())]
    if stale and theirs:
        issues.append("카카오에 없는 우리 출구 " + ",".join(sorted(stale, key=ref_key)))
    return issues


def load_key(path: str) -> str:
    with open(path, encoding="utf-8") as f:
        for line in f:
            if line.startswith("KAKAO_REST_API_KEY="):
                v = line.split("=", 1)[1].strip()
                # 값을 감싼 따옴표는 벗긴다(backend config·deploy/release.ps1·fetch_kric_timetable.py 와 같은 규칙).
                if len(v) >= 2 and v[0] == v[-1] and v[0] in "'\"":
                    v = v[1:-1]
                return v
    raise SystemExit("KAKAO_REST_API_KEY 가 .env 에 없다")


def search(key: str, query: str) -> list[dict]:
    """3번까지 시도한다. RETRY_STATUS·네트워크 오류·타임아웃은 다시 시도하고, 마지막 시도의 오류는 그대로 낸다."""
    url = KAKAO_URL + "?" + urllib.parse.urlencode({"query": query, "size": 15})
    req = urllib.request.Request(url, headers={"Authorization": "KakaoAK " + key})
    for attempt in range(3):
        try:
            with urllib.request.urlopen(req, timeout=20) as resp:
                return json.load(resp)["documents"]
        except urllib.error.HTTPError as e:  # URLError 의 하위라 먼저 본다
            if e.code not in RETRY_STATUS or attempt == 2:
                raise
        except (urllib.error.URLError, TimeoutError, ConnectionError, http.client.IncompleteRead):
            if attempt == 2:
                raise
        time.sleep(2**attempt)
    raise AssertionError("마지막 시도는 돌려주거나 오류를 낸다")


def kakao_exits(key: str, st: Station) -> dict[str, tuple[float, float]]:
    """1번부터 우리 최대 번호 + EXTRA_NUMBERS 까지와 우리 부번호를 조회해 카카오 출구 좌표를 모은다. 카카오 이름은
    "<역>역 <노선> N번출구" 이고 노선 없이 찾으면 상점 이름에 밀려 빠지기도 해서, 못 찾은 번호는 그 역 결과에서 본 노선
    이름을 붙여 다시 찾는다."""
    pattern = re.compile(r"^" + re.escape(st.base) + r"역\s*(?:(?P<line>\S+)\s+)?(?P<ref>\d+(?:-\d+)?)번\s*출구$")
    top = max(ref_key(r)[0] for r in st.exits)
    refs = sorted(set(st.exits) | {str(n) for n in range(1, top + EXTRA_NUMBERS + 1)}, key=ref_key)
    found: dict[str, tuple[float, float]] = {}
    lines: list[str] = []

    def collect(query: str) -> None:
        for doc in search(key, query):
            m = pattern.match(doc["place_name"])
            lat, lon = float(doc["y"]), float(doc["x"])
            if (
                m
                and "지하철출구" in doc.get("category_name", "")
                and distance_meters(st.lat, st.lon, lat, lon) <= STATION_METERS
            ):
                found.setdefault(m["ref"], (lat, lon))
                if m["line"] and m["line"] not in lines:
                    lines.append(m["line"])
        time.sleep(0.05)

    for ref in refs:
        collect(f"{st.base}역 {ref}번출구")
    for ref in refs:
        for line in lines:
            if ref in found:
                break
            collect(f"{st.base}역 {line} {ref}번출구")
    return found


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True)
    ap.add_argument("--limit", type=int, default=0, help="앞에서 N 개 역만(시험용)")
    args = ap.parse_args()
    key = load_key(ENV)
    stations = sorted(load_stations(GTFS).values(), key=lambda s: s.base)
    if args.limit:
        stations = stations[: args.limit]
    lines, bad, none, checked, stopped = [], 0, 0, 0, ""
    for st in stations:
        try:
            theirs = kakao_exits(key, st)
        except Exception as e:  # noqa: BLE001 항목별 처리(재시도를 다 쓴 네트워크 오류·인증 실패 등. 그때까지의 결과는 남긴다)
            stopped = f"중단: {st.base} 조회 실패 — {type(e).__name__}: {e}"
            break
        checked += 1
        if not theirs:
            none += 1
            continue
        issues = compare(st.exits, theirs)
        if issues:
            bad += 1
            lines.append(f"- {st.base}: " + " / ".join(issues))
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
