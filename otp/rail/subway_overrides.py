"""사람이 확인한 승강장 번호와 빠른 환승 칸(subway-overrides.json)을 만든 자료에 적용한다."""

import json
import os
from collections.abc import Sequence

_PATH = os.path.join(os.path.dirname(__file__), "subway-overrides.json")


def load_overrides() -> dict[str, list[dict]]:
    with open(_PATH, encoding="utf-8") as f:
        return json.load(f)


def apply_platforms(
    rules: list[dict], line: str, stations: Sequence[str], platforms: list[str], *, is_express: bool
) -> list[str]:
    """규칙에 맞는 역의 승강장 번호를 바꾼 목록. 한 역에 여러 규칙이 맞으면 먼저 적힌 것을 쓴다.

    express 가 적힌 규칙은 급행 여부가 같은 열차에만 쓴다.
    """
    rules = [rule for rule in rules if rule.get("express", is_express) == is_express]
    changed = list(platforms)
    for i in range(len(stations) - 1):
        for rule in rules:
            if _matches_platform_rule(rule, line, stations, i):
                changed[i] = rule["platform"]
                break
    return changed


def _matches_platform_rule(rule: dict, line: str, stations: Sequence[str], i: int) -> bool:
    previous = stations[i - 1] if i else ""
    return (
        (rule["line"], rule["station"], rule["next"]) == (line, stations[i], stations[i + 1])
        and rule.get("previous", previous) == previous
        and rule.get("terminal", stations[-1]) == stations[-1]
    )


def apply_transfers(rules: list[dict], entries: list[dict[str, str]]) -> tuple[list[dict[str, str]], list[str]]:
    """빠른 환승 칸을 바로잡은 행과, 원본의 칸이 from 과 달라 적용하지 않은 규칙의 설명."""
    skipped = []
    for rule in rules:
        targets = [entry for entry in entries if _is_transfer_target(rule, entry)]
        doors = sorted({entry["door"] for entry in targets})
        if doors != sorted(rule["from"]):
            name = " ".join((rule["line"], rule["station"], rule["previous"], rule["transfer_line"]))
            skipped.append(f"{name}: 원본 {doors}, 규칙 {rule['from']}")
            continue
        next_stations = dict.fromkeys(entry["next"] for entry in targets)
        entries = [entry for entry in entries if not _is_transfer_target(rule, entry)]
        entries += [{**targets[0], "next": name, "door": door} for name in next_stations for door in rule["to"]]
    return entries, skipped


def _is_transfer_target(rule: dict, entry: dict[str, str]) -> bool:
    return all(rule[key] == entry[key] for key in ("line", "station", "previous", "transfer_line"))
