"""GTFS zip 안의 표를 읽는다."""

import csv
import io
import zipfile
from collections.abc import Iterator

_BUS_ROUTE_TYPE = "3"


def read_rows(archive: zipfile.ZipFile, name: str) -> Iterator[dict[str, str]]:
    """GTFS 의 name 파일을 한 행씩 읽는다."""
    with archive.open(name) as f:
        yield from csv.DictReader(io.TextIOWrapper(f, encoding="utf-8-sig"))


def read_rail_trips(archive: zipfile.ZipFile) -> dict[str, str]:
    """GTFS 의 지하철·철도 trip_id → 노선 이름."""
    line_by_route = {
        row["route_id"]: row["route_short_name"]
        for row in read_rows(archive, "routes.txt")
        if row["route_type"] != _BUS_ROUTE_TYPE
    }
    return {
        row["trip_id"]: line_by_route[row["route_id"]]
        for row in read_rows(archive, "trips.txt")
        if row["route_id"] in line_by_route
    }
