// Package route 는 앱의 요청을 OTP 호출로 바꾸고 후보를 결합·보정한다.
package route

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/fastexit"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
	"github.com/SIDED00R/seoul-route/backend/internal/routestyle"
)

// 받는 좌표의 범위(서울, 경기도, 인천을 담는 사각형. otp/osm/extract_seoul.py 와 같은 값)와 OTP 요청 기본값이다.
// walkEffective·bikeEffective 는 OTP 실효 속도 ÷ 요청 속도라, 학습한 평균 속도를 이 값으로 나눠 요청한다. 다시 재는 방법은
// docs/speed-learning.md 에 있다.
const (
	MinLongitude, MinLatitude, MaxLongitude, MaxLatitude = 126.20, 36.88, 127.86, 38.30
	DefaultWalkSpeedMetersPerSecond                      = 1.23
	DefaultBikeSpeedMetersPerSecond                      = 5.0
	walkEffective                                        = 0.973
	bikeEffective                                        = 0.89
	defaultFirst                                         = 10
)

var ErrBadRequest = errors.New("잘못된 요청")

type SegmentMode string

const (
	ModeAny     SegmentMode = "any"
	ModeWalk    SegmentMode = "walk"
	ModeBike    SegmentMode = "bike"
	ModeTransit SegmentMode = "transit"
	ModeBus     SegmentMode = "bus"
	ModeSubway  SegmentMode = "subway"
)

func WalkOTPSpeed(average float64) float64 { return average / walkEffective }
func BikeOTPSpeed(average float64) float64 { return average / bikeEffective }

type Point struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Name      string  `json:"name,omitempty"`
	// StayMinutes 는 경유지에서 머무는 분(0 = 바로 통과). 경유지에만 쓰고 출발지·도착지 값은 무시한다.
	StayMinutes int `json:"stay_minutes,omitempty"`
	// OnBoard 는 출발지가 열차나 역 안이라는 뜻이다(앱이 안내 중에 다시 찾을 때). 출발지에만 쓴다.
	OnBoard bool `json:"on_board,omitempty"`
	// BuildingSeconds 는 건물 안에서 걸리는 초다. 출발지는 밖으로 나오기까지, 도착지는 들어가 올라가기까지이고 경유지와 열차 안
	// 출발지의 값은 무시한다. 몇 층인지 짐작하게 하므로 저장하거나 로그에 남기지 않는다.
	BuildingSeconds int `json:"building_seconds,omitempty"`

	number int // 앱이 보낸 순서로 센 경유지 번호(1부터). mergeRepeatedVias 가 채우고 응답 stay_via 에 쓴다
}

type PlanRequest struct {
	Origin      Point         `json:"origin"`
	Destination Point         `json:"destination"`
	Via         []Point       `json:"via"`
	Modes       []SegmentMode `json:"segment_modes"`
	Depart      *time.Time    `json:"depart"`
	Arrive      *time.Time    `json:"arrive"` // 이 시각까지 도착. 함께 쓸 수 없는 필드는 validateArrive
	// BikeLimitMinutes 는 따릉이 이용권의 대여 1회 한도(60 = 1시간권, 120 = 2시간권, 0 = 제한 없음).
	BikeLimitMinutes         int     `json:"bike_limit_minutes"`
	WalkSpeedMetersPerSecond float64 `json:"-"`
	BikeSpeedMetersPerSecond float64 `json:"-"`
}

// Planner 는 경로 요청을 처리한다. OTP 만 필수이고, 나머지는 비우면 그 보정이나 표시가 빠진다(Now 는 현재 시각).
// CrossingSeconds 는 신호 횡단보도 한 곳의 기대 대기(초)다.
type Planner struct {
	OTP interface {
		Plan(context.Context, otp.Request) ([]otp.Itinerary, error)
	}
	Realtime interface {
		Adjust(context.Context, []otp.Itinerary) []otp.Itinerary
	}
	TransferTimes   otp.TransferTimes
	Crossings       Crossings
	CrossingSeconds float64
	Now             func() time.Time
	HeadwaySeconds  map[string]int
	RouteStyles     map[string]routestyle.Style
	Bikes           BikeStations
	FastExits       *fastexit.Index
	FastTransfers   *fastexit.TransferIndex
	RailPatterns    *railpattern.Index
	Notices         SubwayNotices
	mutex           sync.RWMutex
	stations        []otp.Station
}

func (p *Planner) SetStations(stations []otp.Station) {
	p.mutex.Lock()
	p.stations = stations
	p.mutex.Unlock()
}

// Plan 은 요청 형태에 맞는 탐색을 실행한 뒤 시간·실시간·표시 메타데이터를 적용한다.
func (p *Planner) Plan(ctx context.Context, request PlanRequest) ([]otp.Itinerary, error) {
	if err := validate(&request); err != nil {
		return nil, err
	}
	if err := validateArrive(request, p.now()); err != nil {
		return nil, err
	}
	// 역 없이 좌표로 찾으면 열차 안에서 지상을 걸어 나가는 경로가 나온다.
	if request.Origin.OnBoard && p.anchor(request.Origin) == "" {
		return nil, fmt.Errorf("%w: 열차 안 출발지 %dm 안에 역이 없습니다", otp.ErrNoRoute, onBoardRadiusMeters)
	}
	if request.WalkSpeedMetersPerSecond <= 0 {
		request.WalkSpeedMetersPerSecond = DefaultWalkSpeedMetersPerSecond
	}
	if request.BikeSpeedMetersPerSecond <= 0 {
		request.BikeSpeedMetersPerSecond = DefaultBikeSpeedMetersPerSecond
	}

	request, departsNow := toOutdoorTimes(p.mergeRepeatedVias(request), p.now())
	itineraries, err := p.search(ctx, request)
	if err != nil {
		return nil, err
	}
	if itineraries, err = p.applyTimes(ctx, itineraries, request, departsNow); err != nil {
		return nil, err
	}
	itineraries = choose(itineraries, request)
	p.annotateTransitMetadata(itineraries)
	p.annotateBikeStations(itineraries)
	p.annotateFastExits(itineraries)
	p.annotateFastTransfers(itineraries)
	p.annotateRail(itineraries)
	p.annotateSubwayNotices(itineraries)
	endPassagesBeforeBoarding(itineraries)
	return itineraries, nil
}

func hasLockedMode(modes []SegmentMode) bool {
	for _, mode := range modes {
		if mode != ModeAny {
			return true
		}
	}
	return false
}

// search 는 요청 형태(경유지·수단 고정·체류)에 맞는 탐색을 고른다.
func (p *Planner) search(ctx context.Context, request PlanRequest) ([]otp.Itinerary, error) {
	switch {
	case len(request.Via) == 0 && anchorsSegment(request.Modes[0]):
		return p.planSingle(ctx, request)
	case hasLockedMode(request.Modes):
		return p.planSegmented(ctx, request)
	case hasStay(request.Via): // OTP via 의 minimumWaitTime 은 기다림을 경유지가 아니라 다음 탑승 정류장에 둔다(실측)
		return p.planSegmented(ctx, request)
	default:
		return p.viaBoth(ctx, request)
	}
}

// applyTimes 는 찾은 후보에 역 진입·이탈 시간, 횡단보도 대기, 도착 시각 거르기, 건물 안 시간, 첫 탑승 실시간 보정(지금
// 출발만)을 적용한다. request 와 departsNow 는 toOutdoorTimes 가 돌려준 값이다.
func (p *Planner) applyTimes(
	ctx context.Context, itineraries []otp.Itinerary, request PlanRequest, departsNow bool,
) ([]otp.Itinerary, error) {
	if request.Arrive == nil { // 도착 시각 요청은 대기를 더하고 지정 시각으로 거른 뒤에 합친다
		itineraries = dedupe(itineraries, false)
	}
	now := p.now()
	destinationAnchored := anchorsSegment(request.Modes[len(request.Modes)-1]) && p.anchor(request.Destination) != ""
	var base *time.Time // 출발 시각 요청의 기준 시각. 도착 시각 요청은 nil
	if request.Arrive == nil {
		start := now
		if request.Depart != nil {
			start = *request.Depart
		}
		base = &start
	}
	originAnchored := anchorsSegment(request.Modes[0]) && p.anchor(request.Origin) != "" && entersStation(request.Origin)
	applyStationSlack(itineraries, originAnchored, destinationAnchored, base)
	originBuilding, destinationBuilding := buildingTimes(request)
	if departsNow {
		setDepartIn(itineraries, now.Add(originBuilding)) // Start 는 아직 건물 밖에 나온 때다
	}
	if p.Crossings != nil {
		itineraries = p.applyCrossings(ctx, itineraries, request, p.CrossingSeconds, destinationAnchored)
	}
	if request.Arrive != nil {
		itineraries = byArrival(dropMissedTransfers(itineraries), now.Add(originBuilding), *request.Arrive)
		itineraries = dedupe(itineraries, true)
		if len(itineraries) == 0 {
			return nil, fmt.Errorf("%w: 그 시각까지 도착하는 경로가 없습니다", otp.ErrNoRoute)
		}
	}
	addBuildingTimes(itineraries, originBuilding, destinationBuilding)
	if p.Realtime != nil && departsNow {
		sortByScore(itineraries) // 도착정보를 기다리는 시간이 다 되면 뒤쪽은 보정하지 못한다
		itineraries = p.Realtime.Adjust(ctx, itineraries)
		setDepartIn(itineraries, now)
	}
	return itineraries, nil
}

func (p *Planner) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}
