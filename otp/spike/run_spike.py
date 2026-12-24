"""OTP 2.10 planConnection 스파이크. 로컬 OTP(8080)에 케이스별 질의를 보내고 leg 요약을 출력한다.

실행: python otp/spike/run_spike.py [케이스명 ...]   (인자 없으면 전부)
전제: OTP 서빙 중. 따릉이 fixture 로 돌리려면 otp/router-config.json 의 GBFS url 을 그 위 주석대로 바꾼다.
"""

import json
import os
import sys
import urllib.request

_OTP = "http://localhost:8080/otp/gtfs/v1"
# 출발시각. 환경변수 SPIKE_DEPART=now 면 dateTime 을 생략해 "지금 출발"로 보낸다.
# OTP GTFS GraphQL API 는 지금 출발일 때만 대여소 실시간 잔여대수를 라우팅에 쓴다
# (RouteRequestMapper.setRentalAvailabilityPreferences: useAvailabilityInformation = isTripPlannedForNow).
_DEPART = os.environ.get("SPIKE_DEPART", "2026-09-14T14:00:00+09:00")

_SEOUL_STATION = {"latitude": 37.5547, "longitude": 126.9707}
_YONGSAN = {"latitude": 37.5299, "longitude": 126.9648}
_YEOUIDO = {"latitude": 37.5216, "longitude": 126.9243}
_GANGNAM = {"latitude": 37.4979, "longitude": 127.0276}
_SINNONHYEON = {"latitude": 37.5045, "longitude": 127.0250}

_WALK_ONLY = {"directOnly": True, "direct": ["WALK"]}
# BICYCLE_RENTAL 은 같은 요청에 WALK 가 함께 있어야 한다(단독 지정은 OTP 2.10 BadRequestError 실측).
_RENTAL_DIRECT = {"directOnly": True, "direct": ["BICYCLE_RENTAL", "WALK"]}
_VIA_YEOUIDO = [{"visit": {"coordinate": _YEOUIDO, "label": "여의도", "minimumWaitTime": "PT0S"}}]
_SLOW_WALKER = {"street": {"walk": {"speed": 0.6, "reluctance": 8.0}}}

_QUERY = """
query Plan($origin: PlanLabeledLocationInput!, $destination: PlanLabeledLocationInput!,
           $via: [PlanViaLocationInput!], $modes: PlanModesInput, $preferences: PlanPreferencesInput,
           $dateTime: PlanDateTimeInput, $first: Int) {
  planConnection(origin: $origin, destination: $destination, via: $via, modes: $modes,
                 preferences: $preferences, dateTime: $dateTime, first: $first) {
    routingErrors { code description }
    edges { node {
      start end duration numberOfTransfers walkDistance generalizedCost
      legs { mode duration distance rentedBike transitLeg
             from { name } to { name } route { shortName } }
    } }
  }
}
"""


def _make_location(coordinate: dict[str, float], label: str | None = None) -> dict:
    return {"label": label, "location": {"coordinate": coordinate}}


def _make_case(
    name: str,
    origin: dict[str, float],
    destination: dict[str, float],
    via: list[dict] | None = None,
    modes: dict | None = None,
    preferences: dict | None = None,
    first: int = 5,
) -> tuple[str, dict]:
    return name, {
        "origin": _make_location(origin),
        "destination": _make_location(destination),
        "via": via,
        "modes": modes,
        "preferences": preferences,
        "first": first,
        "dateTime": None if _DEPART == "now" else {"earliestDeparture": _DEPART},
    }


def _make_walk_speed(speed: float) -> dict:
    return {"street": {"walk": {"speed": speed}}}


def _make_transit_modes(access: list[str], egress: list[str]) -> dict:
    return {"direct": ["WALK"], "transit": {"access": access, "egress": egress, "transfer": ["WALK"]}}


_CASES = dict(
    [
        _make_case("walk_only", _SEOUL_STATION, _YONGSAN, modes=_WALK_ONLY),
        _make_case("walk_speed_1.0", _SEOUL_STATION, _YONGSAN, modes=_WALK_ONLY, preferences=_make_walk_speed(1.0)),
        _make_case("walk_speed_1.6", _SEOUL_STATION, _YONGSAN, modes=_WALK_ONLY, preferences=_make_walk_speed(1.6)),
        _make_case("rental_direct", _SEOUL_STATION, _YEOUIDO, modes=_RENTAL_DIRECT),
        _make_case(
            "rental_direct_bike_speed_2.5",
            _SEOUL_STATION,
            _YEOUIDO,
            modes=_RENTAL_DIRECT,
            preferences={"street": {"bicycle": {"speed": 2.5}}},
        ),
        _make_case("rental_from_empty_station", _SINNONHYEON, _GANGNAM, modes=_RENTAL_DIRECT),
        _make_case("via_yeouido_direct_only", _SEOUL_STATION, _GANGNAM, via=_VIA_YEOUIDO, modes=_RENTAL_DIRECT),
        # modes 를 생략하면 OTP 2.10 이 via 처리에서 NPE("modesArgs is null")를 낸다 — 항상 명시한다.
        _make_case(
            "via_yeouido_transit",
            _SEOUL_STATION,
            _GANGNAM,
            via=_VIA_YEOUIDO,
            modes=_make_transit_modes(["BICYCLE_RENTAL", "WALK"], ["WALK"]),
        ),
        # 아래 둘은 GTFS 가 그래프에 들어간 뒤에만 transit leg 가 나온다.
        _make_case(
            "transit_rental_access",
            _SEOUL_STATION,
            _GANGNAM,
            modes=_make_transit_modes(["BICYCLE_RENTAL", "WALK"], ["WALK"]),
        ),
        _make_case(
            "transit_rental_egress",
            _SEOUL_STATION,
            _GANGNAM,
            modes=_make_transit_modes(["WALK"], ["BICYCLE_RENTAL", "WALK"]),
        ),
        # 아래 둘은 WALK 를 빼고 요청하므로 BadRequest 가 정상 결과다.
        _make_case(
            "transit_rental_access_only",
            _SEOUL_STATION,
            _GANGNAM,
            modes={
                "transitOnly": True,
                "transit": {"access": ["BICYCLE_RENTAL"], "egress": ["WALK"], "transfer": ["WALK"]},
            },
        ),
        _make_case(
            "transit_rental_egress_only",
            _SEOUL_STATION,
            _GANGNAM,
            modes={
                "transitOnly": True,
                "transit": {"access": ["WALK"], "egress": ["BICYCLE_RENTAL"], "transfer": ["WALK"]},
            },
        ),
        # 아래 셋은 걷기를 느리고 부담스럽게 줘서 대중교통+따릉이 결합 leg 가 생성되는지 본다.
        _make_case(
            "transit_rental_access_slow_walker",
            _SEOUL_STATION,
            _GANGNAM,
            modes=_make_transit_modes(["BICYCLE_RENTAL", "WALK"], ["WALK"]),
            preferences=_SLOW_WALKER,
            first=8,
        ),
        _make_case(
            "transit_rental_egress_slow_walker",
            _SEOUL_STATION,
            _GANGNAM,
            modes=_make_transit_modes(["WALK"], ["BICYCLE_RENTAL", "WALK"]),
            preferences=_SLOW_WALKER,
            first=8,
        ),
        _make_case(
            "transit_rental_both_slow_walker_yongsan",
            _YONGSAN,
            _GANGNAM,
            modes=_make_transit_modes(["BICYCLE_RENTAL", "WALK"], ["BICYCLE_RENTAL", "WALK"]),
            preferences=_SLOW_WALKER,
            first=8,
        ),
    ]
)


def _run(name: str, variables: dict) -> None:
    body = json.dumps({"query": _QUERY, "variables": variables}).encode()
    request = urllib.request.Request(_OTP, data=body, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(request, timeout=120) as response:
        data = json.load(response)
    print(f"\n### {name}")
    if "errors" in data:
        print("GraphQL errors:", json.dumps(data["errors"], ensure_ascii=False)[:800])
        return
    plan_connection = data["data"]["planConnection"]
    if plan_connection["routingErrors"]:
        print("routingErrors:", plan_connection["routingErrors"])
    for i, edge in enumerate(plan_connection["edges"], 1):
        itinerary = edge["node"]
        legs = " → ".join(
            f"{leg['mode']}{'(rent)' if leg.get('rentedBike') else ''}"
            f"{'[' + (leg['route'] or {}).get('shortName', '') + ']' if leg.get('transitLeg') else ''}"
            f" {leg['duration'] / 60:.1f}m/{leg['distance'] / 1000:.2f}km"
            f"{' ' + leg['from']['name'] + '→' + leg['to']['name'] if leg.get('rentedBike') else ''}"
            for leg in itinerary["legs"]
        )
        print(
            f"{i}. 총 {itinerary['duration'] / 60:.1f}분  환승 {itinerary['numberOfTransfers']}  "
            f"도보 {itinerary['walkDistance']:.0f}m  cost {itinerary['generalizedCost']}"
        )
        print(f"   {legs}")


def main() -> None:
    names = sys.argv[1:] or list(_CASES)
    for name in names:
        _run(name, _CASES[name])


if __name__ == "__main__":
    main()
