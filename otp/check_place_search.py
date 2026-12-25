"""유명한 장소를 자판으로 한 글자씩 치듯 실제 서버에 검색해, 몇 글자째에 결과 위쪽에 나오는지 잰다.

place-search-cases.csv 의 장소마다 두벌식 입력 중에 검색창에 보이는 글자(조합 중인 글자 포함)를 차례로 보낸다.
다 쳐도 3위 안에 없는 곳이 있으면 종료 코드 1이다. 치는 도중 밀려나는 곳은 더 알려진 곳과 앞글자가 겹쳐서일 수 있어
("롯데" → 롯데백화점) 알리기만 한다. 카카오 API 를 실제로 부른다.
"""

import argparse
import concurrent.futures
import csv
import json
import os
import re
import statistics
import sys
import time
import urllib.parse
import urllib.request
from dataclasses import dataclass

_CASES_PATH = os.path.join(os.path.dirname(os.path.abspath(__file__)), "place-search-cases.csv")
_TOKEN_VARIABLE = "SEOUL_ROUTE_TOKEN"
_VISIBLE_RANK = 3
# 카카오는 초당 호출이 많으면 400(code -10)을 준다(실측). 검색 한 번이 최대 5번 부른다.
_WORKERS = 2
_FIRST_SYLLABLE = ord("가")
_VOWEL_COUNT = 21
_FINAL_COUNT = 28
_INITIALS = "ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ"
_VOWELS = "ㅏㅐㅑㅒㅓㅔㅕㅖㅗㅘㅙㅚㅛㅜㅝㅞㅟㅠㅡㅢㅣ"
_FINALS = " ㄱㄲㄳㄴㄵㄶㄷㄹㄺㄻㄼㄽㄾㄿㅀㅁㅂㅄㅅㅆㅇㅈㅊㅋㅌㅍㅎ"
# 두 번에 나눠 누르는 낱자에서 처음 누르는 낱자.
_FIRST_VOWEL = {"ㅘ": "ㅗ", "ㅙ": "ㅗ", "ㅚ": "ㅗ", "ㅝ": "ㅜ", "ㅞ": "ㅜ", "ㅟ": "ㅜ", "ㅢ": "ㅡ"}
_JOINED_FINALS = {
    "ㄱㅅ": "ㄳ",
    "ㄴㅈ": "ㄵ",
    "ㄴㅎ": "ㄶ",
    "ㄹㄱ": "ㄺ",
    "ㄹㅁ": "ㄻ",
    "ㄹㅂ": "ㄼ",
    "ㄹㅅ": "ㄽ",
    "ㄹㅌ": "ㄾ",
    "ㄹㅍ": "ㄿ",
    "ㄹㅎ": "ㅀ",
    "ㅂㅅ": "ㅄ",
}
_FIRST_FINAL = {joined: pair[0] for pair, joined in _JOINED_FINALS.items()}


@dataclass
class _Typing:
    """장소 하나를 치는 동안의 결과. ranks 는 입력 상태마다 (검색창 글자, 순위)이고 순위는 결과에 없으면 None 이다."""

    name: str
    ranks: list[tuple[str, int | None]]
    top_names: list[str]
    milliseconds: list[float]

    def find_first_visible(self) -> str | None:
        return next((typed for typed, rank in self.ranks if rank and rank <= _VISIBLE_RANK), None)

    def find_lost(self) -> list[str]:
        """3위 안에 나온 뒤 다시 밀려난 입력 상태."""
        is_visible = [rank is not None and rank <= _VISIBLE_RANK for _, rank in self.ranks]
        first = is_visible.index(True) if True in is_visible else len(is_visible)
        return [self.ranks[i][0] for i in range(first, len(self.ranks)) if not is_visible[i]]


def _compose(initial: str, vowel: str, final: str = " ") -> str:
    offset = (_INITIALS.index(initial) * _VOWEL_COUNT + _VOWELS.index(vowel)) * _FINAL_COUNT + _FINALS.index(final)
    return chr(_FIRST_SYLLABLE + offset)


def _decompose(letter: str) -> tuple[str, str, str] | None:
    offset = ord(letter) - _FIRST_SYLLABLE
    if not 0 <= offset < len(_INITIALS) * _VOWEL_COUNT * _FINAL_COUNT:
        return None
    vowel_offset, final = divmod(offset, _FINAL_COUNT)
    initial, vowel = divmod(vowel_offset, _VOWEL_COUNT)
    return _INITIALS[initial], _VOWELS[vowel], _FINALS[final]


def _attach_initial(typed: str, initial: str) -> str:
    """앞 글자에 이어 첫소리를 누른 모습. 받침이 될 수 있으면 앞 글자에 붙는다."""
    previous = _decompose(typed[-1]) if typed else None
    if previous:
        joined = initial if previous[2] == " " else _JOINED_FINALS.get(previous[2] + initial, "")
        if joined and joined in _FINALS:
            return typed[:-1] + _compose(previous[0], previous[1], joined)
    return typed + initial


def list_typed_states(text: str) -> list[str]:
    """text 를 두벌식으로 치는 동안 검색창에 차례로 보이는 글자."""
    states = []
    for i, letter in enumerate(text):
        typed = text[:i]
        parts = _decompose(letter)
        if not parts:
            states.append(typed + letter)
            continue
        initial, vowel, final = parts
        states.append(_attach_initial(typed, initial))
        if vowel in _FIRST_VOWEL:
            states.append(typed + _compose(initial, _FIRST_VOWEL[vowel]))
        states.append(typed + _compose(initial, vowel))
        if final in _FIRST_FINAL:
            states.append(typed + _compose(initial, vowel, _FIRST_FINAL[final]))
        if final != " ":
            states.append(typed + letter)
    return states


def _search(base_url: str, token: str, query: str, near: str) -> tuple[list[str], float]:
    parameters = {"query": query}
    if near:
        parameters["latitude"], parameters["longitude"] = near.split(",")
    request = urllib.request.Request(
        f"{base_url}/places/search?{urllib.parse.urlencode(parameters)}", headers={"Authorization": f"Bearer {token}"}
    )
    started = time.perf_counter()
    with urllib.request.urlopen(request, timeout=15) as response:
        places = json.load(response)["places"]
    return [place["name"] for place in places], (time.perf_counter() - started) * 1000


def _type_place(arguments: argparse.Namespace, token: str, name: str, expected: str) -> _Typing:
    typing = _Typing(name, [], [], [])
    second_syllable = len(list_typed_states(name[:1]))
    for typed in list_typed_states(name)[second_syllable:]:
        names, milliseconds = _search(arguments.url, token, typed, arguments.near)
        matches = [i for i, found in enumerate(names, 1) if re.search(expected, "".join(found.split()))]
        typing.ranks.append((typed, matches[0] if matches else None))
        typing.top_names = names[:_VISIBLE_RANK]
        typing.milliseconds.append(milliseconds)
    return typing


def _report(typings: list[_Typing]) -> int:
    missing_count = pushed_count = 0
    for typing in typings:
        lost = typing.find_lost()
        final_rank = typing.ranks[-1][1]
        is_found = final_rank is not None and final_rank <= _VISIBLE_RANK
        missing_count += not is_found
        pushed_count += bool(lost)
        note = f"  밀려남: {', '.join(lost)}" if lost else ""
        if not is_found:
            note += f"  다 쳐도 {final_rank or '없음'}(위: {', '.join(typing.top_names)})"
        print(f"{typing.name}: {typing.find_first_visible() or '안 나옴'} 부터{note}")
    states = [rank for typing in typings for _, rank in typing.ranks]
    milliseconds = [value for typing in typings for value in typing.milliseconds]
    visible_count = sum(rank is not None and rank <= _VISIBLE_RANK for rank in states)
    print(
        f"\n장소 {len(typings)}곳 중 다 쳐도 안 나옴 {missing_count}곳, 치는 도중 밀려남 {pushed_count}곳."
        f" 입력 상태 {len(states)}개 중 1위 {states.count(1)}개,"
        f" {_VISIBLE_RANK}위 안 {visible_count}개({visible_count / len(states):.0%})."
        f" 응답 중앙값 {statistics.median(milliseconds):.0f}ms, 상위 5% {sorted(milliseconds)[-len(states) // 20]:.0f}ms"
    )
    return 1 if missing_count else 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--url", default="http://127.0.0.1:8082", help="서버 주소(기본은 개발 스택)")
    parser.add_argument("--cases", default=_CASES_PATH, help="name,expected(공백을 뺀 결과 이름의 정규식) CSV")
    parser.add_argument(
        "--near", default="37.5665,126.9780", help="사용자 위치 '위도,경도'. 빈 값이면 위치 없이 찾는다"
    )
    arguments = parser.parse_args()
    token = os.environ.get(_TOKEN_VARIABLE)
    if not token:
        print(f"환경 변수 {_TOKEN_VARIABLE} 에 토큰이 없다(backend/cmd/devtoken 으로 발급)", file=sys.stderr)
        return 2
    with open(arguments.cases, encoding="utf-8", newline="") as f:
        cases = [(row["name"], row["expected"]) for row in csv.DictReader(f)]
    with concurrent.futures.ThreadPoolExecutor(_WORKERS) as pool:
        typings = list(pool.map(lambda case: _type_place(arguments, token, *case), cases))
    return _report(typings)


if __name__ == "__main__":
    sys.exit(main())
