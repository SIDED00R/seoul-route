"""patch_osm 검증. 실행: cd otp && python -m pytest"""

import contextlib
import io
import json
import os
import re
import sys
import tempfile
import unittest
from unittest import mock

import osmium
import patch_osm
from patch_osm import Overrides


def _write_pbf(path: str, node4_tags: dict[str, str] | None = None) -> None:
    """way 10(foot=no 산책로)·way 20(도로)과 노드 1~4. 노드 4 는 어느 way 에도 안 붙은 고립 노드(태그 node4_tags)."""
    with osmium.SimpleWriter(path) as writer:
        for node_id, (latitude, longitude) in {1: (37.5, 126.9), 2: (37.5, 126.901), 3: (37.501, 126.9)}.items():
            writer.add(osmium.osm.mutable.Node(id=node_id, location=(longitude, latitude), tags={}))
        writer.add(osmium.osm.mutable.Node(id=4, location=(126.8998, 37.5), tags=node4_tags or {}))
        writer.add(
            osmium.osm.mutable.Way(
                id=10, nodes=[1, 2], tags={"highway": "service", "foot": "no", "name": "산책로 [공사중 폐쇄]"}
            )
        )
        writer.add(osmium.osm.mutable.Way(id=20, nodes=[2, 3], tags={"highway": "residential", "name": "길"}))
        writer.add(osmium.osm.mutable.Relation(id=30, members=[("w", 10, ""), ("w", 20, "")], tags={"type": "route"}))


def _read_ways(path: str) -> dict[int, tuple[list[int], dict[str, str]]]:
    return {
        way.id: ([node_reference.ref for node_reference in way.nodes], dict(way.tags))
        for way in osmium.FileProcessor(path, osmium.osm.WAY)
    }


def _read_nodes(path: str) -> dict[int, tuple[float, float, dict[str, str]]]:
    return {
        node.id: (round(node.location.lat, 7), round(node.location.lon, 7), dict(node.tags))
        for node in osmium.FileProcessor(path, osmium.osm.NODE)
    }


def _read_order(path: str) -> list[tuple[str, int]]:
    """파일에 쓰인 객체 순서: ("n"|"w"|"r", id)."""
    return [(osm_object.type_str(), osm_object.id) for osm_object in osmium.FileProcessor(path)]


class ApplyTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.mkdtemp()
        self.source_path = os.path.join(self.directory, "src.osm.pbf")
        self.output_path = os.path.join(self.directory, "dst.osm.pbf")
        _write_pbf(self.source_path)

    def test_apply_way_tag_override_changes_only_listed_way(self):
        applied, missing, _, _ = patch_osm.apply(
            self.source_path, self.output_path, Overrides(tags={10: {"foot": "yes", "name": "산책로"}})
        )
        self.assertEqual((applied, missing), ({10}, set()))
        self.assertEqual(
            _read_ways(self.output_path),
            {
                10: ([1, 2], {"highway": "service", "foot": "yes", "name": "산책로"}),
                20: ([2, 3], {"highway": "residential", "name": "길"}),
            },
        )
        self.assertEqual(
            _read_order(self.output_path), [("n", 1), ("n", 2), ("n", 3), ("n", 4), ("w", 10), ("w", 20), ("r", 30)]
        )

    def test_apply_way_missing_from_file_left_out_of_applied(self):
        applied, _, _, _ = patch_osm.apply(self.source_path, self.output_path, Overrides(tags={99: {"foot": "yes"}}))
        self.assertEqual(applied, set())
        self.assertEqual(_read_ways(self.output_path)[10][1]["foot"], "no")

    def test_apply_add_way_written_after_ways_before_relations(self):
        overrides = Overrides(add={900000000001: ([4, 1], {"highway": "footway"})})
        applied, missing, _, _ = patch_osm.apply(self.source_path, self.output_path, overrides)
        self.assertEqual((applied, missing), (set(), set()))
        self.assertEqual(_read_ways(self.output_path)[900000000001], ([4, 1], {"highway": "footway"}))
        # 정렬된 pbf 를 유지해야 한다
        self.assertEqual(
            _read_order(self.output_path),
            [("n", 1), ("n", 2), ("n", 3), ("n", 4), ("w", 10), ("w", 20), ("w", 900000000001), ("r", 30)],
        )

    def test_apply_add_way_without_relations_written_at_end(self):
        source_path = os.path.join(self.directory, "norel.osm.pbf")
        with osmium.SimpleWriter(source_path) as writer:
            writer.add(osmium.osm.mutable.Node(id=1, location=(126.9, 37.5), tags={}))
            writer.add(osmium.osm.mutable.Node(id=2, location=(126.901, 37.5), tags={}))
        patch_osm.apply(source_path, self.output_path, Overrides(add={900000000001: ([1, 2], {"highway": "footway"})}))
        self.assertEqual(list(_read_ways(self.output_path)), [900000000001])

    def test_apply_add_way_with_unknown_node_reports_missing_node(self):
        overrides = Overrides(add={900000000001: ([1, 77], {"highway": "footway"})})
        _, missing, _, _ = patch_osm.apply(self.source_path, self.output_path, overrides)
        self.assertEqual(missing, {77})

    def test_apply_add_way_on_patched_file_replaces_previous_way(self):
        patch_osm.apply(
            self.source_path, self.output_path, Overrides(add={900000000001: ([4, 1], {"highway": "footway"})})
        )
        again = os.path.join(self.directory, "again.osm.pbf")
        patch_osm.apply(self.output_path, again, Overrides(add={900000000001: ([4, 2], {"highway": "path"})}))
        self.assertEqual(
            _read_ways(again),
            {
                10: ([1, 2], {"highway": "service", "foot": "no", "name": "산책로 [공사중 폐쇄]"}),
                20: ([2, 3], {"highway": "residential", "name": "길"}),
                900000000001: ([4, 2], {"highway": "path"}),
            },
        )
        self.assertEqual(
            _read_order(again),
            [("n", 1), ("n", 2), ("n", 3), ("n", 4), ("w", 10), ("w", 20), ("w", 900000000001), ("r", 30)],
        )


class RuleTest(unittest.TestCase):
    """way 40 출입로 자전거길(foot 없음)·41 본선 자전거길·42 foot=no 나들목·43 출입로 footway."""

    RULE = patch_osm.Rule({"highway": "cycleway"}, re.compile("출입로|나들목"), ["foot"], {"foot": "yes"})

    def setUp(self):
        self.directory = tempfile.mkdtemp()
        self.source_path = os.path.join(self.directory, "src.osm.pbf")
        self.output_path = os.path.join(self.directory, "dst.osm.pbf")
        with osmium.SimpleWriter(self.source_path) as writer:
            for node_id in range(1, 6):
                writer.add(osmium.osm.mutable.Node(id=node_id, location=(126.9 + node_id / 1000, 37.5), tags={}))
            writer.add(
                osmium.osm.mutable.Way(
                    id=40, nodes=[1, 2], tags={"highway": "cycleway", "name": "중랑천 자전거길 출입로"}
                )
            )
            writer.add(
                osmium.osm.mutable.Way(id=41, nodes=[2, 3], tags={"highway": "cycleway", "name": "한강남자전거길"})
            )
            writer.add(
                osmium.osm.mutable.Way(
                    id=42, nodes=[3, 4], tags={"highway": "cycleway", "name": "잠원나들목", "foot": "no"}
                )
            )
            writer.add(osmium.osm.mutable.Way(id=43, nodes=[4, 5], tags={"highway": "footway", "name": "출입로"}))

    def test_apply_rule_overwrites_only_matching_ways(self):
        _, _, hits, _ = patch_osm.apply(self.source_path, self.output_path, Overrides(rules=[self.RULE]))
        self.assertEqual(hits, [1])
        self.assertEqual(
            _read_ways(self.output_path),
            {
                40: ([1, 2], {"highway": "cycleway", "name": "중랑천 자전거길 출입로", "foot": "yes"}),
                41: ([2, 3], {"highway": "cycleway", "name": "한강남자전거길"}),  # 이름이 안 맞는다
                42: ([3, 4], {"highway": "cycleway", "name": "잠원나들목", "foot": "no"}),  # 명시된 보행 금지는 둔다
                43: ([4, 5], {"highway": "footway", "name": "출입로"}),  # highway 가 안 맞는다
            },
        )

    def test_apply_rule_on_patched_file_counts_already_applied_way(self):
        patch_osm.apply(self.source_path, self.output_path, Overrides(rules=[self.RULE]))
        again = os.path.join(self.directory, "again.osm.pbf")
        _, _, hits, _ = patch_osm.apply(self.output_path, again, Overrides(rules=[self.RULE]))
        self.assertEqual(hits, [1])

    def test_apply_way_override_and_rule_way_override_wins(self):
        patch_osm.apply(
            self.source_path, self.output_path, Overrides(tags={40: {"foot": "designated"}}, rules=[self.RULE])
        )
        self.assertEqual(_read_ways(self.output_path)[40][1]["foot"], "designated")


class NodeTest(unittest.TestCase):
    """_write_pbf 의 노드 4 를 출입구(railway·ref·description 태그)로 쓴다."""

    ENTRANCE = {"railway": "subway_entrance", "ref": "10", "description": "x"}

    def setUp(self):
        self.directory = tempfile.mkdtemp()
        self.source_path = os.path.join(self.directory, "src.osm.pbf")
        self.output_path = os.path.join(self.directory, "dst.osm.pbf")
        _write_pbf(self.source_path, node4_tags=self.ENTRANCE)

    def test_apply_node_tag_override_changes_listed_keys_only(self):
        _, _, _, applied_nodes = patch_osm.apply(
            self.source_path, self.output_path, Overrides(node_tags={4: {"ref": "11"}})
        )
        self.assertEqual(applied_nodes, {4})
        self.assertEqual(
            _read_nodes(self.output_path),
            {
                1: (37.5, 126.9, {}),
                2: (37.5, 126.901, {}),
                3: (37.501, 126.9, {}),
                4: (37.5, 126.8998, {"railway": "subway_entrance", "ref": "11", "description": "x"}),
            },
        )
        self.assertEqual(_read_ways(self.output_path)[10][0], [1, 2])

    def test_apply_node_missing_from_file_left_out_of_applied_nodes(self):
        _, _, _, applied_nodes = patch_osm.apply(
            self.source_path, self.output_path, Overrides(node_tags={99: {"ref": "1"}})
        )
        self.assertEqual(applied_nodes, set())

    def test_apply_add_node_written_after_last_node(self):
        overrides = Overrides(add_nodes={900000000001: (37.6, 127.0, {"railway": "subway_entrance", "ref": "7"})})
        patch_osm.apply(self.source_path, self.output_path, overrides)
        self.assertEqual(
            _read_nodes(self.output_path)[900000000001], (37.6, 127.0, {"railway": "subway_entrance", "ref": "7"})
        )
        # 정렬된 pbf 를 유지해야 한다
        self.assertEqual(
            _read_order(self.output_path),
            [("n", 1), ("n", 2), ("n", 3), ("n", 4), ("n", 900000000001), ("w", 10), ("w", 20), ("r", 30)],
        )

    def test_apply_add_nodes_written_in_id_order(self):
        overrides = Overrides(
            add_nodes={900000000002: (37.61, 127.0, {"ref": "8"}), 900000000001: (37.6, 127.0, {"ref": "7"})}
        )
        patch_osm.apply(self.source_path, self.output_path, overrides)
        self.assertEqual(
            _read_order(self.output_path),
            [
                ("n", 1),
                ("n", 2),
                ("n", 3),
                ("n", 4),
                ("n", 900000000001),
                ("n", 900000000002),
                ("w", 10),
                ("w", 20),
                ("r", 30),
            ],
        )

    def test_apply_add_node_without_ways_written_at_end(self):
        source_path = os.path.join(self.directory, "nodes.osm.pbf")
        with osmium.SimpleWriter(source_path) as writer:
            writer.add(osmium.osm.mutable.Node(id=1, location=(126.9, 37.5), tags={}))
        patch_osm.apply(source_path, self.output_path, Overrides(add_nodes={900000000001: (37.6, 127.0, {"ref": "7"})}))
        self.assertEqual(list(_read_nodes(self.output_path)), [1, 900000000001])

    def test_apply_add_node_on_patched_file_replaces_previous_node(self):
        patch_osm.apply(
            self.source_path, self.output_path, Overrides(add_nodes={900000000001: (37.6, 127.0, {"ref": "7"})})
        )
        again = os.path.join(self.directory, "again.osm.pbf")
        patch_osm.apply(self.output_path, again, Overrides(add_nodes={900000000001: (37.61, 127.01, {"ref": "7-1"})}))
        self.assertEqual(
            _read_nodes(again),
            {
                1: (37.5, 126.9, {}),
                2: (37.5, 126.901, {}),
                3: (37.501, 126.9, {}),
                4: (37.5, 126.8998, {"railway": "subway_entrance", "ref": "10", "description": "x"}),
                900000000001: (37.61, 127.01, {"ref": "7-1"}),
            },
        )
        self.assertEqual(
            _read_order(again),
            [("n", 1), ("n", 2), ("n", 3), ("n", 4), ("n", 900000000001), ("w", 10), ("w", 20), ("r", 30)],
        )


class DropMissingTest(unittest.TestCase):
    """OSM 을 다시 받아 대상이 사라진 항목만 빼고 나머지는 그대로 적용한다(--skip-missing)."""

    def test_drop_missing_entries_without_targets_dropped_rest_kept(self):
        directory = tempfile.mkdtemp()
        source_path, output_path = os.path.join(directory, "src.osm.pbf"), os.path.join(directory, "dst.osm.pbf")
        _write_pbf(source_path, node4_tags={"ref": "1"})
        overrides = Overrides(
            tags={10: {"foot": "yes"}, 99: {"foot": "yes"}},
            add={900000000001: ([4, 1], {"highway": "footway"}), 900000000002: ([1, 77], {"highway": "footway"})},
            rules=[
                patch_osm.Rule({"highway": "residential"}, None, [], {"lit": "yes"}),
                patch_osm.Rule({"highway": "motorway"}, None, [], {"lit": "yes"}),
            ],
            node_tags={4: {"ref": "2"}, 98: {"ref": "3"}},
            add_nodes={900000000001: (37.6, 127.0, {"ref": "7"})},
        )
        applied, missing, hits, applied_nodes = patch_osm.apply(source_path, output_path, overrides)
        kept, skipped = patch_osm.drop_missing(overrides, applied, missing, hits, applied_nodes)
        self.assertEqual(
            skipped, ["way 99", "add_way 900000000002(노드 [77])", "rule {'highway': 'motorway'} name~", "node 98"]
        )
        self.assertEqual(
            (list(kept.tags), list(kept.add), len(kept.rules), list(kept.node_tags), list(kept.add_nodes)),
            ([10], [900000000001], 1, [4], [900000000001]),
        )
        again = os.path.join(directory, "again.osm.pbf")
        applied, missing, hits, applied_nodes = patch_osm.apply(source_path, again, kept)
        self.assertEqual((applied, missing, hits, applied_nodes), ({10}, set(), [1], {4}))
        self.assertNotIn(900000000002, _read_ways(again))  # 없는 노드를 가리키는 way 는 쓰지 않는다


class MainArgumentsTest(unittest.TestCase):
    """main 의 인자 배선. PBF·OVERRIDES 를 임시 파일로 바꿔 부른다(실제 otp/data 를 덮어쓰지 않게)."""

    def setUp(self):
        self.directory = tempfile.mkdtemp()
        self.pbf = os.path.join(self.directory, "seoul.osm.pbf")
        self.overrides = os.path.join(self.directory, "o.json")
        _write_pbf(self.pbf)
        self.write_overrides([10, 99])  # way 99 는 파일에 없다

    def write_overrides(self, way_ids: list[int]) -> None:
        with open(self.overrides, "w", encoding="utf-8") as f:
            json.dump([{"way": way_id, "tags": {"foot": "yes"}} for way_id in way_ids], f)

    def run_main(self, argv: list[str]) -> tuple[int, str, str]:
        stdout_buffer, stderr_buffer = io.StringIO(), io.StringIO()
        with (
            mock.patch.object(patch_osm, "PBF", self.pbf),
            mock.patch.object(patch_osm, "OVERRIDES", self.overrides),
            mock.patch.object(sys, "argv", ["patch_osm.py", *argv]),
            contextlib.redirect_stdout(stdout_buffer),
            contextlib.redirect_stderr(stderr_buffer),
        ):
            code = patch_osm.main()
        # 중간 파일(seoul.patching.osm.pbf)을 남기지 않는다
        self.assertEqual(os.listdir(self.directory), ["o.json", "seoul.osm.pbf"])
        return code, stdout_buffer.getvalue(), stderr_buffer.getvalue()

    def test_main_missing_target_without_flag_fails_and_keeps_input(self):
        code, _, stderr_text = self.run_main([])
        self.assertEqual(code, 1)
        self.assertIn("way 없음: [99]", stderr_text)
        self.assertEqual(_read_ways(self.pbf)[10][1]["foot"], "no")  # _write_pbf 그대로

    def test_main_missing_target_with_skip_missing_applies_rest(self):
        code, stdout_text, _ = self.run_main(["--skip-missing"])
        self.assertEqual(code, 0)
        self.assertEqual(_read_ways(self.pbf)[10][1]["foot"], "yes")
        # deploy/refresh/checks.py 가 읽는 줄
        self.assertIn("건너뜀(OSM 에 대상 없음): way 99\n", stdout_text)

    def test_main_help_prints_usage_and_keeps_input(self):
        self.write_overrides([10])
        with self.assertRaises(SystemExit) as raised:
            self.run_main(["--help"])
        self.assertEqual(raised.exception.code, 0)
        self.assertEqual(_read_ways(self.pbf)[10][1]["foot"], "no")

    def test_main_unknown_argument_fails_and_keeps_input(self):
        self.write_overrides([10])
        with self.assertRaises(SystemExit) as raised:
            self.run_main(["--skip-mising"])
        self.assertEqual(raised.exception.code, 2)
        self.assertEqual(_read_ways(self.pbf)[10][1]["foot"], "no")


class LoadOverridesTest(unittest.TestCase):
    def write(self, items) -> str:
        path = os.path.join(tempfile.mkdtemp(), "o.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump(items, f)
        return path

    def test_load_overrides_all_kinds_parsed(self):
        path = self.write(
            [
                {"way": 10, "tags": {"foot": "yes"}, "reason": "r", "checked": "2026-10-01"},
                {"add_way": 900000000001, "nodes": [1, 2], "tags": {"highway": "footway"}},
                {
                    "rule": {"match": {"highway": "cycleway"}, "name_regex": "출입로", "unset": ["foot"]},
                    "tags": {"foot": "yes"},
                },
                {"node": 4, "tags": {"ref": "11"}},
                {"add_node": 900000000001, "lat": 37.6, "lon": 127.0, "tags": {"ref": "7"}},
            ]
        )
        overrides = patch_osm.load_overrides(path)
        self.assertEqual(overrides.tags, {10: {"foot": "yes"}})
        self.assertEqual(overrides.add, {900000000001: ([1, 2], {"highway": "footway"})})
        self.assertEqual(overrides.node_tags, {4: {"ref": "11"}})
        self.assertEqual(overrides.add_nodes, {900000000001: (37.6, 127.0, {"ref": "7"})})
        self.assertEqual(len(overrides.rules), 1)
        self.assertTrue(overrides.rules[0].matches({"highway": "cycleway", "name": "홍제천 자전거길 출입로"}))

    def assert_rejected(self, items) -> None:
        with self.assertRaises(ValueError):
            patch_osm.load_overrides(self.write(items))

    def test_load_overrides_duplicate_way_rejected(self):
        self.assert_rejected([{"way": 10, "tags": {"a": "b"}}, {"way": 10, "tags": {"a": "c"}}])

    def test_load_overrides_empty_tags_rejected(self):
        self.assert_rejected([{"way": 10, "tags": {}}])

    def test_load_overrides_non_string_tag_value_rejected(self):
        self.assert_rejected([{"way": 10, "tags": {"a": 1}}])

    def test_load_overrides_add_way_with_one_node_rejected(self):
        self.assert_rejected([{"add_way": 1, "nodes": [5], "tags": {"highway": "footway"}}])

    def test_load_overrides_entry_without_kind_rejected(self):
        self.assert_rejected([{"tags": {"a": "b"}}])

    def test_load_overrides_rule_with_empty_match_rejected(self):
        # 빈 match 는 모든 way 에 걸린다
        self.assert_rejected([{"rule": {"match": {}}, "tags": {"foot": "yes"}}])

    def test_load_overrides_duplicate_node_rejected(self):
        self.assert_rejected([{"node": 4, "tags": {"ref": "1"}}, {"node": 4, "tags": {"ref": "2"}}])

    def test_load_overrides_add_node_with_swapped_coordinates_rejected(self):
        self.assert_rejected([{"add_node": 900000000001, "lat": 127.0, "lon": 37.6, "tags": {"ref": "7"}}])

    def test_load_overrides_duplicate_add_node_rejected(self):
        self.assert_rejected(
            [
                {"add_node": 900000000001, "lat": 37.6, "lon": 127.0, "tags": {"ref": "7"}},
                {"add_node": 900000000001, "lat": 37.6, "lon": 127.0, "tags": {"ref": "8"}},
            ]
        )

    def test_load_overrides_add_node_id_in_osm_range_rejected(self):
        self.assert_rejected([{"add_node": 3401490115, "lat": 37.6, "lon": 127.0, "tags": {"ref": "7"}}])

    def test_load_overrides_add_way_linking_add_node_rejected(self):
        self.assert_rejected(
            [
                {"add_way": 900000000001, "nodes": [1, 900000000001], "tags": {"highway": "footway"}},
                {"add_node": 900000000001, "lat": 37.6, "lon": 127.0, "tags": {"ref": "7"}},
            ]
        )


if __name__ == "__main__":
    unittest.main()
