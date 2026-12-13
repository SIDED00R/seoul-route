package speed

import (
	"math"
	"testing"
	"time"
)

// 북쪽으로 v m/s 로 dt 초마다 찍은 샘플. 위도 1도 ≈ 111.2km.
func walkSamples(t0 time.Time, mode string, v, dt float64, n int, acc float64) []Sample {
	var out []Sample
	for i := 0; i < n; i++ {
		out = append(out, Sample{Timestamp: t0.Add(time.Duration(float64(i) * dt * float64(time.Second))),
			Lat: 37.5 + v*dt*float64(i)/111195, Lon: 127.0, AccuracyMeters: acc, Mode: mode})
	}
	return out
}

// move 는 앞 샘플에서 북쪽으로 meters 만큼 간 다음 샘플이다.
type move struct {
	meters, accuracyMeters float64
}

// appendMoves 는 s 의 마지막 샘플 뒤에 dt 초 간격으로 moves 를 이어 붙인다. 수단은 마지막 샘플을 따른다.
func appendMoves(s []Sample, dt float64, moves ...move) []Sample {
	for _, m := range moves {
		last := s[len(s)-1]
		s = append(s, Sample{Timestamp: last.Timestamp.Add(time.Duration(dt * float64(time.Second))),
			Lat: last.Lat + m.meters/111195, Lon: last.Lon, AccuracyMeters: m.accuracyMeters, Mode: last.Mode})
	}
	return s
}

// activityRun 은 앞에서부터 count 개 샘플에 붙일 활동 인식 판정이다.
type activityRun struct {
	count    int
	activity string
}

// withActivities 는 s 의 샘플에 runs 순서대로 활동 인식 판정을 붙인다.
func withActivities(s []Sample, runs ...activityRun) []Sample {
	i := 0
	for _, r := range runs {
		for range r.count {
			s[i].Activity = r.activity
			i++
		}
	}
	return s
}

// shiftNorth 는 s 의 모든 샘플을 북쪽으로 meters 만큼 옮긴다.
func shiftNorth(s []Sample, meters float64) []Sample {
	for i := range s {
		s[i].Lat += meters / 111195
	}
	return s
}

func TestTripSpeeds(t *testing.T) {
	t.Run("stationary_jump_and_inaccurate_pairs_excluded_from_median", func(t *testing.T) {
		t0 := time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)
		s := walkSamples(t0, "walk", 1.4, 5, 20, 10) // 19쌍 1.4 m/s
		// 정지 3쌍(횡단보도) → GPS 점프 1쌍(200m/5s = 40 m/s) → 정확도 나쁜 쌍
		s = appendMoves(s, 5, move{0, 10}, move{0, 10}, move{0, 10}, move{200, 10}, move{7, 80})
		s[0], s[5] = s[5], s[0] // 순서를 섞어 넣어도 정렬한다
		est := TripSpeeds(s)
		w := est["walk"]
		if len(est) != 1 || !w.OK || w.Pairs != 19 || w.Mismatch != 0 || math.Abs(w.SpeedMPS-1.4) > 0.01 {
			t.Fatalf("TripSpeeds = %+v, want only walk 1.4 m/s over 19 pairs", est)
		}
	})

	// 도보 구간에서는 활동 인식이 walk 인 샘플만 센다. still·unknown·vehicle 은 Mismatch 로 빠지고,
	// 활동 인식이 없는 샘플(빈 값)은 그대로 센다.
	t.Run("mismatched_activity_pairs_counted_apart", func(t *testing.T) {
		t0 := time.Date(2026, 9, 15, 9, 0, 0, 0, time.UTC)
		// 쌍 (0,1)~(9,10) 중 (9,10) 은 10 이 still 이라 빠진다. 남는 쌍: walk 구간 9개 + 빈 값 구간 9개 = 18.
		s := withActivities(walkSamples(t0, "walk", 1.4, 5, 31, 10), activityRun{10, "walk"}, activityRun{3, "still"},
			activityRun{2, "unknown"}, activityRun{10, ""}, activityRun{6, "vehicle"})
		w := TripSpeeds(s)["walk"]
		if !w.OK || w.Pairs != 18 || w.Mismatch != 12 || math.Abs(w.SpeedMPS-1.4) > 0.01 {
			t.Fatalf("walk=%+v, want 1.4 m/s over 18 pairs with 12 mismatched", w)
		}
	})

	t.Run("all_pairs_mismatched_returns_mismatch_only", func(t *testing.T) {
		t0 := time.Date(2026, 9, 15, 9, 0, 0, 0, time.UTC)
		s := withActivities(walkSamples(t0, "walk", 1.4, 5, 31, 10), activityRun{31, "bicycle"})
		if w := TripSpeeds(s)["walk"]; w != (Estimate{Mismatch: 30}) {
			t.Fatalf("walk=%+v, want only 30 mismatched", w)
		}
	})

	// 간격이 30초를 넘는 쌍은 연속 쌍이 아니라 불일치로도 세지 않는다(키도 생기지 않는다).
	t.Run("pair_beyond_max_gap_ignored_even_if_mismatched", func(t *testing.T) {
		t0 := time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)
		s := withActivities(walkSamples(t0, "walk", 1.2, 40, 2, 5), activityRun{2, "vehicle"})
		if est := TripSpeeds(s); len(est) != 0 {
			t.Fatalf("TripSpeeds = %+v, want none", est)
		}
	})

	// 수단이 바뀌는 쌍(walk→bicycle, bicycle→transit)은 세지 않고 transit 은 추정하지 않는다.
	t.Run("pairs_across_mode_change_excluded_and_transit_ignored", func(t *testing.T) {
		t0 := time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)
		s := walkSamples(t0, "walk", 1.2, 5, 13, 5) // 12쌍 = MinPairs 경계, 72m 북쪽에서 끝난다
		// 자전거는 도보 끝에서 20m 북쪽(5초에 4 m/s)에서 시작한다. 수단이 바뀌는 쌍을 세면 자전거 쌍이 13이 된다.
		s = append(s, shiftNorth(walkSamples(t0.Add(65*time.Second), "bicycle", 4.0, 5, 13, 5), 92)...)
		s = append(s, walkSamples(t0.Add(130*time.Second), "transit", 10, 5, 2, 5)...)
		est := TripSpeeds(s)
		w, b := est["walk"], est["bicycle"]
		if len(est) != 2 || !w.OK || w.Pairs != 12 || math.Abs(w.SpeedMPS-1.2) > 0.01 || !b.OK || b.Pairs != 12 ||
			math.Abs(b.SpeedMPS-4.0) > 0.01 {
			t.Fatalf("TripSpeeds = %+v, want walk 1.2 and bicycle 4.0 over 12 pairs each", est)
		}
	})

	t.Run("fewer_than_min_pairs_not_ok_but_kept", func(t *testing.T) {
		t0 := time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)
		if w := TripSpeeds(walkSamples(t0, "walk", 1.2, 5, 12, 5))["walk"]; w.OK || w.Pairs != 11 {
			t.Fatalf("walk=%+v, want 11 pairs not OK", w)
		}
	})

	// 자전거 0.4 m/s 는 정지로 본다(MinMoving 0.5).
	t.Run("bicycle_below_moving_threshold_ignored", func(t *testing.T) {
		t0 := time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)
		if est := TripSpeeds(walkSamples(t0, "bicycle", 0.4, 5, 30, 5)); len(est) != 0 {
			t.Fatalf("TripSpeeds = %+v, want none", est)
		}
	})
}

func TestShrink(t *testing.T) {
	// trip 1개 1.8 m/s 면 (5×1.2+1.8)/6 = 1.3
	t.Run("one_trip_pulled_toward_prior", func(t *testing.T) {
		if v := Shrink(1.2, 1.8, 1); math.Abs(v-1.3) > 1e-9 {
			t.Fatalf("Shrink = %v, want 1.3", v)
		}
	})
}
