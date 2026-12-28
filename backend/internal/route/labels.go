package route

import (
	"math"
	"slices"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 목록에 여정을 고른 기준이다. 앱이 이름표로 바꿔 보여 준다(app/lib/route/route_label.dart). 규칙은 docs/routing-accuracy.md.
const (
	labelFastest         = "fastest"
	labelFewestTransfers = "fewest_transfers"
	labelLeastWalking    = "least_walking"
	labelSubwayOnly      = "subway_only"
	labelBusOnly         = "bus_only"
	labelBikeOnly        = "bike_only"
	labelWalkOnly        = "walk_only"
)

// labelOrder 는 한 여정에 이름표가 여럿일 때 싣는 순서다.
var labelOrder = []string{labelFastest, labelFewestTransfers, labelLeastWalking, labelSubwayOnly, labelBusOnly,
	labelBikeOnly, labelWalkOnly}

const (
	// maxLaterSeconds: 이름표마다 견주는 후보 가운데 가장 일찍 도착하는 것보다 이만큼 넘게 늦으면 고르지 않는다.
	maxLaterSeconds = 600.0
	// maxWalkOnlySeconds: 걷기만 하는 여정을 고르는 소요 시간의 상한.
	maxWalkOnlySeconds = 3600.0
)

// opensVehicle 은 버스와 지하철을 모두 탈 수 있는 수단인지다.
func opensVehicle(mode SegmentMode) bool { return mode == ModeAny || mode == ModeTransit }

// canWalkOnly 는 직선거리로 보아 maxWalkOnlySeconds 안에 걸어갈 수도 있는지다.
func canWalkOnly(request PlanRequest) bool {
	meters := geo.DistanceMeters(request.Origin.Latitude, request.Origin.Longitude,
		request.Destination.Latitude, request.Destination.Longitude)
	return meters <= request.WalkSpeedMetersPerSecond*maxWalkOnlySeconds
}

// picksLabels 는 후보에서 이름표가 붙는 여정만 고를 요청인지다. 대중교통을 타지 않게 고정한 요청은 견줄 후보가 없고, 열차
// 안에서 다시 찾는 요청은 앱이 지하철로 시작하는 여정을 고르므로 후보를 모두 돌려준다.
func picksLabels(request PlanRequest) bool {
	return !request.Origin.OnBoard && slices.ContainsFunc(request.Modes, anchorsSegment)
}

// choose 는 후보에서 목록에 보여 줄 여정만 골라 이름표를 붙이고 점수순으로 돌려준다.
func choose(itineraries []otp.Itinerary, request PlanRequest) []otp.Itinerary {
	sortByScore(itineraries)
	if !picksLabels(request) {
		return dropSlow(itineraries)
	}
	picks := pickLabels(itineraries, request)
	var chosen []otp.Itinerary
	for i, itinerary := range itineraries {
		itinerary.Labels = nil
		for _, label := range labelOrder {
			if index, ok := picks[label]; ok && index == i {
				itinerary.Labels = append(itinerary.Labels, label)
			}
		}
		if len(itinerary.Labels) > 0 {
			chosen = append(chosen, itinerary)
		}
	}
	return chosen
}

// chosenFirst 는 지금 시각대로면 choose 가 고를 여정을 앞에 두고 나머지를 뒤에 잇는다. 둘 다 점수순이다.
func chosenFirst(itineraries []otp.Itinerary, request PlanRequest) []otp.Itinerary {
	sortByScore(itineraries)
	if !picksLabels(request) {
		return itineraries
	}
	picker := labelPicker{itineraries, request.Arrive != nil, pickLabels(itineraries, request)}
	var first, rest []otp.Itinerary
	for i, itinerary := range itineraries {
		if picker.picked(i) {
			first = append(first, itinerary)
		} else {
			rest = append(rest, itinerary)
		}
	}
	return append(first, rest...)
}

// labelPicker 는 점수순 후보에서 이름표마다 여정을 하나씩 고른다. picks 는 이름표별 후보 인덱스다.
type labelPicker struct {
	itineraries []otp.Itinerary
	arriveBy    bool
	picks       map[string]int
}

type condition func(otp.Itinerary) bool

// pickLabels 는 이름표마다 고른 후보의 인덱스다. 맞는 후보가 없는 이름표는 빠진다.
func pickLabels(itineraries []otp.Itinerary, request PlanRequest) map[string]int {
	picker := labelPicker{itineraries, request.Arrive != nil, map[string]int{}}
	limit := slowLimitSeconds(itineraries)
	notSlow := func(itinerary otp.Itinerary) bool { return total(itinerary) <= limit }
	if slices.ContainsFunc(request.Modes, opensVehicle) {
		bikes, walks := usesOnly("BICYCLE"), usesOnly("WALK")
		picker.pick(labelSubwayOnly, usesOnly("SUBWAY"), shownMinutes)
		picker.pick(labelBusOnly, usesOnly("BUS"), shownMinutes)
		picker.pick(labelBikeOnly, func(itinerary otp.Itinerary) bool { return bikes(itinerary) && notSlow(itinerary) },
			shownMinutes)
		picker.pick(labelWalkOnly, func(itinerary otp.Itinerary) bool {
			return walks(itinerary) && itinerary.DurationSeconds <= maxWalkOnlySeconds
		}, shownMinutes)
	}
	rides := func(itinerary otp.Itinerary) bool {
		return hasTransit(itinerary) && len(rentalRuns(itinerary.Legs)) == 0
	}
	if !slices.ContainsFunc(itineraries, rides) { // 따릉이로 고정한 구간이 있다
		rides = hasTransit
	}
	fewest := math.MaxInt
	for i, itinerary := range itineraries {
		if rides(itinerary) && (notSlow(itinerary) || picker.picked(i)) {
			fewest = min(fewest, itinerary.Transfers)
		}
	}
	picker.pick(labelFewestTransfers, func(itinerary otp.Itinerary) bool {
		return rides(itinerary) && itinerary.Transfers == fewest
	}, shownMinutes)
	picker.pick(labelLeastWalking, rides, func(itinerary otp.Itinerary) float64 { return itinerary.WalkDistanceMeters })
	picker.pick(labelFastest, func(otp.Itinerary) bool { return true }, shownMinutes)
	return picker.picks
}

// pick 은 pool 가운데 가장 이른 후보와 가까운(near) 것에서 value 가 가장 작은 것(같으면 점수가 좋은 것)을 고른다. 다른
// 이름표로 이미 고른 후보는 멀어도 함께 견준다. 그래야 최소 도보보다 덜 걷는 여정이 목록에 나란히 나오지 않는다.
func (p *labelPicker) pick(label string, pool condition, value func(otp.Itinerary) float64) {
	near := p.near(pool)
	best := -1
	for i, itinerary := range p.itineraries {
		if pool(itinerary) && (near(itinerary) || p.picked(i)) &&
			(best < 0 || value(itinerary) < value(p.itineraries[best])) {
			best = i
		}
	}
	if best >= 0 {
		p.picks[label] = best
	}
}

func (p *labelPicker) picked(i int) bool {
	for _, index := range p.picks {
		if index == i {
			return true
		}
	}
	return false
}

// near 는 pool 에서 가장 일찍 도착하는 후보보다 maxLaterSeconds 넘게 늦지 않은지다. 도착 시각 요청에서는 가장 늦게 떠나는
// 후보보다 그만큼 넘게 일찍 떠나지 않는지다.
func (p *labelPicker) near(pool condition) condition {
	best := math.Inf(1)
	for _, itinerary := range p.itineraries {
		if pool(itinerary) {
			best = min(best, p.lateness(itinerary))
		}
	}
	return func(itinerary otp.Itinerary) bool { return p.lateness(itinerary) <= best+maxLaterSeconds }
}

// lateness 는 늦게 도착할수록(도착 시각 요청은 일찍 떠나야 할수록) 큰 초다.
func (p *labelPicker) lateness(itinerary otp.Itinerary) float64 {
	if p.arriveBy {
		start, _ := time.Parse(time.RFC3339, itinerary.Start)
		return -float64(start.Unix())
	}
	end, _ := time.Parse(time.RFC3339, itinerary.End)
	return float64(end.Unix())
}

// shownMinutes 는 앱에 보이는 소요 분이다. 같은 분으로 보이는 여정은 점수로 가른다.
func shownMinutes(itinerary otp.Itinerary) float64 { return math.Round(total(itinerary) / 60) }

// usesOnly 는 걷기 말고는 mode 만 쓰는 여정인지다. mode 가 WALK 면 걷기만 하는 여정이다.
func usesOnly(mode string) condition {
	return func(itinerary otp.Itinerary) bool {
		uses := mode == "WALK"
		for _, leg := range itinerary.Legs {
			if leg.Mode != "WALK" && leg.Mode != mode {
				return false
			}
			uses = uses || leg.Mode == mode
		}
		return uses
	}
}
