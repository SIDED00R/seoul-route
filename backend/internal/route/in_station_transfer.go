package route

import (
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

const (
	// handoffSeconds 는 역 안 통로 leg 의 끝과 다음 탑승 사이에 두는 가장 짧은 틈이다. 위치가 끊긴 지하에서 앱은 10초
	// (GuideSession.tickInterval)마다 시각만 보고 하차, 경유지 체류 끝, 통로 끝을 차례로 넘기므로 30초 가까이 늦고, 그사이
	// 탑승 시각이 지나면 그 열차를 놓친 것으로 안내한다.
	handoffSeconds = 30.0

	// TransferTimes 에 없는 승강장 짝을 걷는 속도와 계단 시간. gtfs/internal/build/pathways.go 의
	// pathwayWalkMetersPerSecond, pathwayStairSeconds 와 같은 값이다.
	passageMetersPerSecond = 1.0
	passageStairSeconds    = 60
)

// addViaPassage 는 경유지에서 arrived 로 내려 stay 동안 머문 뒤 다른 승강장에서 itinerary 를 타면 그 사이 역 안 통로 leg 를
// itinerary 앞에 붙인다. 통로를 걷는 동안 떠나는 열차면 false 다. TransferTimes 에 없는 짝의 시간은 거리로 잰다.
func (p *Planner) addViaPassage(arrived otp.Leg, stay time.Duration, itinerary *otp.Itinerary) bool {
	if !arrived.TransitLeg || !boardsStationFirst(*itinerary) || arrived.ToStopID == itinerary.Legs[0].FromStopID {
		return true
	}
	boarded := itinerary.Legs[0]
	meters := geo.DistanceMeters(arrived.ToLatitude, arrived.ToLongitude, boarded.FromLatitude, boarded.FromLongitude)
	seconds, ok := p.TransferTimes.Seconds(arrived.ToStopID, boarded.FromStopID)
	if !ok {
		seconds = meters/passageMetersPerSecond + passageStairSeconds + otp.TransferSlackSeconds
	}
	start := shiftRFC3339(arrived.End, stay.Seconds())
	passage := otp.Leg{Mode: "WALK", InStation: true, Start: start, End: shiftRFC3339(start, seconds),
		DurationSeconds: seconds, DistanceMeters: meters,
		FromName: arrived.ToName, FromLatitude: arrived.ToLatitude, FromLongitude: arrived.ToLongitude,
		ToName: boarded.FromName, ToLatitude: boarded.FromLatitude, ToLongitude: boarded.FromLongitude,
		FromStopID: arrived.ToStopID, ToStopID: boarded.FromStopID}
	if slack, ok := slackSeconds(passage.End, boarded.Start); ok && slack < 0 {
		return false
	}
	itinerary.Legs = append([]otp.Leg{passage}, itinerary.Legs...)
	itinerary.WalkDistanceMeters += meters
	return true
}

// dropMissedTransfers 는 역 안 통로를 걷는 동안 다음 열차가 떠나는 여정을 뺀다. OTP 는 도착 시각 요청에서 서는 역이 같은
// 열차 중 min_transfer_time 을 지키는 것이 그날 더 없으면, 다른 열차가 남아 있어도 그 값을 무시하고 태운다(실측).
func dropMissedTransfers(itineraries []otp.Itinerary) []otp.Itinerary {
	kept := itineraries[:0]
	for _, itinerary := range itineraries {
		missed := false
		eachPassageSlack(itinerary.Legs, func(_ *otp.Leg, slack float64) { missed = missed || slack < 0 })
		if !missed {
			kept = append(kept, itinerary)
		}
	}
	return kept
}

// endPassagesBeforeBoarding 은 handoffSeconds 안에 탑승이 이어지는 역 안 통로 leg 의 끝을 탑승 handoffSeconds 전으로 당긴다.
// 소요는 그대로다. 끝 시각으로 탈 수 있는 열차를 따지는 실시간 보정보다 뒤에 부른다.
func endPassagesBeforeBoarding(itineraries []otp.Itinerary) {
	for i := range itineraries {
		eachPassageSlack(itineraries[i].Legs, func(passage *otp.Leg, slack float64) {
			if slack < handoffSeconds {
				passage.End = shiftRFC3339(passage.End, slack-handoffSeconds)
			}
		})
	}
}

// eachPassageSlack 은 바로 뒤에 대중교통을 타는 역 안 통로 leg 마다 그 leg 와 탑승까지 남는 시간(초)으로 visit 를 부른다.
func eachPassageSlack(legs []otp.Leg, visit func(passage *otp.Leg, slackSeconds float64)) {
	for i := 0; i+1 < len(legs); i++ {
		if !legs[i].InStation || !legs[i+1].TransitLeg {
			continue
		}
		if slack, ok := slackSeconds(legs[i].End, legs[i+1].Start); ok {
			visit(&legs[i], slack)
		}
	}
}
