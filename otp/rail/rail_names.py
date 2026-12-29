"""자료마다 다르게 적힌 역 이름을 맞춘다."""


def normalize_station(name: str) -> str:
    """괄호와 끝의 "역" 을 떼어 이름을 비교용으로 맞춘다("교대(법원.검찰청)" → "교대", "서울역" → "서울")."""
    name = name.split("(")[0].strip()
    return name[:-1] if len(name) > 2 and name.endswith("역") else name
