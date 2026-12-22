"""Geofabrik south-korea pbf에서 서울 bbox만 잘라 seoul.osm.pbf 를 만든다.

bbox는 서울시 행정경계(126.764~127.184E, 37.428~37.701N)에 약 4km 여유를 둔 값이다.
경계 밖 정류장·대여소가 그래프에 연결되도록 여유를 둔다.

pyosmium 4.x 에는 bbox 필터가 없어 3패스로 직접 자른다(osmium extract 의 complete_ways 전략).
  1) bbox 안 노드 id 수집
  2) 그 노드를 하나라도 쓰는 way 를 통째로 채택하고, way 의 모든 노드를 필요 노드에 추가
  3) 채택된 노드·way 를 멤버로 갖는 relation 채택 (relation 은 재귀하지 않음)
"""

import os
import sys
import time

import osmium

_SOURCE_PATH = os.path.join(os.path.dirname(__file__), "data", "south-korea-latest.osm.pbf")
_OUTPUT_PATH = os.path.join(os.path.dirname(__file__), "data", "seoul.osm.pbf")
_MIN_LONGITUDE, _MIN_LATITUDE, _MAX_LONGITUDE, _MAX_LATITUDE = 126.70, 37.38, 127.25, 37.75


def _log(message: str) -> None:
    print(f"[{time.strftime('%H:%M:%S')}] {message}", flush=True)


def main() -> int:
    if not os.path.exists(_SOURCE_PATH):
        print(f"입력 없음: {_SOURCE_PATH}", file=sys.stderr)
        return 1
    if os.path.exists(_OUTPUT_PATH):
        os.remove(_OUTPUT_PATH)

    keep_nodes: set[int] = set()
    for node in osmium.FileProcessor(_SOURCE_PATH, osmium.osm.NODE):
        location = node.location
        if (
            location.valid()
            and _MIN_LONGITUDE <= location.lon <= _MAX_LONGITUDE
            and _MIN_LATITUDE <= location.lat <= _MAX_LATITUDE
        ):
            keep_nodes.add(node.id)
    _log(f"1/4 bbox 노드 {len(keep_nodes):,}")

    keep_ways: set[int] = set()
    need_nodes: set[int] = set()
    for way in osmium.FileProcessor(_SOURCE_PATH, osmium.osm.WAY):
        node_ids = [node_reference.ref for node_reference in way.nodes]
        if any(node_id in keep_nodes for node_id in node_ids):
            keep_ways.add(way.id)
            need_nodes.update(node_ids)
    keep_nodes |= need_nodes
    _log(f"2/4 way {len(keep_ways):,}, 노드 합계 {len(keep_nodes):,}")

    keep_relations: set[int] = set()
    for relation in osmium.FileProcessor(_SOURCE_PATH, osmium.osm.RELATION):
        for member in relation.members:
            if (member.type == "n" and member.ref in keep_nodes) or (member.type == "w" and member.ref in keep_ways):
                keep_relations.add(relation.id)
                break
    _log(f"3/4 relation {len(keep_relations):,}")
    _log(f"4/4 완료 {_OUTPUT_PATH}: {_write_kept(keep_nodes, keep_ways, keep_relations)}")
    return 0


def _write_kept(keep_nodes: set[int], keep_ways: set[int], keep_relations: set[int]) -> dict[str, int]:
    """채택한 노드·way·relation 만 _OUTPUT_PATH 에 쓰고 종류별로 쓴 개수를 돌려준다."""
    written = {"node": 0, "way": 0, "relation": 0}
    with osmium.SimpleWriter(_OUTPUT_PATH) as writer:
        for osm_object in osmium.FileProcessor(_SOURCE_PATH):
            if osm_object.is_node():
                kind, keep = "node", osm_object.id in keep_nodes
            elif osm_object.is_way():
                kind, keep = "way", osm_object.id in keep_ways
            else:
                kind, keep = "relation", osm_object.id in keep_relations
            if keep:
                writer.add(osm_object)
                written[kind] += 1
    return written


if __name__ == "__main__":
    sys.exit(main())
