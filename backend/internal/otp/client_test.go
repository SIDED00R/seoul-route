package otp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

// planVariables 는 Plan 이 OTP 에 보낸 GraphQL 변수다. 가짜 OTP 는 경로 없음으로 답한다.
func planVariables(t *testing.T, request Request) map[string]any {
	t.Helper()
	var got map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		json.Unmarshal(body, &got)
		w.Write([]byte(`{"data":{"planConnection":{"routingErrors":[],"edges":[]}}}`))
	}))
	defer upstream.Close()
	client := &Client{URL: upstream.URL, HTTP: upstream.Client()}
	if _, err := client.Plan(context.Background(), request); err != ErrNoRoute {
		t.Fatalf("빈 edges 는 ErrNoRoute 여야: %v", err)
	}
	variables, ok := got["variables"].(map[string]any)
	if !ok {
		t.Fatalf("요청 본문에 variables 가 없다: %v", got)
	}
	return variables
}

// planItinerary 는 가짜 OTP 가 node(planConnection edge 의 node JSON) 하나를 돌려줄 때 Plan 이 만든 itinerary 다.
func planItinerary(t *testing.T, node string) Itinerary {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		w.Write([]byte(`{"data":{"planConnection":{"routingErrors":[],"edges":[{"node":` + node + `}]}}}`))
	}))
	defer upstream.Close()
	itineraries, err := (&Client{URL: upstream.URL, HTTP: upstream.Client()}).Plan(context.Background(), Request{})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("Plan = %v, %v; want one itinerary", itineraries, err)
	}
	return itineraries[0]
}

func TestPlan(t *testing.T) {
	t.Run("bike_speed_only_sends_bicycle_prefs_without_walk", checkPlanBikeSpeedOnlySendsBicyclePreferencesWithoutWalk)
	t.Run("walk_speed_only_sends_walk_speed_and_bicycle_prefs_without_speed",
		checkPlanWalkSpeedOnlySendsWalkSpeedAndBicyclePreferencesWithoutSpeed)

	// 역 ID 가 있으면 출발·도착·경유 모두 좌표 대신 stopLocation 으로 나가야 한다.
	stops := planVariables(t, Request{
		Origin: Coordinate{37.55, 126.97}, Destination: Coordinate{37.49, 127.02}, OriginStop: "seoul:ST_서울",
		Via: []Coordinate{{37.52, 126.92}, {37.50, 127.00}}, ViaStops: []string{"seoul:ST_여의도", ""},
		Modes: Modes{Direct: []string{"WALK"}, Only: true}, First: 3,
	})
	t.Run("origin_stop_sent_as_stop_location", func(t *testing.T) { checkPlanOriginStopSentAsStopLocation(t, stops) })
	t.Run("via_stop_ids_replace_coordinates_per_entry", func(t *testing.T) {
		checkPlanViaStopIDsReplaceCoordinatesPerEntry(t, stops)
	})

	// 도착 시각이 있으면 latestArrival 로, 출발 시각만 있으면 earliestDeparture 로 보낸다. 둘 다 없으면 dateTime 을 뺀다.
	at := time.Date(2026, 10, 5, 9, 0, 0, 0, time.FixedZone("KST", 9*3600))
	dateTimes := []struct {
		name           string
		depart, arrive *time.Time
		want           any
	}{
		{"arrive_sent_as_latest_arrival", nil, &at, map[string]any{"latestArrival": "2026-10-05T09:00:00+09:00"}},
		{"depart_sent_as_earliest_departure", &at, nil,
			map[string]any{"earliestDeparture": "2026-10-05T09:00:00+09:00"}},
		{"no_time_omits_date_time", nil, nil, nil},
	}
	for _, testCase := range dateTimes {
		t.Run(testCase.name, func(t *testing.T) {
			variables := planVariables(t, Request{Origin: Coordinate{37.55, 126.97}, Destination: Coordinate{37.49, 127.02},
				Depart: testCase.depart, Arrive: testCase.arrive})
			if !reflect.DeepEqual(variables["dateTime"], testCase.want) {
				t.Errorf("dateTime = %v, want %v", variables["dateTime"], testCase.want)
			}
		})
	}
}

// 자전거 최적화 기준과 끌기 비용은 요청마다 나가야 한다. OTP 기본값(SAFE_STREETS·끌기 5.0)이면 자전거길을
// 우대하고 끌어야 지나가는 구간을 피해 크게 돌아간다.
func checkPlanBikeSpeedOnlySendsBicyclePreferencesWithoutWalk(t *testing.T) {
	variables := planVariables(t, Request{
		Origin: Coordinate{37.55, 126.97}, Destination: Coordinate{37.49, 127.02},
		Modes: Modes{Direct: []string{"BICYCLE_RENTAL", "WALK"}, Only: true}, BikeSpeedMetersPerSecond: 4.2, First: 3,
	})
	want := map[string]any{"street": map[string]any{"bicycle": map[string]any{
		"optimization": map[string]any{"type": "SHORTEST_DURATION"},
		"walk":         map[string]any{"cost": map[string]any{"reluctance": 2.0}},
		"speed":        4.2,
	}}}
	if !reflect.DeepEqual(variables["preferences"], want) {
		t.Fatalf("preferences = %v, want %v", variables["preferences"], want)
	}
}

// 속도를 안 주면 그 항목만 빠지고 최적화 기준·끌기 비용은 그대로 나간다(OTP 기본 속도를 쓰는 경로).
func checkPlanWalkSpeedOnlySendsWalkSpeedAndBicyclePreferencesWithoutSpeed(t *testing.T) {
	variables := planVariables(t, Request{
		Origin: Coordinate{37.55, 126.97}, Destination: Coordinate{37.49, 127.02},
		Modes: Modes{Direct: []string{"WALK"}, Only: true}, WalkSpeedMetersPerSecond: 1.3, First: 3,
	})
	want := map[string]any{"street": map[string]any{
		"bicycle": map[string]any{
			"optimization": map[string]any{"type": "SHORTEST_DURATION"},
			"walk":         map[string]any{"cost": map[string]any{"reluctance": 2.0}},
		},
		"walk": map[string]any{"speed": 1.3},
	}}
	if !reflect.DeepEqual(variables["preferences"], want) {
		t.Fatalf("preferences = %v, want %v", variables["preferences"], want)
	}
}

func checkPlanOriginStopSentAsStopLocation(t *testing.T, stops map[string]any) {
	want := map[string]any{"location": map[string]any{"stopLocation": map[string]any{"stopLocationId": "seoul:ST_서울"}}}
	if !reflect.DeepEqual(stops["origin"], want) {
		t.Fatalf("origin = %v, want %v", stops["origin"], want)
	}
}

func checkPlanViaStopIDsReplaceCoordinatesPerEntry(t *testing.T, stops map[string]any) {
	want := []any{
		map[string]any{"visit": map[string]any{"stopLocationIds": []any{"seoul:ST_여의도"}, "minimumWaitTime": "PT0S"}},
		map[string]any{"visit": map[string]any{"coordinate": map[string]any{"latitude": 37.50, "longitude": 127.00},
			"minimumWaitTime": "PT0S"}},
	}
	if !reflect.DeepEqual(stops["via"], want) {
		t.Fatalf("via = %v, want %v", stops["via"], want)
	}
}

func TestPlanError(t *testing.T) {
	cases := []struct {
		name, message string
		wantNoRoute   bool
	}{
		{"via_without_connection_is_no_route",
			"Exception while fetching data (/planConnection) : At least one connection must exist!", true},
		{"other_engine_error_stays_error", "Exception while fetching data (/planConnection) : timeout", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Write([]byte(`{"errors":[{"message":"` + testCase.message + `"}],"data":{"planConnection":null}}`))
			}))
			defer upstream.Close()
			_, err := (&Client{URL: upstream.URL, HTTP: upstream.Client()}).Plan(context.Background(), Request{})
			if err == nil || errors.Is(err, ErrNoRoute) != testCase.wantNoRoute {
				t.Errorf("err = %v, want ErrNoRoute %v", err, testCase.wantNoRoute)
			}
		})
	}
}

// OTP 는 좌표가 똑같은 경유지가 둘이면 요청 전체를 거절한다.
func TestPlanVia(t *testing.T) {
	t.Run("repeated_coordinate_moved_apart", func(t *testing.T) {
		mall, station := Coordinate{37.5118, 127.0592}, Coordinate{37.4979, 127.0276}
		variables := planVariables(t, Request{Via: []Coordinate{mall, station, mall, mall}})
		want := []any{
			map[string]any{"visit": map[string]any{"minimumWaitTime": "PT0S",
				"coordinate": map[string]any{"latitude": 37.5118, "longitude": 127.0592}}},
			map[string]any{"visit": map[string]any{"minimumWaitTime": "PT0S",
				"coordinate": map[string]any{"latitude": 37.4979, "longitude": 127.0276}}},
			map[string]any{"visit": map[string]any{"minimumWaitTime": "PT0S",
				"coordinate": map[string]any{"latitude": 37.511801, "longitude": 127.0592}}},
			map[string]any{"visit": map[string]any{"minimumWaitTime": "PT0S",
				"coordinate": map[string]any{"latitude": 37.511802, "longitude": 127.0592}}},
		}
		if !reflect.DeepEqual(variables["via"], want) {
			t.Fatalf("via = %v, want %v", variables["via"], want)
		}
	})
}
