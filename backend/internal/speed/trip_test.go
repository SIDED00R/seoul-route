package speed

import (
	"math"
	"testing"
	"time"
)

// 북쪽으로 speedMetersPerSecond m/s 로 elapsedSeconds 초마다 찍은 샘플. 위도 1도 ≈ 111.2km.
func walkSamples(
	started time.Time,
	mode string,
	speedMetersPerSecond, elapsedSeconds float64,
	count int,
	accuracyMeters float64,
) []Sample {
	var out []Sample
	for i := 0; i < count; i++ {
		out = append(out, Sample{Timestamp: started.Add(time.Duration(float64(i) * elapsedSeconds * float64(time.Second))),
			Latitude: 37.5 + speedMetersPerSecond*elapsedSeconds*float64(
				i,
			)/111195, Longitude: 127.0, AccuracyMeters: accuracyMeters, Mode: mode})
	}
	return out
}

// move 는 앞 샘플에서 북쪽으로 meters 만큼 간 다음 샘플이다.
type move struct {
	meters, accuracyMeters float64
}

// appendMoves 는 samples 의 마지막 샘플 뒤에 elapsedSeconds 초 간격으로 moves 를 이어 붙인다. 수단은 마지막 샘플을 따른다.
func appendMoves(samples []Sample, elapsedSeconds float64, moves ...move) []Sample {
	for _, move := range moves {
		last := samples[len(samples)-1]
		samples = append(samples, Sample{Timestamp: last.Timestamp.Add(time.Duration(elapsedSeconds * float64(time.Second))),
			Latitude: last.Latitude + move.meters/111195, Longitude: last.Longitude,
			AccuracyMeters: move.accuracyMeters, Mode: last.Mode})
	}
	return samples
}

// activityRun 은 앞에서부터 count 개 샘플에 붙일 활동 인식 판정이다.
type activityRun struct {
	count    int
	activity string
}

// withActivities 는 samples 의 샘플에 runs 순서대로 활동 인식 판정을 붙인다.
func withActivities(samples []Sample, runs ...activityRun) []Sample {
	i := 0
	for _, run := range runs {
		for range run.count {
			samples[i].Activity = run.activity
			i++
		}
	}
	return samples
}

// shiftNorth 는 samples 의 모든 샘플을 북쪽으로 meters 만큼 옮긴다.
func shiftNorth(samples []Sample, meters float64) []Sample {
	for i := range samples {
		samples[i].Latitude += meters / 111195
	}
	return samples
}

func TestTripSpeeds(t *testing.T) {
	t.Run("stationary_jump_and_inaccurate_pairs_excluded_from_median",
		checkTripSpeedsStationaryJumpAndInaccuratePairsExcludedFromMedian)
	t.Run("mismatched_activity_pairs_counted_apart", checkTripSpeedsMismatchedActivityPairsCountedApart)
	t.Run("all_pairs_mismatched_returns_mismatch_only", checkTripSpeedsAllPairsMismatchedReturnsMismatchOnly)
	t.Run("pair_beyond_max_gap_ignored_even_if_mismatched", checkTripSpeedsPairBeyondMaxGapIgnoredEvenIfMismatched)
	t.Run("pairs_across_mode_change_excluded_and_transit_ignored",
		checkTripSpeedsPairsAcrossModeChangeExcludedAndTransitIgnored)
	t.Run("fewer_than_min_pairs_not_ok_but_kept", checkTripSpeedsFewerThanMinPairCountNotOKButKept)
	t.Run("bicycle_below_moving_threshold_ignored", checkTripSpeedsBicycleBelowMovingThresholdIgnored)
}

func checkTripSpeedsStationaryJumpAndInaccuratePairsExcludedFromMedian(t *testing.T) {
	started := time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)
	samples := walkSamples(started, "walk", 1.4, 5, 20, 10) // 19쌍 1.4 m/s
	// 정지 3쌍(횡단보도) → GPS 점프 1쌍(200m/5s = 40 m/s) → 정확도 나쁜 쌍
	samples = appendMoves(samples, 5, move{0, 10}, move{0, 10}, move{0, 10}, move{200, 10}, move{7, 80})
	samples[0], samples[5] = samples[5], samples[0] // 순서를 섞어 넣어도 정렬한다
	estimates := TripSpeeds(samples)
	walk := estimates["walk"]
	if len(estimates) != 1 || !walk.OK || walk.PairCount != 19 || walk.MismatchCount != 0 ||
		math.Abs(walk.SpeedMetersPerSecond-1.4) > 0.01 {
		t.Fatalf("TripSpeeds = %+v, want only walk 1.4 m/s over 19 pairs", estimates)
	}
}

// 도보 구간에서는 활동 인식이 walk 인 샘플만 센다. still·unknown·vehicle 은 MismatchCount 로 빠지고,
// 활동 인식이 없는 샘플(빈 값)은 그대로 센다.
func checkTripSpeedsMismatchedActivityPairsCountedApart(t *testing.T) {
	started := time.Date(2026, 9, 15, 9, 0, 0, 0, time.UTC)
	// 쌍 (0,1)~(9,10) 중 (9,10) 은 10 이 still 이라 빠진다. 남는 쌍: walk 구간 9개 + 빈 값 구간 9개 = 18.
	samples := withActivities(walkSamples(started, "walk", 1.4, 5, 31, 10),
		activityRun{10, "walk"}, activityRun{3, "still"}, activityRun{2, "unknown"}, activityRun{10, ""},
		activityRun{6, "vehicle"})
	walk := TripSpeeds(samples)["walk"]
	if !walk.OK || walk.PairCount != 18 || walk.MismatchCount != 12 || math.Abs(walk.SpeedMetersPerSecond-1.4) > 0.01 {
		t.Fatalf("walk=%+v, want 1.4 m/s over 18 pairs with 12 mismatched", walk)
	}
}

func checkTripSpeedsAllPairsMismatchedReturnsMismatchOnly(t *testing.T) {
	started := time.Date(2026, 9, 15, 9, 0, 0, 0, time.UTC)
	samples := withActivities(walkSamples(started, "walk", 1.4, 5, 31, 10), activityRun{31, "bicycle"})
	if walk := TripSpeeds(samples)["walk"]; walk != (Estimate{MismatchCount: 30}) {
		t.Fatalf("walk=%+v, want only 30 mismatched", walk)
	}
}

// 간격이 30초를 넘는 쌍은 연속 쌍이 아니라 불일치로도 세지 않는다(키도 생기지 않는다).
func checkTripSpeedsPairBeyondMaxGapIgnoredEvenIfMismatched(t *testing.T) {
	started := time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)
	samples := withActivities(walkSamples(started, "walk", 1.2, 40, 2, 5), activityRun{2, "vehicle"})
	if estimates := TripSpeeds(samples); len(estimates) != 0 {
		t.Fatalf("TripSpeeds = %+v, want none", estimates)
	}
}

// 수단이 바뀌는 쌍(walk→bicycle, bicycle→transit)은 세지 않고 transit 은 추정하지 않는다.
func checkTripSpeedsPairsAcrossModeChangeExcludedAndTransitIgnored(t *testing.T) {
	started := time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)
	samples := walkSamples(started, "walk", 1.2, 5, 13, 5) // 12쌍 = MinPairCount 경계, 72m 북쪽에서 끝난다
	// 자전거는 도보 끝에서 20m 북쪽(5초에 4 m/s)에서 시작한다. 수단이 바뀌는 쌍을 세면 자전거 쌍이 13이 된다.
	samples = append(samples, shiftNorth(walkSamples(started.Add(65*time.Second), "bicycle", 4.0, 5, 13, 5), 92)...)
	samples = append(samples, walkSamples(started.Add(130*time.Second), "transit", 10, 5, 2, 5)...)
	estimates := TripSpeeds(samples)
	walk, second := estimates["walk"], estimates["bicycle"]
	if len(estimates) != 2 || !walk.OK || walk.PairCount != 12 || math.Abs(walk.SpeedMetersPerSecond-1.2) > 0.01 ||
		!second.OK || second.PairCount != 12 ||
		math.Abs(second.SpeedMetersPerSecond-4.0) > 0.01 {
		t.Fatalf("TripSpeeds = %+v, want walk 1.2 and bicycle 4.0 over 12 pairs each", estimates)
	}
}

func checkTripSpeedsFewerThanMinPairCountNotOKButKept(t *testing.T) {
	started := time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)
	if walk := TripSpeeds(walkSamples(started, "walk", 1.2, 5, 12, 5))["walk"]; walk.OK || walk.PairCount != 11 {
		t.Fatalf("walk=%+v, want 11 pairs not OK", walk)
	}
}

// 자전거 0.4 m/s 는 정지로 본다(MinMovingSpeedMetersPerSecond 0.5).
func checkTripSpeedsBicycleBelowMovingThresholdIgnored(t *testing.T) {
	started := time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)
	if estimates := TripSpeeds(walkSamples(started, "bicycle", 0.4, 5, 30, 5)); len(estimates) != 0 {
		t.Fatalf("TripSpeeds = %+v, want none", estimates)
	}
}

func TestShrink(t *testing.T) {
	// trip 1개 1.8 m/s 면 (5×1.2+1.8)/6 = 1.3
	t.Run("one_trip_pulled_toward_prior", func(t *testing.T) {
		if shrunk := shrink(1.2, 1.8, 1); math.Abs(shrunk-1.3) > 1e-9 {
			t.Fatalf("Shrink = %v, want 1.3", shrunk)
		}
	})
}
