"""walk_audit(도보 OSM 결함 점검 도구) 검증. 실행: cd otp && python -m pytest"""

import math
import os
import tempfile
import unittest

import find_walk_gaps
import foot_graph
import link_barriers
import osmium
import scan_closed_ways
import tmap
import walk_detour_scan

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


def _make_pair(origin: tuple[float, float], destination: tuple[float, float], otp_m: float) -> dict:
    return {
        "o_lat": origin[0],
        "o_lon": origin[1],
        "d_lat": destination[0],
        "d_lon": destination[1],
        "o_name": "o",
        "d_name": "d",
        "straight_m": foot_graph.measure_haversine_meters(*origin, *destination),
        "otp_m": otp_m,
    }


class ClassifyTest(unittest.TestCase):
    def test_classify_footway_is_walk(self):
        self.assertEqual(foot_graph.classify({"highway": "footway"}), foot_graph.WALK)

    def test_classify_pathlike_with_foot_no_is_blocked(self):
        self.assertEqual(foot_graph.classify({"highway": "footway", "foot": "no"}), foot_graph.BLOCKED)

    def test_classify_pathlike_with_access_no_is_blocked(self):
        self.assertEqual(foot_graph.classify({"highway": "service", "access": "no"}), foot_graph.BLOCKED)

    def test_classify_access_no_with_foot_yes_is_walk(self):
        self.assertEqual(foot_graph.classify({"highway": "service", "access": "no", "foot": "yes"}), foot_graph.WALK)

    def test_classify_construction_is_blocked(self):
        self.assertEqual(foot_graph.classify({"highway": "construction"}), foot_graph.BLOCKED)

    def test_classify_main_road_with_foot_no_is_none(self):
        # 큰길의 보행 금지는 다시 열 후보가 아니다
        self.assertEqual(foot_graph.classify({"highway": "primary", "foot": "no"}), foot_graph.NONE)

    def test_classify_foot_use_sidepath_is_none(self):
        self.assertEqual(foot_graph.classify({"highway": "primary", "foot": "use_sidepath"}), foot_graph.NONE)

    def test_classify_motorway_is_none(self):
        self.assertEqual(foot_graph.classify({"highway": "motorway"}), foot_graph.NONE)

    def test_classify_without_highway_is_none(self):
        self.assertEqual(foot_graph.classify({"building": "yes"}), foot_graph.NONE)

    def test_classify_private_access_is_private_walk(self):
        self.assertEqual(foot_graph.classify({"highway": "service", "access": "private"}), foot_graph.PRIVATE_WALK)

    def test_classify_private_access_with_foot_yes_is_walk(self):
        self.assertEqual(
            foot_graph.classify({"highway": "service", "access": "private", "foot": "yes"}), foot_graph.WALK
        )

    def test_classify_cycleway_without_foot_is_cycle_only(self):
        self.assertEqual(foot_graph.classify({"highway": "cycleway"}), foot_graph.CYCLE_ONLY)

    def test_classify_cycleway_with_foot_designated_is_walk(self):
        self.assertEqual(foot_graph.classify({"highway": "cycleway", "foot": "designated"}), foot_graph.WALK)


class GraphTest(unittest.TestCase):
    """o(1) ─ 막힌 footway ─ d(2) 직선 500m, 걷는 우회 1─3─4─2 는 북쪽 1km 로 돈다. 5─1 은 5 에서 끝나는 막다른 길."""

    BOUNDING_BOX = (_ORIGIN_LONGITUDE - 0.1, _ORIGIN_LATITUDE - 0.1, _ORIGIN_LONGITUDE + 0.1, _ORIGIN_LATITUDE + 0.1)

    @classmethod
    def setUpClass(cls):
        cls.pbf = os.path.join(tempfile.mkdtemp(), "g.osm.pbf")
        _write_pbf(
            cls.pbf,
            {
                1: _offset_from_origin(0, 0),
                2: _offset_from_origin(500, 0),
                3: _offset_from_origin(0, 1000),
                4: _offset_from_origin(500, 1000),
                5: _offset_from_origin(-200, 0),
            },
            [
                (10, [1, 2], {"highway": "footway", "foot": "no", "name": "산책로 [공사중 폐쇄]"}),
                (11, [1, 3, 4, 2], _FOOT),
                (12, [5, 1], _FOOT),
            ],
        )
        cls.graph = foot_graph.load(cls.pbf)

    def test_load_way_length_meters_sums_segments(self):
        self.assertAlmostEqual(self.graph.ways[11].length_meters, 2500, delta=30)

    def test_find_shortest_path_blocked_way_takes_walkable_detour(self):
        distance_meters, used = foot_graph.find_shortest_path(self.graph, 1, 2, self.BOUNDING_BOX)
        self.assertAlmostEqual(distance_meters, 2500, delta=30)
        self.assertEqual(used, [])

    def test_find_shortest_path_extra_edge_used_and_reported(self):
        extra = {1: [(2, 500.0, "X")], 2: [(1, 500.0, "X")]}
        self.assertEqual(foot_graph.find_shortest_path(self.graph, 1, 2, self.BOUNDING_BOX, extra), (500.0, ["X"]))

    def test_find_shortest_path_detour_outside_bounding_box_unreachable(self):
        tight = (
            _ORIGIN_LONGITUDE - 0.001,
            _ORIGIN_LATITUDE - 0.001,
            _ORIGIN_LONGITUDE + 0.01,
            _ORIGIN_LATITUDE + 0.002,
        )  # 북쪽 우회가 밖이다
        self.assertEqual(foot_graph.find_shortest_path(self.graph, 1, 2, tight), (math.inf, []))

    def test_is_dead_end_single_way_endpoint_true(self):
        self.assertTrue(self.graph.is_dead_end(5))

    def test_is_dead_end_node_on_several_ways_false(self):
        self.assertFalse(self.graph.is_dead_end(1))

    def test_is_dead_end_middle_node_false(self):
        self.assertFalse(self.graph.is_dead_end(3))

    def test_scan_blocked_way_with_closure_name_listed_with_reasons(self):
        rows = scan_closed_ways.scan(self.graph)
        self.assertEqual(len(rows), 1)
        self.assertEqual((rows[0]["way"], rows[0]["reasons"]), (10, "foot=no;name~공사"))


class BarrierTest(unittest.TestCase):
    def test_intersects_crossing_segments_true(self):
        self.assertTrue(link_barriers.intersects((0, 0), (1, 1), (0, 1), (1, 0)))

    def test_intersects_disjoint_segments_false(self):
        self.assertFalse(link_barriers.intersects((0, 0), (1, 1), (2, 0), (2, 1)))

    def test_find_crossings_link_through_barrier_middle_vertex_is_hard(self):
        index = link_barriers.BarrierIndex()
        index.add(
            1,
            link_barriers.HARD,
            [_offset_from_origin(10, -10), _offset_from_origin(10, 0), _offset_from_origin(10, 10)],
        )  # 꼭짓점 3개 직선 담장
        self.assertEqual(
            index.find_crossings(_offset_from_origin(0, 0), _offset_from_origin(20, 0)), {link_barriers.HARD}
        )

    def test_find_crossings_link_ending_on_barrier_middle_vertex_is_empty(self):
        index = link_barriers.BarrierIndex()
        index.add(
            1,
            link_barriers.HARD,
            [_offset_from_origin(10, -10), _offset_from_origin(10, 0), _offset_from_origin(10, 10)],
        )
        self.assertEqual(index.find_crossings(_offset_from_origin(0, 0), _offset_from_origin(10, 0)), set())

    def test_classify_barrier_fence_is_hard(self):
        self.assertEqual(link_barriers.classify_barrier({"barrier": "fence"}), link_barriers.HARD)

    def test_classify_barrier_railway_is_hard(self):
        self.assertEqual(link_barriers.classify_barrier({"railway": "rail"}), link_barriers.HARD)

    def test_classify_barrier_railway_bridge_is_empty(self):
        # 고가 밑은 지나간다
        self.assertEqual(link_barriers.classify_barrier({"railway": "rail", "bridge": "yes"}), "")

    def test_classify_barrier_secondary_road_is_road(self):
        self.assertEqual(link_barriers.classify_barrier({"highway": "secondary"}), link_barriers.ROAD)

    def test_classify_barrier_footway_is_empty(self):
        self.assertEqual(link_barriers.classify_barrier({"highway": "footway"}), "")


def _add_dead_end_gap_areas(nodes: dict[int, tuple[float, float]], ways: list[tuple[int, list[int], dict]]) -> None:
    # B·C·E·G·H: o(x) ─ 끝(x+200) … 틈 … (x+200+gap) ─ d(x+500)
    for base, gap, destination_tags in [
        (5000, 15, _FOOT),
        (10000, 15, {"highway": "primary_link"}),
        (20000, 15, _FOOT),
        (30000, 45, _FOOT),
        (35000, 15, None),
    ]:
        origin, dead_end, link_target, destination = base * 10, base * 10 + 1, base * 10 + 2, base * 10 + 3
        nodes |= {
            origin: _offset_from_origin(base, 0),
            dead_end: _offset_from_origin(base + 200, 0),
            link_target: _offset_from_origin(base + 200 + gap, 0),
            destination: _offset_from_origin(base + 500, 0),
        }
        ways.append((origin, [origin, dead_end], _FOOT))
        if destination_tags is None:  # H: link_target 이 다리 way 의 중간 노드
            nodes[destination + 1] = _offset_from_origin(base + 200 + gap, -100)
            ways.append(
                (
                    destination,
                    [destination + 1, link_target, destination],
                    {"highway": "footway", "bridge": "yes", "layer": "1"},
                )
            )
        else:
            ways.append((destination, [link_target, destination], destination_tags))


def _add_fixed_shape_areas(nodes: dict[int, tuple[float, float]], ways: list[tuple[int, list[int], dict]]) -> None:
    nodes |= {290001: _offset_from_origin(20207, -50), 290002: _offset_from_origin(20207, 50)}  # E 의 담장
    ways.append((290001, [290001, 290002], {"barrier": "fence"}))
    nodes |= {390001: _offset_from_origin(30220, -200), 390002: _offset_from_origin(30220, 200)}  # G 의 도로
    ways.append((390001, [390001, 390002], {"highway": "secondary"}))
    nodes |= {
        250000: _offset_from_origin(25000, 0),
        250001: _offset_from_origin(25500, 0),
        250002: _offset_from_origin(25000, 3000),
        250003: _offset_from_origin(25500, 3000),
    }
    ways += [(250000, [250000, 250001], {"highway": "cycleway"}), (250001, [250000, 250002, 250003, 250001], _FOOT)]
    nodes |= {
        400000: _offset_from_origin(40000, 0),
        400001: _offset_from_origin(40250, 0),
        400002: _offset_from_origin(40500, 0),
        400003: _offset_from_origin(40125, 80),
        400004: _offset_from_origin(40250, 3000),
        400005: _offset_from_origin(40500, 3000),
    }
    ways += [
        (400000, [400000, 400001], {"highway": "footway", "foot": "no"}),
        (400001, [400000, 400003, 400001], _FOOT),
        (400002, [400001, 400002], {"highway": "footway", "foot": "no"}),
        (400003, [400001, 400004, 400005, 400002], _FOOT),
    ]


class GapTest(unittest.TestCase):
    """구역마다 원점에서 동쪽으로 수 km 떨어져 서로 영향이 없다.

    A(x 0)    : 직선 500m 를 막힌 footway 가 잇고, 걷는 길은 북쪽 3km 우회 → R
    B(x 5000) : 출발 footway 가 남쪽 끝(101)에서 15m 모자라 도착 footway(102)에 못 닿는다 → L, 등급 A
    C(x 10000): B 와 같은데 도착 쪽 길이 진출입 램프 → 잇지 않는다
    D(x 15000): private 도로로 바로 가는데 OTP 는 3km 를 돌았다고 한다 → model
    E(x 20000): B 와 같은데 틈 사이를 담장이 막는다 → 잇지 않는다
    F(x 25000): 직선을 보행 표시 없는 자전거길이 잇는다 → R(자전거길)
    G(x 30000): B 와 같은데 틈 45m 사이를 2차로 도로가 지난다 → L, 등급 B·큰길 가로지름
    H(x 35000): B 와 같은데 이을 노드가 다리 중간이다 → 잇지 않는다
    I(x 40000): o─m 은 막힌 길(250m)과 걷는 곁길(약 297m), m─d 는 막힌 길(250m)뿐이고 걷는 길은 3km 우회
                → 둘 다 열면 500m 지만 o─m 을 열어도 47m 밖에 안 줄어 최소 묶음은 m─d 하나
    """

    @classmethod
    def setUpClass(cls):
        pbf = os.path.join(tempfile.mkdtemp(), "gap.osm.pbf")
        nodes = {
            1: _offset_from_origin(0, 0),
            2: _offset_from_origin(500, 0),
            3: _offset_from_origin(0, 3000),
            4: _offset_from_origin(500, 3000),
            300: _offset_from_origin(15000, 0),
            301: _offset_from_origin(15500, 0),
        }
        ways = [
            (10, [1, 2], {"highway": "footway", "foot": "no"}),
            (11, [1, 3, 4, 2], _FOOT),
            (40, [300, 301], {"highway": "service", "access": "private"}),
        ]
        _add_dead_end_gap_areas(nodes, ways)
        _add_fixed_shape_areas(nodes, ways)
        _write_pbf(pbf, nodes, ways)
        cls.nodes = nodes
        cls.ctx = find_walk_gaps.make_ctx(foot_graph.load(pbf), link_barriers.load(pbf))

    def explain(self, origin, destination, otp_m):
        return find_walk_gaps.explain(self.ctx, _make_pair(self.nodes[origin], self.nodes[destination], otp_m))

    def test_explain_blocked_way_on_straight_line_fixable_by_reopening(self):
        result = self.explain(1, 2, 7000)
        self.assertEqual((result["category"], result["set"]), ("fixable", [("R", 10)]))
        self.assertAlmostEqual(result["fixed_m"], 500, delta=10)

    def test_explain_cycleway_without_foot_fixable_by_reopening(self):
        result = self.explain(250000, 250001, 7000)
        self.assertEqual((result["category"], result["set"]), ("fixable", [("R", 250000)]))

    def test_explain_dead_end_gap_fixable_by_link(self):
        result = self.explain(50000, 50003, 4000)
        self.assertEqual((result["category"], result["set"]), ("fixable", [("L", 50001, 50002)]))
        self.assertAlmostEqual(result["fixed_m"], 500, delta=10)

    def test_explain_gap_across_road_still_linked(self):
        result = self.explain(300000, 300003, 4000)
        self.assertEqual((result["category"], result["set"]), ("fixable", [("L", 300001, 300002)]))

    def test_explain_gap_next_to_ramp_unexplained(self):
        self.assertEqual(self.explain(100000, 100003, 4000)["category"], "unexplained")

    def test_explain_gap_behind_fence_unexplained(self):
        self.assertEqual(self.explain(200000, 200003, 4000)["category"], "unexplained")

    def test_explain_gap_into_bridge_middle_unexplained(self):
        self.assertEqual(self.explain(350000, 350003, 4000)["category"], "unexplained")

    def test_explain_private_shortcut_is_model(self):
        result = self.explain(300, 301, 3000)
        self.assertEqual((result["category"], result["private"]), ("model", [40]))

    def test_explain_minimal_set_drops_candidate_with_small_gain(self):
        result = self.explain(400000, 400002, 6000)
        self.assertEqual(result["set"], [("R", 400002)])
        self.assertAlmostEqual(result["fixed_m"], 547, delta=10)

    def test_explain_saving_below_minimum_unexplained(self):
        # 후보로 501m 가 되어 비율 기준은 넘지만 줄어든 양이 289m 다
        self.assertEqual(self.explain(1, 2, 790)["category"], "unexplained")

    def test_describe_blocked_footway_not_cycle_only(self):
        self.assertFalse(find_walk_gaps.describe(self.ctx, ("R", 10))["cycle_only"])

    def test_describe_cycleway_without_foot_cycle_only(self):
        self.assertTrue(find_walk_gaps.describe(self.ctx, ("R", 250000))["cycle_only"])

    def test_describe_short_link_not_crossing_road_grade_a(self):
        candidate = find_walk_gaps.describe(self.ctx, ("L", 50001, 50002))
        self.assertEqual(
            (candidate["length_m"], candidate["grade"], candidate["crosses_road"], candidate["override"]["nodes"]),
            (15, "A", False, [50001, 50002]),
        )

    def test_describe_link_across_road_grade_b(self):
        candidate = find_walk_gaps.describe(self.ctx, ("L", 300001, 300002))
        self.assertEqual((candidate["grade"], candidate["crosses_road"]), ("B", True))

    def test_aggregate_pairs_sharing_candidate_counted_with_tmap_overlap(self):
        flagged = [
            _make_pair(self.nodes[1], self.nodes[2], 7000),
            _make_pair(self.nodes[1], self.nodes[2], 6000) | {"tmap_line": [self.nodes[1], self.nodes[2]]},
            _make_pair(self.nodes[1], self.nodes[2], 6500) | {"tmap_line": [self.nodes[3], self.nodes[4]]},
        ]
        results = [
            find_walk_gaps.explain(self.ctx, flagged[0]),
            find_walk_gaps.explain(self.ctx, flagged[1]),
            find_walk_gaps.explain(self.ctx, flagged[2]),
        ]
        candidates = find_walk_gaps.aggregate(self.ctx, flagged, results)
        self.assertEqual(len(candidates), 1)
        candidate = candidates[0]
        # 막힌 way(노드 1→2)는 둘째 쌍의 TMap 선과 겹치고, 셋째 쌍의 선(북쪽 3km)에서는 멀다
        self.assertEqual(
            (
                candidate["type"],
                candidate["way"],
                candidate["pairs"],
                candidate["solo"],
                candidate["best_saving_m"],
                candidate["tmap_on"],
                candidate["tmap_off"],
            ),
            ("R", 10, 3, 3, 6499, 1, 1),
        )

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

    def test_measure_point_line_meters_empty_line_is_infinite(self):
        self.assertEqual(find_walk_gaps.measure_point_line_meters(*_offset_from_origin(0, 0), []), math.inf)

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


class DetourScanTest(unittest.TestCase):
    def test_is_detour_long_walk_true(self):
        self.assertTrue(walk_detour_scan.is_detour(500, 1500, 2.0, 400))

    def test_is_detour_ratio_below_threshold_false(self):
        self.assertFalse(walk_detour_scan.is_detour(500, 900, 2.0, 400))

    def test_is_detour_excess_below_threshold_false(self):
        self.assertFalse(walk_detour_scan.is_detour(250, 600, 2.0, 400))

    def test_is_detour_no_walk_result_false(self):
        self.assertFalse(walk_detour_scan.is_detour(500, None, 2.0, 400))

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

    def test_classify_poi_listed_tag_returns_key_and_value(self):
        self.assertEqual(walk_detour_scan.classify_poi({"leisure": "pitch"}), "leisure=pitch")

    def test_classify_poi_unlisted_tag_returns_empty(self):
        self.assertEqual(walk_detour_scan.classify_poi({"amenity": "bench"}), "")


if __name__ == "__main__":
    unittest.main()
