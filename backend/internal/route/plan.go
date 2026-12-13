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
	"github.com/SIDED00R/seoul-route/backend/internal/routestyle"
)

// 학습한 이동 속도를 OTP 라우팅 속도로 변환하는 계수다.
const (
	MinLon, MinLat, MaxLon, MaxLat = 126.70, 37.38, 127.25, 37.75
	DefaultWalk                    = 1.23
	DefaultBike                    = 5.0
	walkEffective                  = 0.973
	bikeEffective                  = 0.89
	BeamWidth                      = 3
	DefaultFirst                   = 10
)

func WalkOTPSpeed(avg float64) float64 { return avg / walkEffective }
func BikeOTPSpeed(avg float64) float64 { return avg / bikeEffective }

type SegmentMode string

const (
	ModeAny     SegmentMode = "any"
	ModeWalk    SegmentMode = "walk"
	ModeBike    SegmentMode = "bike"
	ModeTransit SegmentMode = "transit"
)

type Point struct {
	Lat  float64 `json:"latitude"`
	Lon  float64 `json:"longitude"`
	Name string  `json:"name,omitempty"`
	// StayMinutes 는 경유지에서 머무는 분(0 = 바로 통과). 경유지에만 쓰고 출발지·도착지 값은 무시한다.
	StayMinutes int `json:"stay_minutes,omitempty"`
	// OnBoard 는 출발지가 열차 안이라는 뜻이다(앱 안내가 열차로 계획과 다르게 간다고 볼 때). 출발지에만 쓴다. 규칙은 on_board.go
	OnBoard bool `json:"on_board,omitempty"`
}

type PlanRequest struct {
	Origin      Point         `json:"origin"`
	Destination Point         `json:"destination"`
	Via         []Point       `json:"via"`
	Modes       []SegmentMode `json:"segment_modes"`
	Depart      *time.Time    `json:"depart"`
	Arrive      *time.Time    `json:"arrive"` // 이 시각까지 도착. 규칙은 arrive_by.go
	// BikeLimitMinutes 는 따릉이 이용권의 대여 1회 한도(60 = 1시간권, 120 = 2시간권, 0 = 제한 없음).
	BikeLimitMinutes int     `json:"bike_limit_minutes"`
	WalkSpeedMPS     float64 `json:"-"`
	BikeSpeedMPS     float64 `json:"-"`
}

type Planner struct {
	OTP interface {
		Plan(context.Context, otp.Request) ([]otp.Itinerary, error)
	}
	Realtime interface {
		Adjust(context.Context, []otp.Itinerary) []otp.Itinerary
	}
	Crossings       Crossings
	CrossingSeconds float64
	Now             func() time.Time
	Headways        map[string]int
	RouteStyles     map[string]routestyle.Style
	Bikes           BikeStations
	FastExits       *fastexit.Index
	mu              sync.RWMutex
	stations        []otp.Station
}

func (p *Planner) SetStations(stations []otp.Station) {
	p.mu.Lock()
	p.stations = stations
	p.mu.Unlock()
}

var ErrBadRequest = errors.New("bad request")

// Plan 은 요청 형태에 맞는 탐색을 실행한 뒤 시간·실시간·표시 메타데이터를 적용한다.
func (p *Planner) Plan(ctx context.Context, req PlanRequest) ([]otp.Itinerary, error) {
	if err := validate(&req); err != nil {
		return nil, err
	}
	if err := validateArrive(req, p.now()); err != nil {
		return nil, err
	}
	if req.Origin.OnBoard && p.anchor(req.Origin) == "" {
		return nil, fmt.Errorf("%w: 열차 안 출발지 %dm 안에 역이 없습니다", otp.ErrNoRoute, OnBoardRadiusMeters)
	}
	if req.WalkSpeedMPS <= 0 {
		req.WalkSpeedMPS = DefaultWalk
	}
	if req.BikeSpeedMPS <= 0 {
		req.BikeSpeedMPS = DefaultBike
	}

	its, err := p.search(ctx, req)
	if err != nil {
		return nil, err
	}
	if its, err = p.applyTimes(ctx, its, req); err != nil {
		return nil, err
	}
	its = rank(its)
	p.annotateTransitMetadata(its)
	p.annotateBikeStations(its)
	p.annotateFastExits(its)
	return its, nil
}

// search 는 요청 형태(수단 고정·경유지·체류)에 맞는 탐색을 고른다.
func (p *Planner) search(ctx context.Context, req PlanRequest) ([]otp.Itinerary, error) {
	locked := false
	for _, mode := range req.Modes {
		if mode != ModeAny {
			locked = true
			break
		}
	}
	switch {
	case locked:
		return p.segmented(ctx, req)
	case len(req.Via) == 0:
		return p.single(ctx, req)
	case hasStay(req.Via):
		return p.segmented(ctx, req)
	default:
		return p.viaBoth(ctx, req)
	}
}

// applyTimes 는 찾은 후보에 역 진입·이탈 시간, 횡단보도 대기, 도착 시각 거르기, 첫 탑승 실시간 보정을 적용한다.
func (p *Planner) applyTimes(ctx context.Context, its []otp.Itinerary, req PlanRequest) ([]otp.Itinerary, error) {
	if req.Arrive == nil { // 도착 시각 요청은 대기를 더하고 지정 시각으로 거른 뒤에 합친다
		its = dedupe(its, false)
	}
	now := p.now()
	destAnchored := anchorsSegment(req.Modes[len(req.Modes)-1]) && p.anchor(req.Destination) != ""
	var base *time.Time // 출발 시각 요청의 기준 시각. 도착 시각 요청은 nil
	if req.Arrive == nil {
		b := now
		if req.Depart != nil {
			b = *req.Depart
		}
		base = &b
	}
	applyStationSlack(its, anchorsSegment(req.Modes[0]) && p.anchor(req.Origin) != "" && entersStation(req.Origin),
		destAnchored, base)
	timed := req.Depart
	if req.Arrive != nil {
		timed = req.Arrive
	}
	setDepartIn(its, timed, now)
	if p.Crossings != nil {
		its = p.applyCrossings(ctx, its, req, p.CrossingSeconds, destAnchored)
	}
	if req.Arrive != nil {
		if its = dedupe(byArrival(its, *req.Arrive), true); len(its) == 0 {
			return nil, fmt.Errorf("%w: 그 시각까지 도착하는 경로가 없습니다", otp.ErrNoRoute)
		}
	}
	if p.Realtime != nil && timed == nil {
		sortByScore(its)
		its = p.Realtime.Adjust(ctx, its)
		setDepartIn(its, nil, now)
	}
	return its, nil
}

func (p *Planner) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}
