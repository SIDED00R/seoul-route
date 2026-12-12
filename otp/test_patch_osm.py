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
        for nid, (lat, lon) in {1: (37.5, 126.9), 2: (37.5, 126.901), 3: (37.501, 126.9), 4: (37.5, 126.8998)}.items():
            tags = (node4_tags or {}) if nid == 4 else {}
            w.add(osmium.osm.mutable.Node(id=nid, location=(lon, lat), tags=tags))
        w.add(
            osmium.osm.mutable.Way(
                id=10, nodes=[1, 2], tags={"highway": "service", "foot": "no", "name": "산책로 [공사중 폐쇄]"}
            )
        )
        w.add(osmium.osm.mutable.Way(id=20, nodes=[2, 3], tags={"highway": "residential", "name": "길"}))
        w.add(osmium.osm.mutable.Relation(id=30, members=[("w", 10, ""), ("w", 20, "")], tags={"type": "route"}))


def read_ways(path: str) -> dict[int, tuple[list[int], dict[str, str]]]:
    return {w.id: ([n.ref for n in w.nodes], dict(w.tags)) for w in osmium.FileProcessor(path, osmium.osm.WAY)}


def count(path: str, kind) -> int:
    return sum(1 for _ in osmium.FileProcessor(path, kind))


class ApplyTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.src = os.path.join(self.dir, "src.osm.pbf")
        self.dst = os.path.join(self.dir, "dst.osm.pbf")
        write_pbf(self.src)

    def test_overrides_listed_way_only(self):
        applied, missing, _, _ = patch_osm.apply(
            self.src, self.dst, Overrides(tags={10: {"foot": "yes", "name": "산책로"}})
        )
        self.assertEqual((applied, missing), ({10}, set()))
        ways = read_ways(self.dst)
        self.assertEqual(ways[10], ([1, 2], {"highway": "service", "foot": "yes", "name": "산책로"}))
        self.assertEqual(ways[20], ([2, 3], {"highway": "residential", "name": "길"}))
        self.assertEqual(count(self.dst, osmium.osm.NODE), 4)
        self.assertEqual(count(self.dst, osmium.osm.RELATION), 1)

    def test_missing_way_is_reported_not_applied(self):
        applied, _, _, _ = patch_osm.apply(self.src, self.dst, Overrides(tags={99: {"foot": "yes"}}))
        self.assertEqual(applied, set())
        self.assertEqual(read_ways(self.dst)[10][1]["foot"], "no")

    def test_add_way_links_existing_nodes(self):
        ov = Overrides(add={900000000001: ([4, 1], {"highway": "footway"})})
        applied, missing, _, _ = patch_osm.apply(self.src, self.dst, ov)
        self.assertEqual((applied, missing), (set(), set()))
        ways = read_ways(self.dst)
        self.assertEqual(ways[900000000001], ([4, 1], {"highway": "footway"}))
        self.assertEqual(set(ways), {10, 20, 900000000001})
        # 새 way 는 기존 way 뒤·relation 앞에 놓인다(정렬된 pbf 유지)
        order = [(o.is_node(), o.is_way(), o.id) for o in osmium.FileProcessor(self.dst)]
        self.assertEqual([i for _, w, i in order if w], [10, 20, 900000000001])
        self.assertEqual(order[-1][2], 30)

    def test_add_way_without_relations_still_written(self):
        src = os.path.join(self.dir, "norel.osm.pbf")
        with osmium.SimpleWriter(src) as w:
            w.add(osmium.osm.mutable.Node(id=1, location=(126.9, 37.5), tags={}))
            w.add(osmium.osm.mutable.Node(id=2, location=(126.901, 37.5), tags={}))
        patch_osm.apply(src, self.dst, Overrides(add={900000000001: ([1, 2], {"highway": "footway"})}))
        self.assertEqual(list(read_ways(self.dst)), [900000000001])

    def test_add_way_reports_missing_nodes(self):
        ov = Overrides(add={900000000001: ([1, 77], {"highway": "footway"})})
        _, missing, _, _ = patch_osm.apply(self.src, self.dst, ov)
        self.assertEqual(missing, {77})

    def test_add_way_replaces_way_from_previous_patch(self):
        ov = Overrides(add={900000000001: ([4, 1], {"highway": "footway"})})
        patch_osm.apply(self.src, self.dst, ov)
        again = os.path.join(self.dir, "again.osm.pbf")
        ov2 = Overrides(add={900000000001: ([4, 2], {"highway": "path"})})
        patch_osm.apply(self.dst, again, ov2)
        ways = read_ways(again)
        self.assertEqual(ways[900000000001], ([4, 2], {"highway": "path"}))
        self.assertEqual(count(again, osmium.osm.WAY), 3)

    def test_idempotent(self):
        ov = Overrides(tags={10: {"foot": "yes"}})
        patch_osm.apply(self.src, self.dst, ov)
        again = os.path.join(self.dir, "again.osm.pbf")
        patch_osm.apply(self.dst, again, ov)
        self.assertEqual(read_ways(self.dst), read_ways(again))


class RuleTest(unittest.TestCase):
    """way 40 출입로 자전거길(foot 없음)·41 본선 자전거길·42 foot=no 나들목·43 출입로 footway."""

    RULE = patch_osm.Rule({"highway": "cycleway"}, patch_osm.re.compile("출입로|나들목"), ["foot"], {"foot": "yes"})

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

    def test_rule_sets_only_matching_ways(self):
        _, _, hits, _ = patch_osm.apply(self.src, self.dst, Overrides(rules=[self.RULE]))
        self.assertEqual(hits, [1])
        ways = read_ways(self.dst)
        self.assertEqual(ways[40][1].get("foot"), "yes")
        self.assertNotIn("foot", ways[41][1])  # 이름이 안 맞는다
        self.assertEqual(ways[42][1]["foot"], "no")  # 명시된 보행 금지는 둔다
        self.assertNotIn("foot", ways[43][1])  # highway 가 안 맞는다

    def test_rerun_counts_already_applied(self):
        patch_osm.apply(self.src, self.dst, Overrides(rules=[self.RULE]))
        again = os.path.join(self.dir, "again.osm.pbf")
        _, _, hits, _ = patch_osm.apply(self.dst, again, Overrides(rules=[self.RULE]))
        self.assertEqual(hits, [1])
        self.assertEqual(read_ways(self.dst), read_ways(again))

    def test_way_override_wins_over_rule(self):
        patch_osm.apply(self.src, self.dst, Overrides(tags={40: {"foot": "designated"}}, rules=[self.RULE]))
        self.assertEqual(read_ways(self.dst)[40][1]["foot"], "designated")


def read_nodes(path: str) -> dict[int, tuple[float, float, dict[str, str]]]:
    return {
        n.id: (round(n.location.lat, 7), round(n.location.lon, 7), dict(n.tags))
        for n in osmium.FileProcessor(path, osmium.osm.NODE)
    }


class NodeTest(unittest.TestCase):
    """write_pbf 의 노드 4 를 출입구(railway·ref·description 태그)로 쓴다."""

    ENTRANCE = {"railway": "subway_entrance", "ref": "10", "description": "x"}

    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.src = os.path.join(self.dir, "src.osm.pbf")
        self.dst = os.path.join(self.dir, "dst.osm.pbf")
        write_pbf(self.src, node4_tags=self.ENTRANCE)

    def test_node_tags_overwrite_listed_keys_only(self):
        _, _, _, applied_nodes = patch_osm.apply(self.src, self.dst, Overrides(node_tags={4: {"ref": "11"}}))
        self.assertEqual(applied_nodes, {4})
        nodes = read_nodes(self.dst)
        self.assertEqual(nodes[4], (37.5, 126.8998, {"railway": "subway_entrance", "ref": "11", "description": "x"}))
        self.assertEqual(nodes[1][2], {})
        self.assertEqual(read_ways(self.dst)[10][0], [1, 2])

    def test_missing_node_is_reported_not_applied(self):
        _, _, _, applied_nodes = patch_osm.apply(self.src, self.dst, Overrides(node_tags={99: {"ref": "1"}}))
        self.assertEqual(applied_nodes, set())

    def test_add_node_after_last_node(self):
        ov = Overrides(add_nodes={900000000001: (37.6, 127.0, {"railway": "subway_entrance", "ref": "7"})})
        patch_osm.apply(self.src, self.dst, ov)
        self.assertEqual(read_nodes(self.dst)[900000000001], (37.6, 127.0, {"railway": "subway_entrance", "ref": "7"}))
        # 새 노드는 기존 노드 뒤·첫 way 앞에 놓인다(정렬된 pbf 유지)
        order = [(o.is_node(), o.id) for o in osmium.FileProcessor(self.dst)]
        self.assertEqual(order[:6], [(True, 1), (True, 2), (True, 3), (True, 4), (True, 900000000001), (False, 10)])

    def test_add_nodes_written_in_id_order(self):
        ov = Overrides(
            add_nodes={900000000002: (37.61, 127.0, {"ref": "8"}), 900000000001: (37.6, 127.0, {"ref": "7"})}
        )
        patch_osm.apply(self.src, self.dst, ov)
        self.assertEqual(list(read_nodes(self.dst))[-2:], [900000000001, 900000000002])

    def test_add_node_without_ways_still_written(self):
        src = os.path.join(self.dir, "nodes.osm.pbf")
        with osmium.SimpleWriter(src) as w:
            w.add(osmium.osm.mutable.Node(id=1, location=(126.9, 37.5), tags={}))
        patch_osm.apply(src, self.dst, Overrides(add_nodes={900000000001: (37.6, 127.0, {"ref": "7"})}))
        self.assertEqual(list(read_nodes(self.dst)), [1, 900000000001])

    def test_add_node_replaces_node_from_previous_patch(self):
        patch_osm.apply(self.src, self.dst, Overrides(add_nodes={900000000001: (37.6, 127.0, {"ref": "7"})}))
        again = os.path.join(self.dir, "again.osm.pbf")
        patch_osm.apply(self.dst, again, Overrides(add_nodes={900000000001: (37.61, 127.01, {"ref": "7-1"})}))
        self.assertEqual(read_nodes(again)[900000000001], (37.61, 127.01, {"ref": "7-1"}))
        self.assertEqual(count(again, osmium.osm.NODE), 5)

    def test_idempotent(self):
        ov = Overrides(node_tags={4: {"ref": "11"}}, add_nodes={900000000001: (37.6, 127.0, {"ref": "7"})})
        patch_osm.apply(self.src, self.dst, ov)
        again = os.path.join(self.dir, "again.osm.pbf")
        _, _, _, applied_nodes = patch_osm.apply(self.dst, again, ov)
        self.assertEqual(applied_nodes, {4})
        self.assertEqual(read_nodes(self.dst), read_nodes(again))
        self.assertEqual(count(again, osmium.osm.NODE), 5)
        self.assertEqual(read_ways(self.dst), read_ways(again))


class DropMissingTest(unittest.TestCase):
    """OSM 을 다시 받아 대상이 사라진 항목만 빼고 나머지는 그대로 적용한다(--skip-missing)."""

    def test_drops_only_entries_without_targets(self):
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
    """main 의 --skip-missing 배선: 대상 없는 항목만 빼고 원본을 바꾸며, refresh-data.ps1 이 읽는 '건너뜀' 줄을 찍는다.
    PBF·OVERRIDES 를 임시 파일로 바꿔 부른다(실제 otp/data 를 덮어쓰지 않게)."""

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
        self.assertEqual(
            os.listdir(d), ["o.json", "seoul.osm.pbf"]
        )  # 중간 파일(seoul.patching.osm.pbf)을 남기지 않는다
        return code, out.getvalue(), err.getvalue(), pbf

    def test_without_flag_fails_and_keeps_input(self):
        code, _, err, pbf = self.run_main([])
        self.assertEqual(code, 1)
        self.assertIn("way 없음: [99]", err)
        self.assertEqual(read_ways(pbf)[10][1]["foot"], "no")  # write_pbf 그대로

    def test_skip_missing_applies_rest_and_prints_skipped(self):
        code, out, _, pbf = self.run_main(["--skip-missing"])
        self.assertEqual(code, 0)
        self.assertEqual(read_ways(pbf)[10][1]["foot"], "yes")
        # refresh-data.ps1 의 Select-String 패턴과 같은 정규식
        skipped = [m[1] for m in re.finditer(r"건너뜀\(OSM 에 대상 없음\): (.+)", out)]
        self.assertEqual(skipped, ["way 99"])


class LoadOverridesTest(unittest.TestCase):
    def write(self, items) -> str:
        path = os.path.join(tempfile.mkdtemp(), "o.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump(items, f)
        return path

    def test_parses_all_kinds(self):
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

    def test_rejects_bad_entries(self):
        bad = [
            [{"way": 10, "tags": {"a": "b"}}, {"way": 10, "tags": {"a": "c"}}],  # 중복
            [{"way": 10, "tags": {}}],  # 빈 태그
            [{"way": 10, "tags": {"a": 1}}],  # 문자열 아님
            [{"add_way": 1, "nodes": [5], "tags": {"highway": "footway"}}],  # 노드 1개
            [{"add_way": 1, "nodes": [5, 6], "tags": {}}],
            [{"tags": {"a": "b"}}],  # 종류 없음
            [{"rule": {"match": {}}, "tags": {"foot": "yes"}}],  # 빈 match 는 모든 way 에 걸린다
            [{"rule": {"match": {"highway": "cycleway"}}, "tags": {}}],
            [{"node": 4, "tags": {"ref": "1"}}, {"node": 4, "tags": {"ref": "2"}}],  # 중복
            [{"node": 4, "tags": {}}],
            [{"add_node": 900000000001, "lat": 37.6, "lon": 127.0, "tags": {}}],
            [{"add_node": 900000000001, "lat": 127.0, "lon": 37.6, "tags": {"ref": "7"}}],  # 위도·경도 뒤바뀜(범위 밖)
            [
                {"add_node": 900000000001, "lat": 37.6, "lon": 127.0, "tags": {"ref": "7"}},
                {"add_node": 900000000001, "lat": 37.6, "lon": 127.0, "tags": {"ref": "8"}},
            ],
            [{"add_node": 3401490115, "lat": 37.6, "lon": 127.0, "tags": {"ref": "7"}}],  # 실제 OSM id 대역
            [
                {"add_way": 900000000001, "nodes": [1, 900000000001], "tags": {"highway": "footway"}},
                {"add_node": 900000000001, "lat": 37.6, "lon": 127.0, "tags": {"ref": "7"}},
            ],  # 새 노드를 잇는 way
        ]
        for items in bad:
            with self.assertRaises(ValueError, msg=str(items)):
                patch_osm.load_overrides(self.write(items))

    def test_real_list_parses(self):
        ov = patch_osm.load_overrides(patch_osm.OVERRIDES)
        self.assertIn(1038687829, ov.tags)
        self.assertTrue(all(wid >= 900000000000 for wid in ov.add))
        self.assertTrue(all(nid >= patch_osm.NEW_ID_MIN for nid in ov.add_nodes))


if __name__ == "__main__":
    unittest.main()
