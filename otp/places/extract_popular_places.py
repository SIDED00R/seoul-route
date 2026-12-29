"""seoul.osm.pbf 에서 목적지가 될 만한 장소 이름을 뽑고 인지도 점수를 붙여 popular-places.csv 로 저장한다.

백엔드가 입력 중인 검색어("타임스")를 장소 이름("타임스퀘어")으로 완성할 때 쓴다. 상호나 지점명에 그 이름을 쓰는
가게가 많을수록("오월의종 타임스퀘어점") 잘 알려진 곳으로 본다. fetch_shop_places.py 로 상가 목록을 먼저 받아 둔다.
"""

import argparse
import csv
import os
import re
import sys
from collections import Counter
from collections.abc import Container, Iterable

import osmium

_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_OSM_PATH = os.path.join(_DATA_DIRECTORY, "seoul.osm.pbf")
_SHOPS_PATH = os.path.join(_DATA_DIRECTORY, "shop-places-seoul.csv")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "popular-places.csv")
_DESTINATION_VALUES = {
    "tourism": {"attraction", "museum", "gallery", "theme_park", "zoo", "aquarium", "viewpoint"},
    "shop": {"mall", "department_store"},
    "leisure": {"park", "stadium", "garden"},
    "amenity": {
        "university",
        "college",
        "hospital",
        "theatre",
        "marketplace",
        "library",
        "townhall",
        "bus_station",
        "arts_centre",
        "exhibition_centre",
        "conference_centre",
        "events_venue",
    },
    "railway": {"station"},
    "aeroway": {"aerodrome", "terminal"},
    "man_made": {"tower"},
    "place": {"neighbourhood", "quarter", "suburb", "locality", "square"},
    "natural": {"peak", "water"},
    "building": {"retail", "commercial"},
}
# 위키데이터 항목이 있어도 걸어가서 도착하는 장소가 아닌 것.
_EXCLUDED_KEYS = ("highway", "boundary", "waterway", "route", "bridge", "tunnel")
_NAME_KEYS = ("name", "name:ko", "alt_name", "short_name")
_MINIMUM_NAME_LENGTH = 2
_MAXIMUM_NAME_LENGTH = 20
_WIKI_KEYS = ("wikidata", "wikipedia", "wikimedia_commons")
# 위키에 오른 장소는 상호에 이름을 쓰는 가게가 적어도 알려진 곳이다(국립중앙박물관). 측정 없이 정한 값이다.
_WIKI_SCORE = 100
# 이름을 쓰는 가게가 하나뿐이면 대개 그 장소 자신이다.
_MINIMUM_SCORE = 2
# 이름이 일반 명사인 장소. 다른 상호에 든 같은 말("부동산")까지 세어져 점수가 크게 나온다.
_COMMON_NOUNS = {
    "광장",
    "나무",
    "놀이터",
    "동산",
    "마당",
    "매점",
    "본관",
    "빌딩",
    "상가",
    "정원",
    "체육관",
}
# 숫자뿐인 이름과 건물 동 번호("2동").
_NUMBER_NAME = re.compile(r"\d+동?")


def _to_key(name: str) -> str:
    """이름을 비교용으로 바꾼다. 공백과 대소문자를 무시한다."""
    return "".join(name.split()).lower()


def _is_in_wiki(tags: osmium.osm.TagList) -> bool:
    return any(key in tags for key in _WIKI_KEYS)


def _is_destination(tags: osmium.osm.TagList) -> bool:
    if any(key in tags for key in _EXCLUDED_KEYS) or tags.get("man_made") in ("bridge", "tunnel"):
        return False
    if "historic" in tags or _is_in_wiki(tags):
        return True
    return any(tags.get(key) in values for key, values in _DESTINATION_VALUES.items())


def _read_names(tags: osmium.osm.TagList) -> set[str]:
    """장소를 부르는 이름들. 괄호 안 설명은 떼고, 역은 '역'을 붙인다. 가게 지점 이름은 뺀다."""
    names = set()
    for key in _NAME_KEYS:
        for text in tags.get(key, "").split(";"):
            name = re.sub(r"\s*\(.*?\)", "", text).strip()
            if tags.get("railway") == "station" and name and not name.endswith("역"):
                name += "역"
            is_branch = name.endswith("점") and " " in name
            if _MINIMUM_NAME_LENGTH <= len(_to_key(name)) <= _MAXIMUM_NAME_LENGTH and not is_branch:
                names.add(name)
    return names


def _find_places(path: str, generic_names: set[str]) -> dict[str, tuple[str, bool]]:
    """OSM 의 장소를 비교용 이름별 (이름, 위키 항목 유무)로 모은다. generic_names 와 숫자뿐인 이름은 뺀다."""
    places = {}
    for entity in osmium.FileProcessor(path).with_filter(osmium.filter.KeyFilter("name")):
        if not _is_destination(entity.tags):
            continue
        for name in sorted(_read_names(entity.tags)):
            key = _to_key(name)
            if key in generic_names or _NUMBER_NAME.fullmatch(key):
                continue
            first_name, is_in_wiki = places.get(key, (name, False))
            places[key] = (first_name, is_in_wiki or _is_in_wiki(entity.tags))
    return places


def count_mentions(shop_names: Iterable[str], keys: Container[str]) -> Counter[str]:
    """keys 의 이름마다 그 이름이 들어간 가게 수를 센다. 한 가게는 한 번만 센다."""
    mentions = Counter()
    for shop_name in shop_names:
        found = set()
        for start in range(len(shop_name)):
            for end in range(start + _MINIMUM_NAME_LENGTH, min(start + _MAXIMUM_NAME_LENGTH, len(shop_name)) + 1):
                if shop_name[start:end] in keys:
                    found.add(shop_name[start:end])
        mentions.update(found)
    return mentions


def _read_shops(path: str) -> tuple[list[str], set[str]]:
    """가게마다 비교용 이름(상호와 지점명)과, 업종 이름의 집합("한의원")."""
    names, categories = [], set()
    with open(path, encoding="utf-8", newline="") as f:
        for row in csv.DictReader(f):
            names.append(_to_key(row["name"] + row["branch"]))
            categories.add(_to_key(row["category"]))
    return names, categories


def main() -> int:
    argparse.ArgumentParser(description=__doc__.splitlines()[0]).parse_args()
    for path in (_OSM_PATH, _SHOPS_PATH):
        if not os.path.exists(path):
            print(f"입력 없음: {path}", file=sys.stderr)
            return 1
    shop_names, categories = _read_shops(_SHOPS_PATH)
    places = _find_places(_OSM_PATH, categories | _COMMON_NOUNS)
    mentions = count_mentions(shop_names, places.keys())
    scored = [(name, mentions[key] + (_WIKI_SCORE if is_in_wiki else 0)) for key, (name, is_in_wiki) in places.items()]
    rows = sorted((row for row in scored if row[1] >= _MINIMUM_SCORE), key=lambda row: (-row[1], row[0]))
    with open(_OUTPUT_PATH, "w", encoding="utf-8", newline="") as f:
        writer = csv.writer(f)
        writer.writerow(["name", "score"])
        writer.writerows(rows)
    print(f"장소 {len(rows)}곳 → {_OUTPUT_PATH}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
