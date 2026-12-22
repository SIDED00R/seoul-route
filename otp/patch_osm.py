"""osm-overrides.json 의 오버라이드를 data/seoul.osm.pbf 에 적용한다. 다시 적용해도 결과는 같다.

실행: python otp/patch_osm.py [--skip-missing]   (extract_seoul.py 뒤, 그래프 빌드 전)
OSM 에 대상이 없는 항목이 하나라도 있으면 실패한다. --skip-missing 이면 그런 항목만 빼고 적용한다.
"""

import json
import os
import re
import sys
import time
from dataclasses import dataclass, field

import osmium

_DIRECTORY = os.path.dirname(os.path.abspath(__file__))
PBF = os.path.join(_DIRECTORY, "data", "seoul.osm.pbf")
OVERRIDES = os.path.join(_DIRECTORY, "osm-overrides.json")
_NEW_ID_MIN = 900_000_000_000  # add_node id 하한. OSM 실제 노드 id 와 겹치지 않는 대역


@dataclass
class Rule:
    match: dict[str, str]
    name_regex: re.Pattern | None
    unset: list[str]
    tags: dict[str, str]

    def matches(self, tags: dict[str, str]) -> bool:
        if any(tags.get(key) != value for key, value in self.match.items()):
            return False
        if self.name_regex and not self.name_regex.search(tags.get("name", "")):
            return False
        # 이미 이 규칙이 쓴 값이면 걸린 것으로 센다(패치된 파일에 다시 적용할 때).
        return all(key not in tags or tags[key] == self.tags.get(key) for key in self.unset)


@dataclass
class Overrides:
    tags: dict[int, dict[str, str]] = field(default_factory=dict)  # way id → 덮어쓸 태그
    add: dict[int, tuple[list[int], dict[str, str]]] = field(default_factory=dict)  # 새 way id → (노드, 태그)
    rules: list[Rule] = field(default_factory=list)
    node_tags: dict[int, dict[str, str]] = field(default_factory=dict)  # 노드 id → 덮어쓸 태그
    add_nodes: dict[int, tuple[float, float, dict[str, str]]] = field(
        default_factory=dict
    )  # 새 노드 id → (위도, 경도, 태그)


def _check_tags(label: str, tags) -> dict[str, str]:
    if not isinstance(tags, dict) or not tags or any(not isinstance(value, str) for value in tags.values()):
        raise ValueError(f"{label}: tags 는 비지 않은 문자열 사전이어야 한다")
    return tags


def _parse_rule(item: dict) -> Rule:
    rule_definition = item["rule"]
    match = rule_definition.get("match") or {}
    if not match or any(not isinstance(value, str) for value in match.values()):
        raise ValueError(f"rule {rule_definition}: match 는 비지 않은 문자열 사전이어야 한다")
    regex = re.compile(rule_definition["name_regex"]) if rule_definition.get("name_regex") else None
    return Rule(
        match, regex, list(rule_definition.get("unset", [])), _check_tags(f"rule {rule_definition}", item["tags"])
    )


def load_overrides(path: str) -> Overrides:
    """오버라이드 목록을 읽는다. 항목은 다섯 가지이고, 근거("reason")와 확인일("checked")을 같이 적는다.

      {"way": id, "tags": {키: 값}}                          기존 way 의 태그를 덮어쓴다(나머지 태그는 유지)
      {"add_way": id, "nodes": [노드 id…], "tags": {…}}      파일에 있는 노드들을 잇는 way 를 새로 만든다
      {"node": id, "tags": {…}}                              기존 노드의 태그를 덮어쓴다(예: 출입구 번호 ref)
      {"add_node": id, "lat": 위도, "lon": 경도, "tags": {…}}  어느 way 에도 안 붙은 노드를 새로 만든다
      {"rule": {"match": {키: 값}, "name_regex": 정규식, "unset": [키…]}, "tags": {…}}
          match 태그가 모두 같고 name 이 정규식에 걸리며 unset 키가 없는 way 전부의 태그를 덮어쓴다. OSM 을 새로
          받아도 새 way 까지 덮이므로 같은 성격의 결함이 여럿일 때 쓴다.
    새로 만드는 way·노드의 id 는 OSM 에 없는 값(9e11 대)을 쓴다.

    Raises:
        ValueError: 같은 대상이 두 번 있거나, 태그·노드 수·좌표·add_node id 가 맞지 않거나, 모르는 종류다.
    """
    with open(path, encoding="utf-8") as f:
        items = json.load(f)
    out = Overrides()
    for item in items:
        if "way" in item:
            way_id = int(item["way"])
            if way_id in out.tags:
                raise ValueError(f"way {way_id} 가 목록에 두 번 있다")
            out.tags[way_id] = _check_tags(f"way {way_id}", item["tags"])
        elif "add_way" in item:
            way_id = int(item["add_way"])
            nodes = [int(node) for node in item["nodes"]]
            if way_id in out.add or len(nodes) < 2:
                raise ValueError(f"add_way {way_id}: id 중복이거나 노드가 2개 미만")
            out.add[way_id] = (nodes, _check_tags(f"add_way {way_id}", item["tags"]))
        elif "rule" in item:
            out.rules.append(_parse_rule(item))
        elif "node" in item:
            node_id = int(item["node"])
            if node_id in out.node_tags:
                raise ValueError(f"node {node_id} 가 목록에 두 번 있다")
            out.node_tags[node_id] = _check_tags(f"node {node_id}", item["tags"])
        elif "add_node" in item:
            node_id = int(item["add_node"])
            latitude, longitude = float(item["lat"]), float(item["lon"])
            if (
                node_id in out.add_nodes
                or node_id < _NEW_ID_MIN
                or not (-90 <= latitude <= 90 and -180 <= longitude <= 180)
            ):
                raise ValueError(f"add_node {node_id}: id 중복이거나 {_NEW_ID_MIN} 미만이거나 좌표가 범위 밖")
            out.add_nodes[node_id] = (latitude, longitude, _check_tags(f"add_node {node_id}", item["tags"]))
        else:
            raise ValueError(f"항목에 way·add_way·rule·node·add_node 가 없다: {item}")
    linked = set().union(*(nodes for nodes, _ in out.add.values())) & set(out.add_nodes)
    if linked:
        raise ValueError(
            f"add_way 가 add_node 노드 {sorted(linked)} 를 잇는다 — add_node 는 어느 way 에도 안 붙은 노드다"
        )
    return out


def apply(source_path: str, output_path: str, overrides: Overrides) -> tuple[set[int], set[int], list[int], set[int]]:
    """source_path 에 overrides 를 적용해 output_path 에 쓴다. 새로 만들 id 가 이미 파일에 있으면 목록의 것으로 바꾼다.

    Returns:
        (파일에 있던 overrides.tags 의 way id, 파일에 없던 overrides.add 의 노드 id, 규칙마다 걸린 way 수,
        파일에 있던 overrides.node_tags 의 노드 id)
    """
    applied: set[int] = set()
    applied_nodes: set[int] = set()
    rule_hits = [0] * len(overrides.rules)
    need = set().union(*(nodes for nodes, _ in overrides.add.values()))
    with osmium.SimpleWriter(output_path) as writer:
        additions = _Additions(writer, overrides)
        for osm_object in osmium.FileProcessor(source_path):
            if osm_object.is_node():
                need.discard(osm_object.id)
                if osm_object.id in overrides.add_nodes:
                    continue  # 이전 패치가 만든 노드 — flush_nodes 가 목록의 것으로 다시 쓴다
                if osm_object.id in overrides.node_tags:
                    writer.add(osm_object.replace(tags={**dict(osm_object.tags), **overrides.node_tags[osm_object.id]}))
                    applied_nodes.add(osm_object.id)
                    continue
            elif osm_object.is_way():
                additions.flush_nodes()
                if osm_object.id in overrides.add:
                    continue  # 이전 패치가 만든 way — flush_ways 가 목록의 것으로 다시 쓴다
                tags = _override_way_tags(osm_object, overrides, rule_hits, applied)
                if tags is not None:
                    writer.add(osm_object.replace(tags=tags))
                    continue
            else:
                additions.flush_nodes()
                additions.flush_ways()
            writer.add(osm_object)
        additions.flush_nodes()
        additions.flush_ways()
    return applied, need, rule_hits, applied_nodes


class _Additions:
    """overrides.add_nodes 의 노드와 overrides.add 의 way 를 각각 한 번만 쓴다.

    pbf 의 노드, way, relation 순서를 지키도록 노드는 첫 way 앞에, way 는 첫 relation 앞에 쓴다.
    """

    def __init__(self, writer, overrides: Overrides) -> None:
        self._writer = writer
        self._overrides = overrides
        self._nodes_added = False
        self._ways_added = False

    def flush_nodes(self) -> None:
        if self._nodes_added:
            return
        self._nodes_added = True
        for node_id, (latitude, longitude, tags) in sorted(self._overrides.add_nodes.items()):
            self._writer.add(osmium.osm.mutable.Node(id=node_id, location=(longitude, latitude), tags=tags))

    def flush_ways(self) -> None:
        if self._ways_added:
            return
        self._ways_added = True
        for way_id, (nodes, tags) in self._overrides.add.items():
            self._writer.add(osmium.osm.mutable.Way(id=way_id, nodes=nodes, tags=tags))


def _override_way_tags(way, overrides: Overrides, rule_hits: list[int], applied: set[int]) -> dict[str, str] | None:
    """규칙, overrides.tags 순으로 적용한 way 태그. 둘 다 걸리지 않으면 None 이다. 걸린 규칙은 rule_hits 에, overrides.tags 에
    있던 way id 는 applied 에 적는다."""
    tags = dict(way.tags)
    changed = False
    for i, rule in enumerate(overrides.rules):
        if rule.matches(tags):
            tags.update(rule.tags)
            rule_hits[i] += 1
            changed = True
    if way.id in overrides.tags:
        tags.update(overrides.tags[way.id])
        applied.add(way.id)
        changed = True
    return tags if changed else None


def drop_missing(
    overrides: Overrides, applied: set[int], missing_nodes: set[int], rule_hits: list[int], applied_nodes: set[int]
) -> tuple[Overrides, list[str]]:
    """apply 결과에서 파일에 대상이 없던 항목을 뺀 목록과 뺀 항목 설명. add_way 는 노드가 하나라도 없으면 뺀다."""
    missing_additions = {way_id for way_id, (nodes, _) in overrides.add.items() if missing_nodes & set(nodes)}
    skipped = [f"way {way_id}" for way_id in sorted(set(overrides.tags) - applied)]
    skipped += [
        f"add_way {way_id}(노드 {sorted(missing_nodes & set(overrides.add[way_id][0]))})"
        for way_id in sorted(missing_additions)
    ]
    skipped += [
        f"rule {rule.match} name~{rule.name_regex.pattern if rule.name_regex else ''}"
        for rule, hit_count in zip(overrides.rules, rule_hits, strict=True)
        if hit_count == 0
    ]
    skipped += [f"node {node_id}" for node_id in sorted(set(overrides.node_tags) - applied_nodes)]
    kept = Overrides(
        tags={way_id: tags for way_id, tags in overrides.tags.items() if way_id in applied},
        add={way_id: addition for way_id, addition in overrides.add.items() if way_id not in missing_additions},
        rules=[rule for rule, hit_count in zip(overrides.rules, rule_hits, strict=True) if hit_count > 0],
        node_tags={node_id: tags for node_id, tags in overrides.node_tags.items() if node_id in applied_nodes},
        add_nodes=dict(overrides.add_nodes),
    )
    return kept, skipped


def main() -> int:
    if not os.path.exists(PBF):
        print(f"입력 없음: {PBF} — extract_seoul.py 를 먼저 실행한다", file=sys.stderr)
        return 1
    skip_missing = "--skip-missing" in sys.argv[1:]
    overrides = load_overrides(OVERRIDES)
    temporary_path = os.path.join(os.path.dirname(PBF), "seoul.patching.osm.pbf")  # osmium 은 확장자로 형식을 정한다
    if os.path.exists(temporary_path):
        os.remove(temporary_path)
    started_at = time.time()
    applied, missing_nodes, rule_hits, applied_nodes = apply(PBF, temporary_path, overrides)
    missing = sorted(set(overrides.tags) - applied)
    missing_tag_nodes = sorted(set(overrides.node_tags) - applied_nodes)
    empty_rules = [i for i, hit_count in enumerate(rule_hits) if hit_count == 0]
    if missing or missing_nodes or empty_rules or missing_tag_nodes:
        os.remove(temporary_path)
        if not skip_missing:
            print(
                f"way 없음: {missing}, add_way 노드 없음: {sorted(missing_nodes)}, 걸린 way 없는 규칙(순번): "
                f"{empty_rules}, node 없음: {missing_tag_nodes} — OSM 을 다시 받았으면 {OVERRIDES} 를 다시 확인한다",
                file=sys.stderr,
            )
            return 1
        overrides, skipped = drop_missing(overrides, applied, missing_nodes, rule_hits, applied_nodes)
        applied, missing_nodes, rule_hits, applied_nodes = apply(PBF, temporary_path, overrides)
        for skipped_item in skipped:
            # deploy/refresh 가 이 줄을 읽어 경고로 남긴다.
            print(f"건너뜀(OSM 에 대상 없음): {skipped_item}")
    os.replace(temporary_path, PBF)
    _print_applied(overrides, applied, rule_hits, applied_nodes)
    print(
        f"완료 {PBF}: 규칙 {sum(rule_hits)}개·way {len(applied)}개 덮어씀, {len(overrides.add)}개 추가, "
        f"노드 {len(applied_nodes)}개 덮어씀, {len(overrides.add_nodes)}개 추가, {time.time() - started_at:.0f}초"
    )
    return 0


def _print_applied(overrides: Overrides, applied: set[int], rule_hits: list[int], applied_nodes: set[int]) -> None:
    for rule, hit_count in zip(overrides.rules, rule_hits, strict=True):
        print(
            f"rule {rule.match} name~{rule.name_regex.pattern if rule.name_regex else ''}: way {hit_count}개 {rule.tags}"
        )
    for way_id in sorted(applied):
        print(f"way {way_id}: {overrides.tags[way_id]}")
    for way_id, (nodes, tags) in overrides.add.items():
        print(f"add_way {way_id}: nodes {nodes} {tags}")
    for node_id in sorted(applied_nodes):
        print(f"node {node_id}: {overrides.node_tags[node_id]}")
    for node_id, (latitude, longitude, tags) in overrides.add_nodes.items():
        print(f"add_node {node_id}: {latitude},{longitude} {tags}")


if __name__ == "__main__":
    sys.exit(main())
