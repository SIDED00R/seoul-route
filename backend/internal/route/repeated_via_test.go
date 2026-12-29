package route

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// sameEndsNoRouteOTP 는 OTP 처럼 두 끝의 좌표나 역이 같은 구간에 경로 없음을 준다. 경유 탐색도 경로 없음이고, 나머지
// 구간은 요청 시각(없으면 14:00)부터 30분 걷는다.
func sameEndsNoRouteOTP() *fakeOTP {
	return &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		sameStop := request.OriginStop != "" && request.OriginStop == request.DestinationStop
		if len(request.Via) > 0 || sameStop || request.Origin == request.Destination {
			return nil, otp.ErrNoRoute
		}
		departure := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
		if request.Depart != nil {
			departure = *request.Depart
		}
		return []otp.Itinerary{itineraryBetween(departure.Format(time.RFC3339),
			departure.Add(30*time.Minute).Format(time.RFC3339), otp.Leg{Mode: "WALK"})}, nil
	}}
}

// legStay 는 leg 끝에서 머무는 경유지 번호와 시간이다. 가짜 OTP 가 구간마다 도보 하나를 주므로 목록의 길이가 탐색한 구간 수다.
type legStay struct {
	via     int
	seconds float64
}

// planRepeated 는 14:00 에 찾은 첫 여정의 출발 시각과 leg 마다의 체류다.
func planRepeated(t *testing.T, request PlanRequest) (start string, stays []legStay) {
	t.Helper()
	now := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
	planner := &Planner{OTP: sameEndsNoRouteOTP(), Now: func() time.Time { return now }}
	planner.SetStations([]otp.Station{seoulStation})
	itineraries, err := planner.Plan(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	for _, leg := range itineraries[0].Legs {
		stays = append(stays, legStay{leg.StayVia, leg.StaySeconds})
	}
	return itineraries[0].Start[11:16], stays
}

func withStay(point Point, minutes int) Point {
	point.StayMinutes = minutes
	return point
}

func TestPlanDropsRepeatedVia(t *testing.T) {
	station := Point{Latitude: 37.5547, Longitude: 126.9707, Name: "서울역"}
	sameStation := Point{Latitude: 37.5530, Longitude: 126.9726, Name: "서울역 4호선"}
	tests := []struct {
		name         string
		origin       Point
		via          []Point
		modes        []SegmentMode
		wantSegments int
	}{
		{"same_coordinates_as_origin_dropped", yeouido, []Point{yeouido}, nil, 1},
		{"same_station_as_origin_dropped", station, []Point{sameStation}, nil, 1},
		{"same_via_twice_dropped", yeouido, []Point{seoul, seoul}, nil, 2},
		{"same_as_destination_dropped", yeouido, []Point{seoul, gangnam}, nil, 2},
		{"return_to_origin_kept", yeouido, []Point{seoul, yeouido}, nil, 3},
		{"mode_of_dropped_segment_ignored", yeouido, []Point{seoul, seoul},
			[]SegmentMode{ModeWalk, ModeSubway, ModeWalk}, 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			start, stays := planRepeated(t,
				PlanRequest{Origin: test.origin, Destination: gangnam, Via: test.via, Modes: test.modes})
			if start != "14:00" || !reflect.DeepEqual(stays, make([]legStay, test.wantSegments)) {
				t.Errorf("start = %s, stays = %v; want 14:00, 체류 없는 구간 %d개", start, stays, test.wantSegments)
			}
		})
	}
}

func TestPlanKeepsStayOfRepeatedVia(t *testing.T) {
	tests := []struct {
		name      string
		via       []Point
		wantStart string
		wantStays []legStay
	}{
		{"stay_at_destination_dropped", []Point{withStay(gangnam, 30)}, "14:00", []legStay{{}}},
		{"stay_at_origin_departs_later", []Point{withStay(yeouido, 30)}, "14:30", []legStay{{}}},
		{"stays_at_same_via_added", []Point{withStay(seoul, 30), withStay(seoul, 20)}, "14:00", []legStay{{1, 3000}, {}}},
		{"via_after_dropped_one_keeps_number", []Point{yeouido, withStay(seoul, 10)}, "14:00", []legStay{{2, 600}, {}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			start, stays := planRepeated(t, PlanRequest{Origin: yeouido, Destination: gangnam, Via: test.via})
			if start != test.wantStart || !reflect.DeepEqual(stays, test.wantStays) {
				t.Errorf("start = %s, stays = %v; want %s, %v", start, stays, test.wantStart, test.wantStays)
			}
		})
	}
}

func TestPlanKeepsWalkLockedWithinStation(t *testing.T) {
	station := Point{Latitude: 37.5547, Longitude: 126.9707, Name: "서울역"}
	nearby := Point{Latitude: 37.5600, Longitude: 126.9720, Name: "서울역 맛집"}
	tests := []struct {
		name      string
		request   PlanRequest
		wantStays []legStay
	}{
		{"walk_from_origin_kept", PlanRequest{Origin: station, Destination: gangnam,
			Via: []Point{withStay(nearby, 30)}, Modes: []SegmentMode{ModeWalk, ModeAny}}, []legStay{{1, 1800}, {}}},
		{"walk_to_destination_kept", PlanRequest{Origin: yeouido, Destination: nearby,
			Via: []Point{station}, Modes: []SegmentMode{ModeAny, ModeWalk}}, []legStay{{}, {}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, stays := planRepeated(t, test.request); !reflect.DeepEqual(stays, test.wantStays) {
				t.Errorf("stays = %v, want %v", stays, test.wantStays)
			}
		})
	}
}

func TestPlanAllPointsSameReturnsNoRoute(t *testing.T) {
	planner := &Planner{OTP: sameEndsNoRouteOTP()}
	_, err := planner.Plan(context.Background(),
		PlanRequest{Origin: yeouido, Destination: yeouido, Via: []Point{withStay(yeouido, 30)}})
	if !errors.Is(err, otp.ErrNoRoute) {
		t.Errorf("err = %v, want ErrNoRoute", err)
	}
}
