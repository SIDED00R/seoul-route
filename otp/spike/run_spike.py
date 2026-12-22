"""OTP 2.10 planConnection 스파이크. 로컬 OTP(8080)에 케이스별 질의를 보내고 leg 요약을 출력한다.

실행: python otp/spike/run_spike.py [케이스명 ...]   (인자 없으면 전부)
전제: OTP 서빙 중, GBFS fixture 서버(8090) 기동 중.
"""

import json
import os
import sys
import urllib.request

OTP = "http://localhost:8080/otp/gtfs/v1"
# 출발시각. 환경변수 SPIKE_DEPART=now 면 dateTime 을 생략해 "지금 출발"로 보낸다.
# OTP GTFS GraphQL API 는 지금 출발일 때만 대여소 실시간 잔여대수를 라우팅에 쓴다
# (RouteRequestMapper.setRentalAvailabilityPreferences: useAvailabilityInformation = isTripPlannedForNow).
DEPART = os.environ.get("SPIKE_DEPART", "2026-09-14T14:00:00+09:00")

SEOUL_STATION = {"latitude": 37.5547, "longitude": 126.9707}
YONGSAN = {"latitude": 37.5299, "longitude": 126.9648}
YEOUIDO = {"latitude": 37.5216, "longitude": 126.9243}
GANGNAM = {"latitude": 37.4979, "longitude": 127.0276}
SINNONHYEON = {"latitude": 37.5045, "longitude": 127.0250}

QUERY = """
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


def make_location(coordinate: dict[str, float], label: str | None = None) -> dict:
    return {"label": label, "location": {"coordinate": coordinate}}


def make_case(
    name: str,
    origin: dict[str, float],
    destination: dict[str, float],
    via: list[dict] | None = None,
    modes: dict | None = None,
    preferences: dict | None = None,
    first: int = 5,
) -> tuple[str, dict]:
    return name, {
        "origin": make_location(origin),
        "destination": make_location(destination),
        "via": via,
        "modes": modes,
        "preferences": preferences,
        "first": first,
        "dateTime": None if DEPART == "now" else {"earliestDeparture": DEPART},
    }


def make_walk_speed(speed: float) -> dict:
    return {"street": {"walk": {"speed": speed}}}


WALK_ONLY = {"directOnly": True, "direct": ["WALK"]}
# BICYCLE_RENTAL 은 같은 요청에 WALK 가 함께 있어야 한다(단독 지정은 OTP 2.10 BadRequestError 실측).
RENTAL_DIRECT = {"directOnly": True, "direct": ["BICYCLE_RENTAL", "WALK"]}
VIA_YEOUIDO = [{"visit": {"coordinate": YEOUIDO, "label": "여의도", "minimumWaitTime": "PT0S"}}]


SLOW_WALKER = {"street": {"walk": {"speed": 0.6, "reluctance": 8.0}}}


def make_transit_modes(access: list[str], egress: list[str]) -> dict:
    return {"direct": ["WALK"], "transit": {"access": access, "egress": egress, "transfer": ["WALK"]}}


CASES = dict(
    [
        make_case("walk_only", SEOUL_STATION, YONGSAN, modes=WALK_ONLY),
        make_case("walk_speed_1.0", SEOUL_STATION, YONGSAN, modes=WALK_ONLY, preferences=make_walk_speed(1.0)),
        make_case("walk_speed_1.6", SEOUL_STATION, YONGSAN, modes=WALK_ONLY, preferences=make_walk_speed(1.6)),
        make_case("rental_direct", SEOUL_STATION, YEOUIDO, modes=RENTAL_DIRECT),
        make_case(
            "rental_direct_bike_speed_2.5",
            SEOUL_STATION,
            YEOUIDO,
            modes=RENTAL_DIRECT,
            preferences={"street": {"bicycle": {"speed": 2.5}}},
        ),
        make_case("rental_from_empty_station", SINNONHYEON, GANGNAM, modes=RENTAL_DIRECT),
        make_case("via_yeouido_direct_only", SEOUL_STATION, GANGNAM, via=VIA_YEOUIDO, modes=RENTAL_DIRECT),
        # modes 를 생략하면 OTP 2.10 이 via 처리에서 NPE("modesArgs is null")를 낸다 — 항상 명시한다.
        make_case(
            "via_yeouido_transit",
            SEOUL_STATION,
            GANGNAM,
            via=VIA_YEOUIDO,
            modes=make_transit_modes(["BICYCLE_RENTAL", "WALK"], ["WALK"]),
        ),
        # 아래 둘은 GTFS 가 그래프에 들어간 뒤에만 transit leg 가 나온다.
        make_case(
            "transit_rental_access",
            SEOUL_STATION,
            GANGNAM,
            modes=make_transit_modes(["BICYCLE_RENTAL", "WALK"], ["WALK"]),
        ),
        make_case(
            "transit_rental_egress",
            SEOUL_STATION,
            GANGNAM,
            modes=make_transit_modes(["WALK"], ["BICYCLE_RENTAL", "WALK"]),
        ),
        # 접근/이탈을 BICYCLE_RENTAL 단독으로 제한하면 BadRequest(WALK 동반 필수, 실측) — 아래 두 케이스의 정상 결과다.
        # 대신 걷기를 느리고 부담스럽게 줘서 대중교통+따릉이 결합 leg 가 생성되는지 본다.
        make_case(
            "transit_rental_access_only",
            SEOUL_STATION,
            GANGNAM,
            modes={
                "transitOnly": True,
                "transit": {"access": ["BICYCLE_RENTAL"], "egress": ["WALK"], "transfer": ["WALK"]},
            },
        ),
        make_case(
            "transit_rental_egress_only",
            SEOUL_STATION,
            GANGNAM,
            modes={
                "transitOnly": True,
                "transit": {"access": ["WALK"], "egress": ["BICYCLE_RENTAL"], "transfer": ["WALK"]},
            },
        ),
        make_case(
            "transit_rental_access_slow_walker",
            SEOUL_STATION,
            GANGNAM,
            modes=make_transit_modes(["BICYCLE_RENTAL", "WALK"], ["WALK"]),
            preferences=SLOW_WALKER,
            first=8,
        ),
        make_case(
            "transit_rental_egress_slow_walker",
            SEOUL_STATION,
            GANGNAM,
            modes=make_transit_modes(["WALK"], ["BICYCLE_RENTAL", "WALK"]),
            preferences=SLOW_WALKER,
            first=8,
        ),
        make_case(
            "transit_rental_both_slow_walker_yongsan",
            YONGSAN,
            GANGNAM,
            modes=make_transit_modes(["BICYCLE_RENTAL", "WALK"], ["BICYCLE_RENTAL", "WALK"]),
            preferences=SLOW_WALKER,
            first=8,
        ),
    ]
)


def run(name: str, variables: dict) -> None:
    body = json.dumps({"query": QUERY, "variables": variables}).encode()
    request = urllib.request.Request(OTP, data=body, headers={"Content-Type": "application/json"})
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
    names = sys.argv[1:] or list(CASES)
    for name in names:
        run(name, CASES[name])


if __name__ == "__main__":
    main()
