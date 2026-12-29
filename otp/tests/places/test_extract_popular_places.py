"""extract_popular_places 검증. 실행: cd otp && python -m pytest"""

from places import extract_popular_places


def test_count_mentions_name_repeated_in_one_shop_counts_once():
    shop_names = ["타임스퀘어문구타임스퀘어점", "오월의종타임스퀘어점", "타임스토어"]

    mentions = extract_popular_places.count_mentions(shop_names, {"타임스퀘어", "타임"})

    assert mentions == {"타임스퀘어": 2, "타임": 3}
