package realtime

import (
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// TransferSlackSeconds: 도보 leg 없는 환승(같은 역 승강장 이동)에 OTP 가 두는 여유(초). 그 이동은 leg 으로 나오지
// 않으므로 이 값이 그 자리를 대신한다. OTP 2.10 기본 transferSlack PT2M — router-config 에서 바꾸면 같이 바꾼다.
// route.ViaTransferSeconds(앵커링된 경유지의 다음 구간 출발 여유)도 이 값을 쓴다.
const TransferSlackSeconds = 120

// laterShifts 는 첫 탑승 leg k 가 delta 만큼 옮겨졌을 때 k 뒤 leg 마다의 이동량과 도착(End) 이동량을 돌려준다.
//   - delta 가 음수면 다음 대중교통 탑승부터 0.
//   - 앞뒤 대중교통 leg 가 둘 다 지하철·철도면 탑승 지점 도착 시각(boardWait 참조)이 원래 탑승 시각 이하일 때 0,
//     넘으면 그 leg 의 NextDepartures 중 그 시각 이후 첫 출발까지의 차이. 환승마다 이어서 따진다.
//   - 다음 출발 정보가 없거나 버스가 낀 환승을 만나면 그때의 이동량을 뒤에 그대로 쓰고 더 따지지 않는다.
func laterShifts(legs []otp.Leg, k int, delta time.Duration) ([]time.Duration, time.Duration) {
	out := make([]time.Duration, len(legs))
	current, exact := delta, timetabled(legs[k])
	for i := k + 1; i < len(legs); i++ {
		if legs[i].TransitLeg {
			switch {
			case current < 0:
				current = 0
			case current > 0 && exact && timetabled(legs[i]):
				current, exact = connect(legs, i, current)
			default:
				exact = false
			}
		}
		out[i] = current
	}
	return out, current
}

// connect 는 직전 leg 가 current 만큼 늦어졌을 때 leg legs[i] 의 원래 차를 타면 (0, true), 못 타면 NextDepartures 중
// 탈 수 있는 첫 차까지의 이동량과 true 를 돌려준다. 시각을 못 읽거나 탈 수 있는 다음 차가 없으면 (current, false).
// 직전 leg 가 체류 경유지에 닿는 leg(StaySeconds > 0)면 도착 뒤 체류 시간이 지나야 탈 수 있다.
func connect(legs []otp.Leg, i int, current time.Duration) (time.Duration, bool) {
	leg := legs[i]
	end, err1 := time.Parse(time.RFC3339, legs[i-1].End)
	boardStart, err2 := time.Parse(time.RFC3339, leg.Start)
	if err1 != nil || err2 != nil {
		return current, false
	}
	wait := boardWait(legs, i)
	if stay := legs[i-1].StaySeconds; stay > 0 {
		if legs[i-1].TransitLeg {
			wait = 0
		}
		wait += time.Duration(stay * float64(time.Second))
	}
	// 앵커링된 경유지(체류 0)의 환승 여유. 직전 leg 가 대중교통이면 boardWait 의 환승 여유가 같은 값이다.
	if via := legs[i-1].ViaTransferSeconds; via > 0 && !legs[i-1].TransitLeg {
		wait += time.Duration(via * float64(time.Second))
	}
	ready := end.Add(current + wait)
	if !ready.After(boardStart) {
		return 0, true
	}
	var best time.Time
	for _, departure := range leg.NextDepartures {
		if parsed, err := time.Parse(time.RFC3339, departure); err == nil && !parsed.Before(ready) &&
			(best.IsZero() || parsed.Before(best)) {
			best = parsed
		}
	}
	if best.IsZero() {
		return current, false
	}
	return best.Sub(boardStart), true
}

// boardWait 는 직전 대중교통이면 환승 여유를, 도보·자전거면 이어진 구간의 횡단보도 대기를 돌려준다.
// 재탐색으로 시각이 끊긴 지점 앞의 대기는 이미 반영됐으므로 합산하지 않는다.
func boardWait(legs []otp.Leg, i int) time.Duration {
	if legs[i-1].TransitLeg {
		return TransferSlackSeconds * time.Second
	}
	var waitSeconds float64
	for j := i - 1; j >= 0 && !legs[j].TransitLeg; j-- {
		waitSeconds += legs[j].CrossingWaitSeconds
		if j > 0 && !legs[j-1].TransitLeg && !continues(legs[j-1].End, legs[j].Start) {
			break
		}
	}
	return time.Duration(waitSeconds * float64(time.Second))
}

// continues 는 앞 leg 끝과 뒤 leg 시작이 같은 시각인지. 시각을 못 읽으면 이어진 것으로 본다.
func continues(previousEnd, start string) bool {
	end, err1 := time.Parse(time.RFC3339, previousEnd)
	startTime, err2 := time.Parse(time.RFC3339, start)
	return err1 != nil || err2 != nil || !startTime.After(end)
}

// timetabled 는 시간표로 운행하는 지하철·철도 leg 인지. 생성 GTFS 의 철도 노선은 전부 route_type 1(SUBWAY)이다.
func timetabled(leg otp.Leg) bool { return leg.Mode == "SUBWAY" || leg.Mode == "RAIL" }
