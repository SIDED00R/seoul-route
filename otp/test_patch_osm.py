"""patch_osm 검증. 실행: cd otp && python -m unittest test_patch_osm"""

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


def write_pbf(path: str, node4_tags: dict[str, str] | None = None) -> None:
    """way 10(foot=no 산책로)·way 20(도로)과 노드 1~4. 노드 4 는 어느 way 에도 안 붙은 고립 노드(태그 node4_tags)."""
    with osmium.SimpleWriter(path) as w:
        for nid, (lat, lon) in {1: (37.5, 126.9), 2: (37.5, 126.901), 3: (37.501, 126.9)}.items():
            w.add(osmium.osm.mutable.Node(id=nid, location=(lon, lat), tags={}))
        w.add(osmium.osm.mutable.Node(id=4, location=(126.8998, 37.5), tags=node4_tags or {}))
        w.add(
            osmium.osm.mutable.Way(
                id=10, nodes=[1, 2], tags={"highway": "service", "foot": "no", "name": "산책로 [공사중 폐쇄]"}
            )
        )
        w.add(osmium.osm.mutable.Way(id=20, nodes=[2, 3], tags={"highway": "residential", "name": "길"}))
        w.add(osmium.osm.mutable.Relation(id=30, members=[("w", 10, ""), ("w", 20, "")], tags={"type": "route"}))


def read_ways(path: str) -> dict[int, tuple[list[int], dict[str, str]]]:
    return {w.id: ([n.ref for n in w.nodes], dict(w.tags)) for w in osmium.FileProcessor(path, osmium.osm.WAY)}


def read_nodes(path: str) -> dict[int, tuple[float, float, dict[str, str]]]:
    return {
        n.id: (round(n.location.lat, 7), round(n.location.lon, 7), dict(n.tags))
        for n in osmium.FileProcessor(path, osmium.osm.NODE)
    }


def read_order(path: str) -> list[tuple[str, int]]:
    """파일에 쓰인 객체 순서: ("n"|"w"|"r", id)."""
    return [(o.type_str(), o.id) for o in osmium.FileProcessor(path)]


class ApplyTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.src = os.path.join(self.dir, "src.osm.pbf")
        self.dst = os.path.join(self.dir, "dst.osm.pbf")
        write_pbf(self.src)

    def test_apply_way_tag_override_changes_only_listed_way(self):
        applied, missing, _, _ = patch_osm.apply(
            self.src, self.dst, Overrides(tags={10: {"foot": "yes", "name": "산책로"}})
        )
        self.assertEqual((applied, missing), ({10}, set()))
        self.assertEqual(
            read_ways(self.dst),
            {
                10: ([1, 2], {"highway": "service", "foot": "yes", "name": "산책로"}),
                20: ([2, 3], {"highway": "residential", "name": "길"}),
            },
        )
        self.assertEqual(
            read_order(self.dst), [("n", 1), ("n", 2), ("n", 3), ("n", 4), ("w", 10), ("w", 20), ("r", 30)]
        )

    def test_apply_way_missing_from_file_left_out_of_applied(self):
        applied, _, _, _ = patch_osm.apply(self.src, self.dst, Overrides(tags={99: {"foot": "yes"}}))
        self.assertEqual(applied, set())
        self.assertEqual(read_ways(self.dst)[10][1]["foot"], "no")

    def test_apply_add_way_written_after_ways_before_relations(self):
        ov = Overrides(add={900000000001: ([4, 1], {"highway": "footway"})})
        applied, missing, _, _ = patch_osm.apply(self.src, self.dst, ov)
        self.assertEqual((applied, missing), (set(), set()))
        self.assertEqual(read_ways(self.dst)[900000000001], ([4, 1], {"highway": "footway"}))
        # 정렬된 pbf 를 유지해야 한다
        self.assertEqual(
            read_order(self.dst),
            [("n", 1), ("n", 2), ("n", 3), ("n", 4), ("w", 10), ("w", 20), ("w", 900000000001), ("r", 30)],
        )

    def test_apply_add_way_without_relations_written_at_end(self):
        src = os.path.join(self.dir, "norel.osm.pbf")
        with osmium.SimpleWriter(src) as w:
            w.add(osmium.osm.mutable.Node(id=1, location=(126.9, 37.5), tags={}))
            w.add(osmium.osm.mutable.Node(id=2, location=(126.901, 37.5), tags={}))
        patch_osm.apply(src, self.dst, Overrides(add={900000000001: ([1, 2], {"highway": "footway"})}))
        self.assertEqual(list(read_ways(self.dst)), [900000000001])

    def test_apply_add_way_with_unknown_node_reports_missing_node(self):
        ov = Overrides(add={900000000001: ([1, 77], {"highway": "footway"})})
        _, missing, _, _ = patch_osm.apply(self.src, self.dst, ov)
        self.assertEqual(missing, {77})

    def test_apply_add_way_on_patched_file_replaces_previous_way(self):
        patch_osm.apply(self.src, self.dst, Overrides(add={900000000001: ([4, 1], {"highway": "footway"})}))
        again = os.path.join(self.dir, "again.osm.pbf")
        patch_osm.apply(self.dst, again, Overrides(add={900000000001: ([4, 2], {"highway": "path"})}))
        self.assertEqual(
            read_ways(again),
            {
                10: ([1, 2], {"highway": "service", "foot": "no", "name": "산책로 [공사중 폐쇄]"}),
                20: ([2, 3], {"highway": "residential", "name": "길"}),
                900000000001: ([4, 2], {"highway": "path"}),
            },
        )
        self.assertEqual(
            read_order(again),
            [("n", 1), ("n", 2), ("n", 3), ("n", 4), ("w", 10), ("w", 20), ("w", 900000000001), ("r", 30)],
        )


class RuleTest(unittest.TestCase):
    """way 40 출입로 자전거길(foot 없음)·41 본선 자전거길·42 foot=no 나들목·43 출입로 footway."""

    RULE = patch_osm.Rule({"highway": "cycleway"}, re.compile("출입로|나들목"), ["foot"], {"foot": "yes"})

    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.src = os.path.join(self.dir, "src.osm.pbf")
        self.dst = os.path.join(self.dir, "dst.osm.pbf")
        with osmium.SimpleWriter(self.src) as w:
            for nid in range(1, 6):
                w.add(osmium.osm.mutable.Node(id=nid, location=(126.9 + nid / 1000, 37.5), tags={}))
            w.add(
                osmium.osm.mutable.Way(
                    id=40, nodes=[1, 2], tags={"highway": "cycleway", "name": "중랑천 자전거길 출입로"}
                )
            )
            w.add(osmium.osm.mutable.Way(id=41, nodes=[2, 3], tags={"highway": "cycleway", "name": "한강남자전거길"}))
            w.add(
                osmium.osm.mutable.Way(
                    id=42, nodes=[3, 4], tags={"highway": "cycleway", "name": "잠원나들목", "foot": "no"}
                )
            )
            w.add(osmium.osm.mutable.Way(id=43, nodes=[4, 5], tags={"highway": "footway", "name": "출입로"}))

    def test_apply_rule_overwrites_only_matching_ways(self):
        _, _, hits, _ = patch_osm.apply(self.src, self.dst, Overrides(rules=[self.RULE]))
        self.assertEqual(hits, [1])
        self.assertEqual(
            read_ways(self.dst),
            {
                40: ([1, 2], {"highway": "cycleway", "name": "중랑천 자전거길 출입로", "foot": "yes"}),
                41: ([2, 3], {"highway": "cycleway", "name": "한강남자전거길"}),  # 이름이 안 맞는다
                42: ([3, 4], {"highway": "cycleway", "name": "잠원나들목", "foot": "no"}),  # 명시된 보행 금지는 둔다
                43: ([4, 5], {"highway": "footway", "name": "출입로"}),  # highway 가 안 맞는다
            },
        )

    def test_apply_rule_on_patched_file_counts_already_applied_way(self):
        patch_osm.apply(self.src, self.dst, Overrides(rules=[self.RULE]))
        again = os.path.join(self.dir, "again.osm.pbf")
        _, _, hits, _ = patch_osm.apply(self.dst, again, Overrides(rules=[self.RULE]))
        self.assertEqual(hits, [1])

    def test_apply_way_override_and_rule_way_override_wins(self):
        patch_osm.apply(self.src, self.dst, Overrides(tags={40: {"foot": "designated"}}, rules=[self.RULE]))
        self.assertEqual(read_ways(self.dst)[40][1]["foot"], "designated")


class NodeTest(unittest.TestCase):
    """write_pbf 의 노드 4 를 출입구(railway·ref·description 태그)로 쓴다."""

    ENTRANCE = {"railway": "subway_entrance", "ref": "10", "description": "x"}

    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.src = os.path.join(self.dir, "src.osm.pbf")
        self.dst = os.path.join(self.dir, "dst.osm.pbf")
        write_pbf(self.src, node4_tags=self.ENTRANCE)

    def test_apply_node_tag_override_changes_listed_keys_only(self):
        _, _, _, applied_nodes = patch_osm.apply(self.src, self.dst, Overrides(node_tags={4: {"ref": "11"}}))
        self.assertEqual(applied_nodes, {4})
        self.assertEqual(
            read_nodes(self.dst),
            {
                1: (37.5, 126.9, {}),
                2: (37.5, 126.901, {}),
                3: (37.501, 126.9, {}),
                4: (37.5, 126.8998, {"railway": "subway_entrance", "ref": "11", "description": "x"}),
            },
        )
        self.assertEqual(read_ways(self.dst)[10][0], [1, 2])

    def test_apply_node_missing_from_file_left_out_of_applied_nodes(self):
        _, _, _, applied_nodes = patch_osm.apply(self.src, self.dst, Overrides(node_tags={99: {"ref": "1"}}))
        self.assertEqual(applied_nodes, set())

    def test_apply_add_node_written_after_last_node(self):
        ov = Overrides(add_nodes={900000000001: (37.6, 127.0, {"railway": "subway_entrance", "ref": "7"})})
        patch_osm.apply(self.src, self.dst, ov)
        self.assertEqual(read_nodes(self.dst)[900000000001], (37.6, 127.0, {"railway": "subway_entrance", "ref": "7"}))
        # 정렬된 pbf 를 유지해야 한다
        self.assertEqual(
            read_order(self.dst),
            [("n", 1), ("n", 2), ("n", 3), ("n", 4), ("n", 900000000001), ("w", 10), ("w", 20), ("r", 30)],
        )

    def test_apply_add_nodes_written_in_id_order(self):
        ov = Overrides(
            add_nodes={900000000002: (37.61, 127.0, {"ref": "8"}), 900000000001: (37.6, 127.0, {"ref": "7"})}
        )
        patch_osm.apply(self.src, self.dst, ov)
        self.assertEqual(
            read_order(self.dst),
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
        src = os.path.join(self.dir, "nodes.osm.pbf")
        with osmium.SimpleWriter(src) as w:
            w.add(osmium.osm.mutable.Node(id=1, location=(126.9, 37.5), tags={}))
        patch_osm.apply(src, self.dst, Overrides(add_nodes={900000000001: (37.6, 127.0, {"ref": "7"})}))
        self.assertEqual(list(read_nodes(self.dst)), [1, 900000000001])

    def test_apply_add_node_on_patched_file_replaces_previous_node(self):
        patch_osm.apply(self.src, self.dst, Overrides(add_nodes={900000000001: (37.6, 127.0, {"ref": "7"})}))
        again = os.path.join(self.dir, "again.osm.pbf")
        patch_osm.apply(self.dst, again, Overrides(add_nodes={900000000001: (37.61, 127.01, {"ref": "7-1"})}))
        self.assertEqual(
            read_nodes(again),
            {
                1: (37.5, 126.9, {}),
                2: (37.5, 126.901, {}),
                3: (37.501, 126.9, {}),
                4: (37.5, 126.8998, {"railway": "subway_entrance", "ref": "10", "description": "x"}),
                900000000001: (37.61, 127.01, {"ref": "7-1"}),
            },
        )
        self.assertEqual(
            read_order(again),
            [("n", 1), ("n", 2), ("n", 3), ("n", 4), ("n", 900000000001), ("w", 10), ("w", 20), ("r", 30)],
        )


class DropMissingTest(unittest.TestCase):
    """OSM 을 다시 받아 대상이 사라진 항목만 빼고 나머지는 그대로 적용한다(--skip-missing)."""

    def test_drop_missing_entries_without_targets_dropped_rest_kept(self):
        d = tempfile.mkdtemp()
        src, dst = os.path.join(d, "src.osm.pbf"), os.path.join(d, "dst.osm.pbf")
        write_pbf(src, node4_tags={"ref": "1"})
        ov = Overrides(
            tags={10: {"foot": "yes"}, 99: {"foot": "yes"}},
            add={900000000001: ([4, 1], {"highway": "footway"}), 900000000002: ([1, 77], {"highway": "footway"})},
            rules=[
                patch_osm.Rule({"highway": "residential"}, None, [], {"lit": "yes"}),
                patch_osm.Rule({"highway": "motorway"}, None, [], {"lit": "yes"}),
            ],
            node_tags={4: {"ref": "2"}, 98: {"ref": "3"}},
            add_nodes={900000000001: (37.6, 127.0, {"ref": "7"})},
        )
        applied, missing, hits, applied_nodes = patch_osm.apply(src, dst, ov)
        kept, skipped = patch_osm.drop_missing(ov, applied, missing, hits, applied_nodes)
        self.assertEqual(
            skipped, ["way 99", "add_way 900000000002(노드 [77])", "rule {'highway': 'motorway'} name~", "node 98"]
        )
        self.assertEqual(
            (list(kept.tags), list(kept.add), len(kept.rules), list(kept.node_tags), list(kept.add_nodes)),
            ([10], [900000000001], 1, [4], [900000000001]),
        )
        again = os.path.join(d, "again.osm.pbf")
        applied, missing, hits, applied_nodes = patch_osm.apply(src, again, kept)
        self.assertEqual((applied, missing, hits, applied_nodes), ({10}, set(), [1], {4}))
        self.assertNotIn(900000000002, read_ways(again))  # 없는 노드를 가리키는 way 는 쓰지 않는다


class MainSkipMissingTest(unittest.TestCase):
    """main 의 --skip-missing 배선. PBF·OVERRIDES 를 임시 파일로 바꿔 부른다(실제 otp/data 를 덮어쓰지 않게)."""

    def run_main(self, argv: list[str]) -> tuple[int, str, str, str]:
        d = tempfile.mkdtemp()
        pbf, overrides = os.path.join(d, "seoul.osm.pbf"), os.path.join(d, "o.json")
        write_pbf(pbf)
        with open(overrides, "w", encoding="utf-8") as f:
            json.dump([{"way": 10, "tags": {"foot": "yes"}}, {"way": 99, "tags": {"foot": "yes"}}], f)
        out, err = io.StringIO(), io.StringIO()
        with (
            mock.patch.object(patch_osm, "PBF", pbf),
            mock.patch.object(patch_osm, "OVERRIDES", overrides),
            mock.patch.object(sys, "argv", ["patch_osm.py", *argv]),
            contextlib.redirect_stdout(out),
            contextlib.redirect_stderr(err),
        ):
            code = patch_osm.main()
        # 중간 파일(seoul.patching.osm.pbf)을 남기지 않는다
        self.assertEqual(os.listdir(d), ["o.json", "seoul.osm.pbf"])
        return code, out.getvalue(), err.getvalue(), pbf

    def test_main_missing_target_without_flag_fails_and_keeps_input(self):
        code, _, err, pbf = self.run_main([])
        self.assertEqual(code, 1)
        self.assertIn("way 없음: [99]", err)
        self.assertEqual(read_ways(pbf)[10][1]["foot"], "no")  # write_pbf 그대로

    def test_main_missing_target_with_skip_missing_applies_rest(self):
        code, out, _, pbf = self.run_main(["--skip-missing"])
        self.assertEqual(code, 0)
        self.assertEqual(read_ways(pbf)[10][1]["foot"], "yes")
        # refresh-data.ps1 이 Select-String 으로 읽는 줄
        self.assertIn("건너뜀(OSM 에 대상 없음): way 99\n", out)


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
        ov = patch_osm.load_overrides(path)
        self.assertEqual(ov.tags, {10: {"foot": "yes"}})
        self.assertEqual(ov.add, {900000000001: ([1, 2], {"highway": "footway"})})
        self.assertEqual(ov.node_tags, {4: {"ref": "11"}})
        self.assertEqual(ov.add_nodes, {900000000001: (37.6, 127.0, {"ref": "7"})})
        self.assertEqual(len(ov.rules), 1)
        self.assertTrue(ov.rules[0].matches({"highway": "cycleway", "name": "홍제천 자전거길 출입로"}))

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
