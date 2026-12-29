"""Geofabrik south-korea pbf에서 서울, 경기도, 인천을 담는 bbox만 잘라 seoul.osm.pbf 를 만든다.

pyosmium 4.x 에는 bbox 필터가 없어 직접 자른다. osmium extract 의 complete_ways 처럼 bbox 에 걸친 way 는 밖의 노드까지
통째로 남긴다. relation 은 재귀하지 않는다.
"""

import argparse
import os
import sys
import time

import osmium

_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_SOURCE_PATH = os.path.join(_DATA_DIRECTORY, "south-korea-latest.osm.pbf")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "seoul.osm.pbf")
# osmium 이 확장자로 형식을 정하므로 임시 파일도 .osm.pbf 로 끝난다.
_TEMPORARY_PATH = os.path.join(_DATA_DIRECTORY, "seoul.extracting.osm.pbf")
# 서울, 경기도, 인천(옹진군 먼 섬 제외)을 모두 담는 사각형이다.
_MIN_LONGITUDE, _MIN_LATITUDE, _MAX_LONGITUDE, _MAX_LATITUDE = 126.20, 36.88, 127.86, 38.30


def _log(message: str) -> None:
    print(f"[{time.strftime('%H:%M:%S')}] {message}", flush=True)


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    if not os.path.exists(_SOURCE_PATH):
        print(f"입력 없음: {_SOURCE_PATH}", file=sys.stderr)
        return 1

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
    """채택한 노드·way·relation 만 _OUTPUT_PATH 에 쓰고 종류별로 쓴 개수를 돌려준다.

    임시 파일에 끝까지 쓴 뒤 바꿔 넣으므로 도중에 실패하면 기존 파일은 그대로다.
    """
    if os.path.exists(_TEMPORARY_PATH):
        os.remove(_TEMPORARY_PATH)
    written = {"node": 0, "way": 0, "relation": 0}
    with osmium.SimpleWriter(_TEMPORARY_PATH) as writer:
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
    os.replace(_TEMPORARY_PATH, _OUTPUT_PATH)
    return written


if __name__ == "__main__":
    sys.exit(main())
