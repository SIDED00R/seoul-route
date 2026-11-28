"""서울 OSM에서 도시철도·철도 역 노드를 CSV로 추출한다. GTFS 생성기가 승강장 중심으로 쓴다(이슈 #188)."""

import csv
import os
import sys

import osmium

SRC = os.path.join(os.path.dirname(__file__), "data", "seoul.osm.pbf")
DST = os.path.join(os.path.dirname(__file__), "data", "subway-stations.csv")
KINDS = ("subway", "light_rail", "train")


def is_station(tags) -> bool:
    """railway=station·halt 이면서 도시철도·철도 역인 노드."""
    if tags.get("railway") not in ("station", "halt"):
        return False
    return tags.get("station") in KINDS or any(tags.get(k) == "yes" for k in KINDS)


class Handler(osmium.SimpleHandler):
    def __init__(self):
        super().__init__()
        self.rows = []

    def node(self, n):
        if is_station(n.tags):
            self.rows.append((f"{n.location.lat:.6f}", f"{n.location.lon:.6f}", n.tags.get("name", "")))


def main() -> int:
    if not os.path.exists(SRC):
        print(f"입력 없음: {SRC}", file=sys.stderr)
        return 1
    h = Handler()
    h.apply_file(SRC)
    h.rows.sort()
    with open(DST, "w", newline="", encoding="utf-8") as f:
        w = csv.writer(f)
        w.writerow(["lat", "lon", "name"])
        w.writerows(h.rows)
    print(f"역 {len(h.rows)}개 → {DST}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
