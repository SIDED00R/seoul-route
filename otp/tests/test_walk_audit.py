"""walk_audit(도보 OSM 결함 점검 도구) 검증. 실행: cd otp && python -m pytest"""

import os
import tempfile
import unittest

import find_walk_gaps
import foot_graph
import link_barriers
import osmium
import tmap

_ORIGIN_LATITUDE, _ORIGIN_LONGITUDE = 37.5, 126.9
_LATITUDE_DEGREES_PER_METER, _LONGITUDE_DEGREES_PER_METER = 1 / 111_000, 1 / 88_000  # 1m 를 도로 거칠게
_FOOT = {"highway": "footway"}


def _offset_from_origin(x_meters: float, y_meters: float) -> tuple[float, float]:
    """원점에서 동쪽 x_meters, 북쪽 y_meters 인 (lat, lon)."""
    return (
        _ORIGIN_LATITUDE + y_meters * _LATITUDE_DEGREES_PER_METER,
        _ORIGIN_LONGITUDE + x_meters * _LONGITUDE_DEGREES_PER_METER,
    )


def _write_pbf(path: str, nodes: dict[int, tuple[float, float]], ways: list[tuple[int, list[int], dict]]) -> None:
    with osmium.SimpleWriter(path) as writer:
        for node_id, (latitude, longitude) in sorted(nodes.items()):
            writer.add(osmium.osm.mutable.Node(id=node_id, location=(longitude, latitude), tags={}))
        for way_id, node_ids, tags in ways:
            writer.add(osmium.osm.mutable.Way(id=way_id, nodes=node_ids, tags=tags))


class GapTest(unittest.TestCase):
    """원점에서 동쪽으로 수 km 씩 떨어뜨려 서로 영향이 없는 구역마다 상황 하나를 둔다."""

    @classmethod
    def setUpClass(cls):
        pbf = os.path.join(tempfile.mkdtemp(), "gap.osm.pbf")
        nodes = {
            1: _offset_from_origin(0, 0),
            2: _offset_from_origin(500, 0),
            # 출발(50000) ─ 막다른 끝(50001) … 15m 틈 … 이을 노드(50002) ─ 도착(50003)
            50000: _offset_from_origin(5000, 0),
            50001: _offset_from_origin(5200, 0),
            50002: _offset_from_origin(5215, 0),
            50003: _offset_from_origin(5500, 0),
        }
        ways = [
            (10, [1, 2], {"highway": "footway", "foot": "no"}),  # 직선 500m 를 막힌 길이 잇는다
            (50000, [50000, 50001], _FOOT),
            (50003, [50002, 50003], _FOOT),
        ]
        _write_pbf(pbf, nodes, ways)
        cls.ctx = find_walk_gaps.make_ctx(foot_graph.load(pbf), link_barriers.load(pbf))

    def test_measure_point_line_meters_point_beside_segment_measures_to_segment(self):
        line = [_offset_from_origin(0, 0), _offset_from_origin(500, 0)]  # 꼭짓점 2개, 500m
        self.assertAlmostEqual(
            find_walk_gaps.measure_point_line_meters(*_offset_from_origin(250, 10), line), 10, delta=1
        )

    def test_measure_point_line_meters_point_past_end_measures_to_end(self):
        line = [_offset_from_origin(0, 0), _offset_from_origin(500, 0)]
        self.assertAlmostEqual(
            find_walk_gaps.measure_point_line_meters(*_offset_from_origin(600, 0), line), 100, delta=2
        )

    def test_is_on_tmap_blocked_way_touching_line_only_at_end_false(self):
        line = [_offset_from_origin(0, -10), _offset_from_origin(0, 3000)]  # 서쪽 끝(x=0)을 따라 북쪽으로
        # 막힌 way 1→2 는 x 0~500, 선과 겹치는 건 끝 25m 뿐
        self.assertFalse(find_walk_gaps.is_on_tmap(self.ctx, ("R", 10), line))

    def test_is_on_tmap_blocked_way_parallel_to_line_true(self):
        self.assertTrue(
            find_walk_gaps.is_on_tmap(self.ctx, ("R", 10), [_offset_from_origin(-10, 3), _offset_from_origin(510, 3)])
        )  # 나란히 3m 옆

    def test_is_on_tmap_link_with_both_ends_near_true(self):
        self.assertTrue(
            find_walk_gaps.is_on_tmap(
                self.ctx, ("L", 50001, 50002), [_offset_from_origin(5100, 5), _offset_from_origin(5300, 5)]
            )
        )

    def test_is_on_tmap_link_with_one_end_near_false(self):
        # 남북으로 지나는 선이 끝 50001(x 5200)에서 15m, 50002(x 5215)에서 30m — 한쪽 끝만 가깝다
        self.assertFalse(
            find_walk_gaps.is_on_tmap(
                self.ctx, ("L", 50001, 50002), [_offset_from_origin(5185, -100), _offset_from_origin(5185, 100)]
            )
        )


class ParseTmapTest(unittest.TestCase):
    def test_parse_tmap_feature_collection_returns_total_and_line(self):
        body = {
            "type": "FeatureCollection",
            "features": [
                {
                    "type": "Feature",
                    "geometry": {"type": "Point", "coordinates": [126.9, 37.5]},
                    "properties": {"totalDistance": 812, "totalTime": 600},
                },
                {
                    "type": "Feature",
                    "geometry": {"type": "LineString", "coordinates": [[126.9, 37.5], [126.901, 37.5]]},
                    "properties": {"distance": 88},
                },
                {
                    "type": "Feature",
                    "geometry": {"type": "LineString", "coordinates": [[126.901, 37.5], [126.902, 37.501]]},
                    "properties": {"distance": 120},
                },
            ],
        }
        self.assertEqual(
            tmap.parse_tmap(body),
            (812.0, [(37.5, 126.9), (37.5, 126.901), (37.5, 126.901), (37.501, 126.902)]),
        )

    def test_parse_tmap_without_features_raises(self):
        with self.assertRaises(ValueError):
            tmap.parse_tmap({"features": []})


if __name__ == "__main__":
    unittest.main()
