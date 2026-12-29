package route

import (
	"context"
	"math"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 따릉이 대여 한도(PlanRequest.BikeLimitMinutes) 규칙은 docs/via-stay-bike-limit.md 에 있다.

const (
	// rentalMarginSeconds: 한도에서 뺄 여유. 반납·대여 조작과 예상 소요 오차를 흡수하는 초기 제품값,
	// 실제 대여 기록이 쌓이면 재보정한다.
	rentalMarginSeconds = 300.0
	// splitStationMeters: 반납할 대여소를 찾는 경로선으로부터의 거리.
	splitStationMeters = 200.0
	// maxRentalSplits: 한 구간에서 반납 후 재대여를 넣는 최대 횟수.
	maxRentalSplits = 3
	// splitSlackSeconds·splitTries: 반납 대여소는 원래 경로에서 rentalLimitSeconds 보다 splitSlackSeconds 앞에 닿는 곳에서
	// 고르고, 다시 탐색한 대여가 rentalLimitSeconds 를 넘으면 splitSlackSeconds 씩 더 앞에서 모두 splitTries 번까지 고른다.
	// 여유가 0 이면 다시 탐색한 대여가 이를 넘어 경로 없음이 된다(실측). 실제 대여 기록이 쌓이면 재보정한다.
	splitSlackSeconds = 300.0
	splitTries        = 3
)

func rentalLimitSeconds(request PlanRequest) float64 {
	return float64(request.BikeLimitMinutes)*60 - rentalMarginSeconds
}

// rentalRuns 는 이어진 따릉이 대여 leg 묶음마다 [첫 leg, 끝 leg] 인덱스.
func rentalRuns(legs []otp.Leg) [][2]int {
	var runs [][2]int
	for i := 0; i < len(legs); i++ {
		if !legs[i].RentedBike {
			continue
		}
		j := i
		for j+1 < len(legs) && legs[j+1].RentedBike {
			j++
		}
		runs = append(runs, [2]int{i, j})
		i = j
	}
	return runs
}

// legRentalSeconds 는 대여 leg 하나가 쓰는 대여 시간. 횡단보도 대기가 아직 더해지지 않았으면 기대 대기를 더해 센다.
func (p *Planner) legRentalSeconds(leg otp.Leg) float64 {
	seconds := leg.DurationSeconds
	if p.Crossings != nil && leg.CrossingWaitSeconds == 0 {
		seconds += float64(crossing.CountSignalized(p.Crossings.Find(leg.Polyline))) * p.CrossingSeconds
	}
	return seconds
}

// overLimit 은 대여 시간이 limitSeconds 를 넘는 첫 대여 묶음.
func (p *Planner) overLimit(legs []otp.Leg, limitSeconds float64) ([2]int, bool) {
	for _, run := range rentalRuns(legs) {
		seconds := 0.0
		for k := run[0]; k <= run[1]; k++ {
			seconds += p.legRentalSeconds(legs[k])
		}
		if seconds > limitSeconds {
			return run, true
		}
	}
	return [2]int{}, false
}

func hasTransit(itinerary otp.Itinerary) bool {
	for _, leg := range itinerary.Legs {
		if leg.TransitLeg {
			return true
		}
	}
	return false
}

// dropLongRentals 는 한도를 넘는 대여가 있는 후보를 뺀다.
func (p *Planner) dropLongRentals(request PlanRequest, itineraries []otp.Itinerary) []otp.Itinerary {
	if request.BikeLimitMinutes == 0 {
		return itineraries
	}
	limitSeconds := rentalLimitSeconds(request)
	var kept []otp.Itinerary
	for _, itinerary := range itineraries {
		if _, over := p.overLimit(itinerary.Legs, limitSeconds); !over {
			kept = append(kept, itinerary)
		}
	}
	return kept
}

// fitRentals 는 from→to 구간 후보에 대여 한도를 적용한다. depart 는 그 구간 탐색의 출발 시각(nil = 지금).
func (p *Planner) fitRentals(ctx context.Context, request PlanRequest, from, to Point, depart *time.Time,
	itineraries []otp.Itinerary) []otp.Itinerary {
	if request.BikeLimitMinutes == 0 {
		return itineraries
	}
	limitSeconds := rentalLimitSeconds(request)
	var kept []otp.Itinerary
	split := -1
	for i, itinerary := range itineraries {
		if _, over := p.overLimit(itinerary.Legs, limitSeconds); !over {
			kept = append(kept, itinerary)
			continue
		}
		if !hasTransit(itinerary) && (split < 0 || itinerary.End < itineraries[split].End) {
			split = i
		}
	}
	if split >= 0 {
		if itinerary, ok := p.splitRental(ctx, request, from, to, depart, itineraries[split], maxRentalSplits); ok {
			kept = append(kept, itinerary)
		}
	}
	return kept
}

// splitRental 은 itinerary 의 한도 초과 대여를 한도 안에 닿는 대여소에서 끊고, from→대여소·대여소→to 를 따릉이 수단으로
// 다시 탐색해 잇는다. 뒤쪽이 또 넘으면 splits 번까지 되풀이한다.
func (p *Planner) splitRental(ctx context.Context, request PlanRequest, from, to Point, depart *time.Time,
	itinerary otp.Itinerary, splits int) (otp.Itinerary, bool) {
	limitSeconds := rentalLimitSeconds(request)
	run, over := p.overLimit(itinerary.Legs, limitSeconds)
	if !over {
		return itinerary, true
	}
	if splits == 0 {
		return otp.Itinerary{}, false
	}
	var (
		stop Point
		head otp.Itinerary
		ok   bool
	)
	for try := 1; try <= splitTries && !ok; try++ {
		if stop, ok = p.splitStation(itinerary.Legs, run, limitSeconds-float64(try)*splitSlackSeconds); !ok {
			return otp.Itinerary{}, false
		}
		head, ok = p.fastestBike(ctx, request, from, stop, depart, limitSeconds)
	}
	if !ok {
		return otp.Itinerary{}, false
	}
	headEnd, err := time.Parse(time.RFC3339, head.End)
	if err != nil {
		return otp.Itinerary{}, false
	}
	tail, ok := p.fastestBike(ctx, request, stop, to, &headEnd, math.Inf(1))
	if !ok {
		return otp.Itinerary{}, false
	}
	if tail, ok = p.splitRental(ctx, request, stop, to, &headEnd, tail, splits-1); !ok {
		return otp.Itinerary{}, false
	}
	return joinItineraries(head, tail, stop.Name), true
}

// fastestBike 는 from→to 를 따릉이 수단으로 탐색해 대여가 limitSeconds 안인 후보 중 가장 일찍 도착하는 것.
func (p *Planner) fastestBike(ctx context.Context, request PlanRequest, from, to Point, depart *time.Time,
	limitSeconds float64) (otp.Itinerary, bool) {
	itineraries, err := p.OTP.Plan(ctx, otp.Request{
		Origin: otpCoordinate(from), Destination: otpCoordinate(to), Modes: modesFor(ModeBike),
		WalkSpeedMetersPerSecond: request.WalkSpeedMetersPerSecond,
		BikeSpeedMetersPerSecond: request.BikeSpeedMetersPerSecond, Depart: depart, First: defaultFirst,
	})
	if err != nil {
		return otp.Itinerary{}, false
	}
	best := -1
	for i, itinerary := range itineraries {
		if _, over := p.overLimit(itinerary.Legs, limitSeconds); over {
			continue
		}
		if best < 0 || itinerary.End < itineraries[best].End {
			best = i
		}
	}
	if best < 0 {
		return otp.Itinerary{}, false
	}
	return itineraries[best], true
}

// splitStation 은 run 대여 묶음의 경로선에서 대여 시작 뒤 limitSeconds 안에 닿는 지점의 splitStationMeters 안에 있는 대여소 중
// 가장 늦게 닿는 곳. 한도의 절반도 못 가서 닿는 곳뿐이면 없다고 본다.
func (p *Planner) splitStation(legs []otp.Leg, run [2]int, limitSeconds float64) (Point, bool) {
	if p.Bikes == nil {
		return Point{}, false
	}
	snapshot, _ := p.Bikes.Current() // 대여소 위치만 쓰므로 오래된 스냅샷이어도 된다
	if snapshot == nil {
		return Point{}, false
	}
	marks := p.rentalMarks(legs, run, limitSeconds)
	// splitStationMeters 를 위경도 차로 거칠게 먼저 거른다(서울 위도에서 위도 0.002° ≈ 222m, 경도 0.0025° ≈ 221m).
	const deltaLatitudeDegrees, deltaLongitudeDegrees = 0.002, 0.0025
	best, bestSeconds := -1, limitSeconds/2
	for i, station := range snapshot.Stations {
		for last := len(marks) - 1; last >= 0 && marks[last].seconds > bestSeconds; last-- {
			if math.Abs(marks[last].latitude-station.Latitude) > deltaLatitudeDegrees ||
				math.Abs(marks[last].longitude-station.Longitude) > deltaLongitudeDegrees {
				continue
			}
			meters := geo.DistanceMeters(marks[last].latitude, marks[last].longitude, station.Latitude, station.Longitude)
			if meters <= splitStationMeters {
				best, bestSeconds = i, marks[last].seconds
				break
			}
		}
	}
	if best < 0 {
		return Point{}, false
	}
	station := snapshot.Stations[best]
	return Point{Latitude: station.Latitude, Longitude: station.Longitude, Name: station.Name}, true
}

// rentalMark 는 대여 묶음 경로선 위의 한 점과 대여 시작부터 그 점까지 걸린 시간이다.
type rentalMark struct{ latitude, longitude, seconds float64 }

// rentalMarks 는 run 대여 묶음의 경로선 점 중 대여 시작 뒤 limitSeconds 안에 닿는 것을 걸린 시간 순으로 돌려준다.
func (p *Planner) rentalMarks(legs []otp.Leg, run [2]int, limitSeconds float64) []rentalMark {
	var marks []rentalMark
	elapsedSeconds := 0.0
	for k := run[0]; k <= run[1]; k++ {
		points := geo.DecodePolyline(legs[k].Polyline)
		legSeconds := p.legRentalSeconds(legs[k])
		totalMeters := 0.0
		for i := 1; i < len(points); i++ {
			totalMeters += geo.DistanceMeters(points[i-1].Latitude, points[i-1].Longitude,
				points[i].Latitude, points[i].Longitude)
		}
		alongMeters := 0.0
		for i, point := range points {
			if i > 0 {
				alongMeters += geo.DistanceMeters(points[i-1].Latitude, points[i-1].Longitude, point.Latitude, point.Longitude)
			}
			seconds := elapsedSeconds
			if totalMeters > 0 {
				seconds += legSeconds * alongMeters / totalMeters
			}
			if seconds > limitSeconds {
				break
			}
			marks = append(marks, rentalMark{point.Latitude, point.Longitude, seconds})
		}
		elapsedSeconds += legSeconds
	}
	return marks
}

// joinItineraries 는 first 다음에 second 를 이은 여정. 반납 후 재대여는 환승으로 세지 않는다. OTP 는 두 탐색이 만나는
// 대여소를 "Destination"·"Origin" 으로 주므로 그 자리에 대여소 이름 station 을 넣는다.
func joinItineraries(first, second otp.Itinerary, station string) otp.Itinerary {
	out := otp.Itinerary{
		Start: first.Start, End: second.End, Transfers: first.Transfers + second.Transfers,
		WalkDistanceMeters: first.WalkDistanceMeters + second.WalkDistanceMeters,
		Legs:               append(append([]otp.Leg(nil), first.Legs...), second.Legs...),
	}
	out.Legs[len(first.Legs)-1].ToName, out.Legs[len(first.Legs)].FromName = station, station
	start, errStart := time.Parse(time.RFC3339, first.Start)
	end, errEnd := time.Parse(time.RFC3339, second.End)
	if errStart == nil && errEnd == nil {
		out.DurationSeconds = end.Sub(start).Seconds()
	}
	return out
}
