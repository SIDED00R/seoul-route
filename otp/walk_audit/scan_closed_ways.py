"""서울 보행 길 중 보행 금지·공사중 태그나 이름·메모의 공사·폐쇄 같은 말이 있는 way 를 목록으로 만든다.

실행: cd otp && python -m walk_audit.scan_closed_ways
실제로 도보를 막는지는 가리지 않는다. 다음 단계와 전체 절차: docs/walk-audit.md
"""

import argparse
import csv
import datetime
import os
import re
import sys

from walk_audit import foot_graph

_DIRECTORY = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))  # otp/
_PBF = os.path.join(_DIRECTORY, "data", "seoul.osm.pbf")
_TEXT_KEYS = ("name", "name:ko", "note", "description", "fixme")
_KEYWORD = re.compile(r"공사|폐쇄|통제|임시|철거|closed|construction|under construction", re.IGNORECASE)


def _list_closure_reasons(way: foot_graph.Way) -> list[str]:
    reasons = []
    if way.walk_class == foot_graph.BLOCKED:
        highway = way.tags.get("highway")
        if highway == "construction":
            reasons.append("highway=construction")
        elif way.tags.get("foot") == "no":
            reasons.append("foot=no")
        else:
            reasons.append(f"access={way.tags.get('access')}")
    for key in _TEXT_KEYS:
        value = way.tags.get(key, "")
        match = _KEYWORD.search(value) if value else None
        if match:
            reasons.append(f"{key}~{match.group(0)}")
    return reasons


def _scan(graph: foot_graph.FootGraph) -> list[dict]:
    rows = []
    for way in graph.ways.values():
        way_reasons = _list_closure_reasons(way)
        if not way_reasons:
            continue
        midpoint = graph.coordinates[way.nodes[len(way.nodes) // 2]]
        rows.append(
            {
                "way": way.id,
                "class": way.walk_class,
                "highway": way.tags.get("highway", ""),
                "name": way.tags.get("name", ""),
                "reasons": ";".join(way_reasons),
                "edited": way.timestamp,
                "length_m": round(way.length_meters),
                "lat": round(midpoint[0], 6),
                "lon": round(midpoint[1], 6),
            }
        )
    # 이름·메모에 폐쇄 표시가 있는 것 먼저, 그 안에서 편집이 오래된 순. 오래된 표시는 공사가 끝났는데 안 지운 것일 수 있다.
    rows.sort(key=lambda row: ("~" not in row["reasons"], row["edited"] or "9999", -row["length_m"]))
    return rows


def _write_csv(rows: list[dict], path: str) -> None:
    with open(path, "w", encoding="utf-8", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=list(rows[0]) if rows else ["way"])
        writer.writeheader()
        writer.writerows(rows)


def _write_markdown(rows: list[dict], path: str, top: int = 60) -> None:
    by_reason: dict[str, int] = {}
    for row in rows:
        for reason in row["reasons"].split(";"):
            key = reason.split("~")[0] + ("~" if "~" in reason else "")
            by_reason[key] = by_reason.get(key, 0) + 1
    lines = [
        f"# OSM 보행 폐쇄 표시 조사 ({datetime.date.today().isoformat()})",
        "",
        f"`otp/walk_audit/scan_closed_ways.py` 결과. 전체 {len(rows)}건(way 기준, 한 way 가 여러 사유에 걸릴 수 있다).",
        "",
        "| 사유 | 건수 |",
        "|---|---|",
    ]
    lines += [f"| `{reason}` | {count} |" for reason, count in sorted(by_reason.items(), key=lambda item: -item[1])]
    lines += [
        "",
        f"## 이름·메모에 폐쇄 표시가 있는 way (오래된 편집 순, 최대 {top}건)",
        "",
        "| way | 분류 | highway | 이름 | 사유 | 편집일 | 길이(m) | 위치 |",
        "|---|---|---|---|---|---|---|---|",
    ]
    named = [row for row in rows if "~" in row["reasons"]][:top]
    lines += [
        f"| [{row['way']}](https://www.openstreetmap.org/way/{row['way']}) | {row['class']} | {row['highway']} | "
        f"{row['name']} | {row['reasons']} | {row['edited']} | {row['length_m']} | {row['lat']},{row['lon']} |"
        for row in named
    ]
    with open(path, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")


def main() -> int:
    today = datetime.date.today().isoformat()
    parser = argparse.ArgumentParser()
    parser.add_argument("--pbf", default=_PBF)
    parser.add_argument("--out-csv", default=os.path.join(_DIRECTORY, "data", "osm-closed-ways.csv"))
    parser.add_argument(
        "--out-markdown",
        default=os.path.normpath(os.path.join(_DIRECTORY, "..", "docs", "eval", f"osm-closed-ways-{today}.md")),
    )
    arguments = parser.parse_args()
    if not os.path.exists(arguments.pbf):
        print(f"입력 없음: {arguments.pbf}", file=sys.stderr)
        return 1
    rows = _scan(foot_graph.load(arguments.pbf))
    _write_csv(rows, arguments.out_csv)
    _write_markdown(rows, arguments.out_markdown)
    print(f"{len(rows)}건 → {arguments.out_csv}, {arguments.out_markdown}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
