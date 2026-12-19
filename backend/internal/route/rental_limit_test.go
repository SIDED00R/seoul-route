package route

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/gbfs"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// encodePolyline 은 Google encoded polyline(정밀도 1e-5) 부호기. crossing.DecodePolyline 의 역이다.
func encodePolyline(points [][2]float64) string {
	var encoded strings.Builder
	writeValue := func(value int) {
		shifted := value << 1
		if value < 0 {
			shifted = ^shifted
		}
		for shifted >= 0x20 {
			encoded.WriteByte(byte((0x20 | (shifted & 0x1f)) + 63))
			shifted >>= 5
		}
		encoded.WriteByte(byte(shifted + 63))
	}
	previousLatitude, previousLongitude := 0, 0
	for _, point := range points {
		latitude, longitude := int(math.Round(point[0]*1e5)), int(math.Round(point[1]*1e5))
		writeValue(latitude - previousLatitude)
		writeValue(longitude - previousLongitude)
		previousLatitude, previousLongitude = latitude, longitude
	}
	return encoded.String()
}

// eastLine 은 위도 37.5 에서 경도 126.90 → 127.10 으로 곧게 가는 경로선(0.01° 간격 21점)이다.
func eastLine() string {
	var points [][2]float64
	for i := 0; i <= 20; i++ {
		points = append(points, [2]float64{37.5, 126.90 + 0.01*float64(i)})
	}
	return encodePolyline(points)
}

// fakeBikes 는 따릉이 대여소 스냅샷을 주는 쪽(gbfs.Poller) 대역이다.
type fakeBikes struct {
	snapshot *gbfs.Snapshot
	stale    bool
}

func (f fakeBikes) Current() (*gbfs.Snapshot, bool) { return f.snapshot, f.stale }

var (
	kst       = time.FixedZone("KST", 9*3600)
	rentFrom  = Point{Latitude: 37.5, Longitude: 126.899}
	rentTo    = Point{Latitude: 37.5, Longitude: 127.101}
	stationS2 = gbfs.Station{ID: "S2", Name: "S2", Latitude: 37.5005, Longitude: 127.04} // 경로의 70% 지점
)

// splitBikes 는 경로선 30%·70%·90% 지점 옆(50m 남짓) 대여소다. 60분권 예산 55분 / 대여 70분 = 78.6% 안에서 가장 먼
// 곳은 70%(S2)다.
func splitBikes() fakeBikes {
	return fakeBikes{snapshot: &gbfs.Snapshot{Stations: []gbfs.Station{
		{ID: "S1", Name: "S1", Latitude: 37.5005, Longitude: 126.96},
		stationS2,
		{ID: "S3", Name: "S3", Latitude: 37.5005, Longitude: 127.08},
	}}}
}

// bikeTrip 은 start 에 걷기 시작해 5분 뒤 대여, rideMinutes 동안 타고 반납 뒤 3분 걷는 여정이다.
func bikeTrip(start time.Time, rideMinutes int, polyline string) otp.Itinerary {
	pick := start.Add(5 * time.Minute)
	drop := pick.Add(time.Duration(rideMinutes) * time.Minute)
	end := drop.Add(3 * time.Minute)
	format := func(moment time.Time) string { return moment.Format(time.RFC3339) }
	return itineraryBetween(format(start), format(end),
		otp.Leg{Mode: "WALK", DurationSeconds: 300, Start: format(start), End: format(pick)},
		otp.Leg{Mode: "BICYCLE", RentedBike: true, DurationSeconds: float64(rideMinutes * 60), Polyline: polyline,
			Start: format(pick), End: format(drop), FromName: "A", ToName: "B"},
		otp.Leg{Mode: "WALK", DurationSeconds: 180, Start: format(drop), End: format(end)})
}

func isBikeOnly(request otp.Request) bool {
	return request.Modes.Only && len(request.Modes.Direct) > 0 && request.Modes.Direct[0] == "BICYCLE_RENTAL"
}

// splitOTP 는 전체 수단 탐색에 rideMinutes 동안 따릉이만 타는 14:00 출발 후보 하나를 돌려주고, 지하철만·버스만 탐색은
// 경로 없음이다. 따릉이로 다시 찾으면 대여소 S2 까지 45분, S2 부터 요청 시각에 25분 대여다.
func splitOTP(rideMinutes int) *fakeOTP {
	start := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
	atS2 := otp.Coordinate{Latitude: stationS2.Latitude, Longitude: stationS2.Longitude}
	return &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		switch {
		case isBikeOnly(request) && request.Destination == atS2:
			return []otp.Itinerary{bikeTrip(start, 45, "")}, nil
		case isBikeOnly(request) && request.Origin == atS2:
			return []otp.Itinerary{bikeTrip(*request.Depart, 25, "")}, nil
		case request.Modes.TransitOnly:
			return nil, otp.ErrNoRoute
		}
		return []otp.Itinerary{bikeTrip(start, rideMinutes, eastLine())}, nil
	}}
}

func TestSplitRental(t *testing.T) {
	t.Run("over_limit_rental_split_at_farthest_station_in_time", checkSplitRentalFarthestStationInTime)

	t.Run("head_over_limit_retries_earlier_station", checkSplitRentalHeadOverLimitRetriesEarlierStation)

	t.Run("no_station_before_limit_dropped", checkSplitRentalNoStationBeforeLimitDropped)
}

func checkSplitRentalFarthestStationInTime(t *testing.T) {
	// 1시간권: 70분 대여를 S2 에서 반납하고 다시 빌리는 45분 + 25분으로 바꾼다. 뒤쪽은 앞쪽 도착 14:53 에 출발한다.
	itineraries, err := (&Planner{OTP: splitOTP(70), Bikes: splitBikes()}).Plan(context.Background(),
		PlanRequest{Origin: rentFrom, Destination: rentTo, BikeLimitMinutes: 60})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %+v, err = %v, want 1", itineraries, err)
	}
	got := itineraries[0]
	if len(got.Legs) != 6 || got.Legs[1].DurationSeconds != 2700 || got.Legs[4].DurationSeconds != 1500 ||
		got.Transfers != 0 || got.End != "2026-09-14T15:26:00+09:00" {
		t.Errorf("itinerary = %+v, want rides 2700s and 1500s, 0 transfers, end 2026-09-14T15:26:00+09:00", got)
	}
}

func checkSplitRentalHeadOverLimitRetriesEarlierStation(t *testing.T) {
	// S2 까지 다시 찾은 대여가 60분으로 예산 55분을 넘으면 SplitSlackSeconds 더 앞에서 고른 대여소 M(55% 지점)으로 나눈다.
	middle := gbfs.Station{ID: "M", Name: "M", Latitude: 37.5005, Longitude: 127.01}
	bikes := fakeBikes{snapshot: &gbfs.Snapshot{Stations: []gbfs.Station{stationS2, middle}}}
	start := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		switch {
		case isBikeOnly(request) && request.Destination.Longitude == stationS2.Longitude:
			return []otp.Itinerary{bikeTrip(start, 60, "")}, nil
		case isBikeOnly(request) && request.Destination.Longitude == middle.Longitude:
			return []otp.Itinerary{bikeTrip(start, 40, "")}, nil
		case isBikeOnly(request) && request.Origin.Longitude == middle.Longitude:
			return []otp.Itinerary{bikeTrip(*request.Depart, 30, "")}, nil
		case request.Modes.TransitOnly:
			return nil, otp.ErrNoRoute
		}
		return []otp.Itinerary{bikeTrip(start, 70, eastLine())}, nil
	}}
	itineraries, err := (&Planner{OTP: fake, Bikes: bikes}).Plan(context.Background(),
		PlanRequest{Origin: rentFrom, Destination: rentTo, BikeLimitMinutes: 60})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %+v, err = %v, want 1", itineraries, err)
	}
	if legs := itineraries[0].Legs; len(legs) != 6 || legs[1].DurationSeconds != 2400 || legs[4].DurationSeconds != 1800 {
		t.Errorf("legs = %+v, want rides 2400s and 1800s", legs)
	}
}

func checkSplitRentalNoStationBeforeLimitDropped(t *testing.T) {
	far := fakeBikes{snapshot: &gbfs.Snapshot{Stations: []gbfs.Station{{ID: "S3", Latitude: 37.5005, Longitude: 127.08}}}}
	_, err := (&Planner{OTP: splitOTP(70), Bikes: far}).Plan(context.Background(),
		PlanRequest{Origin: rentFrom, Destination: rentTo, BikeLimitMinutes: 60})
	if !errors.Is(err, otp.ErrNoRoute) {
		t.Errorf("err = %v, want ErrNoRoute", err)
	}
}

func TestFitRentals(t *testing.T) {
	cases := []struct {
		name             string
		bikeLimitMinutes int
	}{
		{"no_limit_keeps_long_rental", 0},
		{"two_hour_ticket_keeps_seventy_minute_rental", 120},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) { checkFitRentalsKeepsLongRental(t, testCase.bikeLimitMinutes) })
	}

	t.Run("transit_mixed_over_limit_dropped", checkFitRentalsTransitMixedOverLimitDropped)

	t.Run("bike_locked_segment_over_limit_split", checkFitRentalsBikeLockedSegmentOverLimitSplit)
}

func checkFitRentalsKeepsLongRental(t *testing.T, bikeLimitMinutes int) {
	itineraries, err := (&Planner{OTP: splitOTP(70), Bikes: splitBikes()}).Plan(context.Background(),
		PlanRequest{Origin: rentFrom, Destination: rentTo, BikeLimitMinutes: bikeLimitMinutes})
	if err != nil || len(itineraries) != 1 || len(itineraries[0].Legs) != 3 ||
		itineraries[0].Legs[1].DurationSeconds != 4200 {
		t.Errorf("itineraries = %+v, err = %v, want the 4200s ride unchanged", itineraries, err)
	}
}

func checkFitRentalsTransitMixedOverLimitDropped(t *testing.T) {
	start := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.Modes.TransitOnly {
			return nil, otp.ErrNoRoute
		}
		mixed := bikeTrip(start, 70, eastLine())
		mixed.Legs = append(mixed.Legs, otp.Leg{Mode: "SUBWAY", Route: "2호선", TransitLeg: true})
		return []otp.Itinerary{mixed, bikeTrip(start, 30, "")}, nil
	}}
	itineraries, err := (&Planner{OTP: fake, Bikes: splitBikes()}).Plan(context.Background(),
		PlanRequest{Origin: rentFrom, Destination: rentTo, BikeLimitMinutes: 60})
	if err != nil || len(itineraries) != 1 || itineraries[0].Legs[1].DurationSeconds != 1800 {
		t.Errorf("itineraries = %+v, err = %v, want only the 1800s rental", itineraries, err)
	}
}

func checkFitRentalsBikeLockedSegmentOverLimitSplit(t *testing.T) {
	itineraries, err := (&Planner{OTP: splitOTP(70), Bikes: splitBikes()}).Plan(context.Background(),
		PlanRequest{Origin: rentFrom, Destination: rentTo, Modes: []SegmentMode{ModeBike}, BikeLimitMinutes: 60})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %+v, err = %v, want 1", itineraries, err)
	}
	if legs := itineraries[0].Legs; len(legs) != 6 || legs[1].DurationSeconds != 2700 || legs[4].DurationSeconds != 1500 {
		t.Errorf("legs = %+v, want rides 2700s and 1500s", legs)
	}
}

func TestLegRentalSeconds(t *testing.T) {
	t.Run("crossing_waits_push_rental_over_limit", func(t *testing.T) {
		// 대여 54분은 예산 55분 안이지만 경로선의 신호 횡단보도 5곳 × 38초를 더하면 넘는다. 나눌 대여소가 없어 빠진다.
		index := crossing.New([]crossing.Point{{Latitude: 37.5, Longitude: 126.95}, {Latitude: 37.5, Longitude: 126.96},
			{Latitude: 37.5, Longitude: 126.97}, {Latitude: 37.5, Longitude: 126.98}, {Latitude: 37.5, Longitude: 126.99}})
		start := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
		fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
			if request.Modes.TransitOnly {
				return nil, otp.ErrNoRoute
			}
			return []otp.Itinerary{bikeTrip(start, 54, eastLine())}, nil
		}}
		planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
		_, err := planner.Plan(context.Background(), PlanRequest{Origin: rentFrom, Destination: rentTo, BikeLimitMinutes: 60})
		if !errors.Is(err, otp.ErrNoRoute) {
			t.Errorf("err = %v, want ErrNoRoute", err)
		}
	})
}

func TestDropLongRentals(t *testing.T) {
	t.Run("arrive_by_over_limit_dropped_without_split", func(t *testing.T) {
		// 나누기는 출발 시각에서 앞으로 다시 찾으므로 도착 시각 요청에서는 하지 않는다.
		arrive := time.Date(2026, 9, 14, 16, 0, 0, 0, kst)
		planner := &Planner{OTP: splitOTP(70), Bikes: splitBikes(),
			Now: func() time.Time { return time.Date(2026, 9, 14, 13, 0, 0, 0, kst) }}
		_, err := planner.Plan(context.Background(),
			PlanRequest{Origin: rentFrom, Destination: rentTo, BikeLimitMinutes: 60, Arrive: &arrive})
		if !errors.Is(err, otp.ErrNoRoute) {
			t.Errorf("err = %v, want ErrNoRoute", err)
		}
	})
}
