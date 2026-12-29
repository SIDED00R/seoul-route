package build

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

// busClockToleranceSeconds: 정류장별 첫차·막차 통과시각(API)을 믿는 범위. 모델 시각(노선 첫차·막차 + 누적 소요)과 이보다 더 다르면
// 자료 오류로 보고 쓰지 않는다. 버스 API 값을 모델 시각과 대조해 확인했고(실측), 캐시를 새로 받으면 범위 밖 비율을 다시 센다.
const busClockToleranceSeconds = 3 * 3600

// busNoBoarding 은 노선 정류장 목록의 가상·미정차 지점이다. 차가 지나기만 하는 곳이라 타고 내릴 수 없다
// ("숭례문(가상)", "부천IC출입(미정차)"). 이름 대신 정류장 번호 자리에만 미정차라고 적힌 곳도 있다("북인천IC").
func busNoBoarding(stop seoulbus.Stop) bool {
	return stop.Number == "미정차" || strings.Contains(stop.Name, "(가상)") || strings.Contains(stop.Name, "(미정차)")
}

// busStopClock 은 정류장별 통과시각 "HH:MM" 을 초로 읽는다. 값이 없으면(":"·빈 값) false. dayStart(노선 첫차, 초)보다
// 이르면 자정을 넘긴 시각으로 보고 24시간을 더한다.
func busStopClock(text string, dayStart int) (int, bool) {
	hourText, minuteText, ok := strings.Cut(strings.TrimSpace(text), ":")
	if !ok {
		return 0, false
	}
	hours, err1 := strconv.Atoi(hourText)
	minutes, err2 := strconv.Atoi(minuteText)
	if err1 != nil || err2 != nil || hours < 0 || hours > 29 || minutes < 0 || minutes > 59 {
		return 0, false
	}
	seconds := hours*3600 + minutes*60
	if seconds < dayStart {
		seconds += 24 * 3600
	}
	return seconds, true
}

// busWindow 는 배차 trip 의 운행 시간대 [start, end)(첫 기록 정류장 출발 기준)를 정류장별 실제 첫차·막차에 맞춘다.
// 실제 − 모델 차이의 방향 안 중앙값만큼 막차가 이르면 end 를 당기고 첫차가 늦으면 start 를 늦춘다. 시간대를 넓히지는 않는다.
// relative[n] 은 첫 기록 정류장부터 n 번째 기록 정류장까지 모델 소요, begin·lastTimes 는 정류장별 API 값(OK 가 false 면 없음)이다.
func busWindow(
	first, last, offset int, relative []int, begin, lastTimes []int, beginOK, lastOK []bool,
) (start, end int) {
	var lastDifferences, beginDifferences []int
	for position := range relative {
		if difference := lastTimes[position] - (last + offset + relative[position]); lastOK[position] &&
			abs(difference) <= busClockToleranceSeconds {
			lastDifferences = append(lastDifferences, difference)
		}
		if difference := begin[position] - (first + offset + relative[position]); beginOK[position] &&
			abs(difference) <= busClockToleranceSeconds {
			beginDifferences = append(beginDifferences, difference)
		}
	}
	start = first + offset + max(calculateMedian(beginDifferences), 0)
	end = last + offset + min(calculateMedian(lastDifferences), 0)
	return start, end
}

// calculateMedian 은 values 를 정렬해 가운데 값(개수가 짝수면 위쪽)을 돌려준다. 비어 있으면 0.
func calculateMedian(values []int) int {
	if len(values) == 0 {
		return 0
	}
	sort.Ints(values)
	return values[len(values)/2]
}

func abs(seconds int) int {
	if seconds < 0 {
		return -seconds
	}
	return seconds
}
