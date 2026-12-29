package route

import (
	"fmt"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// Validate 는 좌표·경유지·수단이 탐색할 수 있는 요청인지 본다. 어긋나면 ErrBadRequest 다.
func Validate(request PlanRequest) error { return validate(&request) }

func validateCoordinates(request PlanRequest) error {
	points := append([]Point{request.Origin, request.Destination}, request.Via...)
	for _, point := range points {
		if point.Longitude < MinLongitude || point.Longitude > MaxLongitude || point.Latitude < MinLatitude ||
			point.Latitude > MaxLatitude {
			return fmt.Errorf("%w: 서울·경기·인천을 벗어난 곳이 있습니다", ErrBadRequest)
		}
	}
	return nil
}

func validate(request *PlanRequest) error {
	if err := validateCoordinates(*request); err != nil {
		return err
	}
	if err := validateBuildingSeconds(*request); err != nil {
		return err
	}
	if len(request.Via) > 5 {
		return fmt.Errorf("%w: 경유지는 5개까지", ErrBadRequest)
	}
	for _, via := range request.Via {
		if via.StayMinutes < 0 || via.StayMinutes > maxStayMinutes {
			return fmt.Errorf("%w: 경유지 체류는 0~%d분", ErrBadRequest, maxStayMinutes)
		}
	}
	switch request.BikeLimitMinutes {
	case 0, 60, 120:
	default:
		return fmt.Errorf("%w: bike_limit_minutes 는 0·60·120", ErrBadRequest)
	}
	wantModes := len(request.Via) + 1
	if len(request.Modes) == 0 {
		request.Modes = make([]SegmentMode, wantModes)
	}
	if len(request.Modes) != wantModes {
		return fmt.Errorf("%w: segment_modes 길이는 경유지 수+1 (%d)", ErrBadRequest, wantModes)
	}
	for i, mode := range request.Modes {
		switch mode {
		case "", ModeAny:
			request.Modes[i] = ModeAny
		case ModeWalk, ModeBike, ModeTransit, ModeBus, ModeSubway:
		default:
			return fmt.Errorf("%w: segment_modes 값 %q", ErrBadRequest, mode)
		}
	}
	return nil
}

func modesFor(mode SegmentMode) otp.Modes {
	switch mode {
	case ModeWalk:
		return otp.Modes{Direct: []string{"WALK"}, Only: true}
	case ModeBike:
		return otp.Modes{Direct: []string{"BICYCLE_RENTAL", "WALK"}, Only: true}
	case ModeTransit:
		return otp.Modes{TransitOnly: true, Transit: &otp.Transit{
			Access: []string{"WALK"}, Egress: []string{"WALK"}, Transfer: []string{"WALK"}}}
	case ModeBus:
		return transitOnlyModes("BUS")
	case ModeSubway:
		return transitOnlyModes("SUBWAY")
	default:
		return otp.Modes{Direct: []string{"WALK", "BICYCLE_RENTAL"}, Transit: &otp.Transit{
			Access: []string{"BICYCLE_RENTAL", "WALK"}, Egress: []string{"BICYCLE_RENTAL", "WALK"}, Transfer: []string{"WALK"}}}
	}
}

func otpCoordinate(point Point) otp.Coordinate {
	return otp.Coordinate{Latitude: point.Latitude, Longitude: point.Longitude}
}

func satisfies(mode SegmentMode, itinerary otp.Itinerary) bool {
	for _, leg := range itinerary.Legs {
		switch {
		case mode == ModeBike && (leg.RentedBike || leg.Mode == "BICYCLE"):
			return true
		case locksTransit(mode) && leg.TransitLeg:
			return true
		}
	}
	return mode != ModeBike && !locksTransit(mode)
}

// locksTransit 는 대중교통을 꼭 타는 수단 고정인지다.
func locksTransit(mode SegmentMode) bool {
	return mode == ModeTransit || mode == ModeBus || mode == ModeSubway
}

// transitModeOf 는 mode 를 지키면서 대중교통으로만 찾을 때의 수단이다.
func transitModeOf(mode SegmentMode) SegmentMode {
	if locksTransit(mode) {
		return mode
	}
	return ModeTransit
}

func anchorsSegment(mode SegmentMode) bool {
	return mode == "" || mode == ModeAny || locksTransit(mode)
}
