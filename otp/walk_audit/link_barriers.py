"""잇기 후보 선분이 담장·철로·물·고속도로 같은 장벽을 가로지르는지 본다(find_walk_gaps 의 L 후보 거르기, 이슈 #176).

HARD 를 가로지르면 잇지 않는다. ROAD(일반 큰길)를 가로지르면 횡단보도 없이 건너는 연결이라 사람이 확인할 몫으로 남긴다.
다리(bridge)·터널(tunnel) 위·아래의 장벽은 땅 위 연결을 막지 않으므로 뺀다.
"""

import osmium

HARD, ROAD = "hard", "road"
_BARRIER = {"fence", "wall", "retaining_wall", "hedge", "guard_rail", "city_wall", "jersey_barrier", "handrail"}
_RAILWAY = {"rail", "subway", "light_rail", "narrow_gauge", "monorail", "tram", "preserved", "funicular"}
_WATERWAY = {"river", "stream", "canal", "ditch", "drain", "riverbank"}
_HARD_HIGHWAY = {"motorway", "motorway_link", "trunk", "trunk_link"}
_ROAD_HIGHWAY = {"primary", "primary_link", "secondary", "secondary_link", "tertiary", "tertiary_link"}
_CELL_DEGREES = 0.002
_Segment = tuple[float, float, float, float, str, int]  # lat1, lon1, lat2, lon2, 종류, way id


def classify_barrier(tags: osmium.osm.TagList | dict[str, str]) -> str:
    if tags.get("bridge", "no") != "no" or tags.get("tunnel", "no") != "no" or tags.get("covered") == "yes":
        return ""
    if tags.get("barrier") in _BARRIER or tags.get("railway") in _RAILWAY or tags.get("waterway") in _WATERWAY:
        return HARD
    if tags.get("natural") == "water":
        return HARD
    highway = tags.get("highway")
    if highway in _HARD_HIGHWAY:
        return HARD
    if highway in _ROAD_HIGHWAY:
        return ROAD
    return ""


class BarrierIndex:
    def __init__(self) -> None:
        self.grid: dict[tuple[int, int], list[_Segment]] = {}

    def add(self, way_id: int, barrier_kind: str, locations: list[tuple[float, float]]) -> None:
        for (start_latitude, start_longitude), (end_latitude, end_longitude) in zip(
            locations, locations[1:], strict=False
        ):
            segment = (start_latitude, start_longitude, end_latitude, end_longitude, barrier_kind, way_id)
            for i in range(
                int(min(start_latitude, end_latitude) / _CELL_DEGREES),
                int(max(start_latitude, end_latitude) / _CELL_DEGREES) + 1,
            ):
                for j in range(
                    int(min(start_longitude, end_longitude) / _CELL_DEGREES),
                    int(max(start_longitude, end_longitude) / _CELL_DEGREES) + 1,
                ):
                    self.grid.setdefault((i, j), []).append(segment)

    def find_crossings(
        self, link_start: tuple[float, float], link_end: tuple[float, float], skip_ways: set[int] = frozenset()
    ) -> set[str]:
        """선분 link_start→link_end 가 가로지르는 장벽 종류. skip_ways(이을 양끝의 way)는 보지 않는다."""
        out: set[str] = set()
        seen: set[int] = set()
        for i in range(
            int(min(link_start[0], link_end[0]) / _CELL_DEGREES),
            int(max(link_start[0], link_end[0]) / _CELL_DEGREES) + 1,
        ):
            for j in range(
                int(min(link_start[1], link_end[1]) / _CELL_DEGREES),
                int(max(link_start[1], link_end[1]) / _CELL_DEGREES) + 1,
            ):
                for segment in self.grid.get((i, j), ()):
                    if segment[5] in skip_ways or id(segment) in seen:
                        continue
                    seen.add(id(segment))
                    if intersects(link_start, link_end, (segment[0], segment[1]), (segment[2], segment[3])):
                        out.add(segment[4])
        return out


def _orient(first, second, third) -> float:
    return (second[0] - first[0]) * (third[1] - first[1]) - (second[1] - first[1]) * (third[0] - first[0])


def intersects(
    link_start: tuple[float, float],
    link_end: tuple[float, float],
    barrier_start: tuple[float, float],
    barrier_end: tuple[float, float],
) -> bool:
    """연결(link_start→link_end)이 장벽 선분(barrier_start→barrier_end)을 가로지르는지. 연결 끝점이 장벽 선분에 닿기만
    하는 것은 교차가 아니고, 장벽 끝점 하나만(장벽 way 의 중간 꼭짓점일 수 있다) 연결 안쪽에 놓이면 교차다. 장벽 선분이
    연결과 한 직선 위에 겹치면 교차가 아니다."""
    link_start_side, link_end_side = (
        _orient(barrier_start, barrier_end, link_start),
        _orient(barrier_start, barrier_end, link_end),
    )
    barrier_start_side, barrier_end_side = (
        _orient(link_start, link_end, barrier_start),
        _orient(link_start, link_end, barrier_end),
    )
    epsilon = 1e-14
    barrier_start_on_link, barrier_end_on_link = abs(barrier_start_side) <= epsilon, abs(barrier_end_side) <= epsilon
    return (
        link_start_side > epsilon and link_end_side < -epsilon or link_start_side < -epsilon and link_end_side > epsilon
    ) and (
        barrier_start_side > epsilon
        and barrier_end_side < -epsilon
        or barrier_start_side < -epsilon
        and barrier_end_side > epsilon
        or barrier_start_on_link != barrier_end_on_link
    )


def load(pbf: str) -> BarrierIndex:
    index = BarrierIndex()
    for osm_object in osmium.FileProcessor(pbf).with_locations():
        if not osm_object.is_way():
            continue
        barrier_kind = classify_barrier(osm_object.tags)
        if not barrier_kind:
            continue
        locations = [
            (node_reference.location.lat, node_reference.location.lon)
            for node_reference in osm_object.nodes
            if node_reference.location.valid()
        ]
        if len(locations) >= 2:
            index.add(osm_object.id, barrier_kind, locations)
    return index
