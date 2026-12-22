package speed

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// priorTripCount 는 기본 속도에 부여하는 가상 trip 수다.
const priorTripCount = 5.0

// PriorSpeedMetersPerSecond: 수단별 학습 사전값(m/s). 표본에서 재는 이동 중 평균이라 OTP 에 넣는
// route.DefaultWalkSpeedMetersPerSecond/DefaultBikeSpeedMetersPerSecond(평지 최대속도)와 의미가 다르다 — 걷기
// 기본값은 이 값을 route.WalkOTPSpeed 로 바꾼 것이다.
// 자전거는 표본이 0건이라 사전값 3.5 와 기본값 5.0 이 아직 서로 다른 출처다(docs/speed-learning.md).
var PriorSpeedMetersPerSecond = map[string]float64{"walk": 1.2, "bicycle": 3.5}

// DB 는 이 파일이 쓰는 만큼의 데이터베이스. pgxpool.Pool 과 pgx.Tx 가 모두 만족한다.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// LoadSamples 는 trip 의 궤적을 시각순으로 읽는다.
func LoadSamples(ctx context.Context, db DB, tripID string) ([]Sample, error) {
	rows, err := db.Query(ctx, `SELECT ts, lat, lon, accuracy_m, mode, COALESCE(activity, '') FROM traces
		WHERE trip_id = $1 ORDER BY ts`, tripID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sample
	for rows.Next() {
		var sample Sample
		var accuracyMeters float32
		if err := rows.Scan(&sample.Timestamp, &sample.Latitude, &sample.Longitude, &accuracyMeters,
			&sample.Mode, &sample.Activity); err != nil {
			return nil, err
		}
		sample.AccuracyMeters = float64(accuracyMeters)
		out = append(out, sample)
	}
	return out, rows.Err()
}

// shrink 는 사용자 프로파일 속도 = (n0·μ0 + Σ v_trip) / (n0 + n). priorSpeedMetersPerSecond 는 수단 사전값
// (PriorSpeedMetersPerSecond)이며 학습값과 같은 이동 중 속도다 — OTP 에 넣는
// route.DefaultWalkSpeedMetersPerSecond/DefaultBikeSpeedMetersPerSecond 는 이 값을 변환한 것이라 다르다.
func shrink(priorSpeedMetersPerSecond, speedSumMetersPerSecond float64, count int) float64 {
	return (priorTripCount*priorSpeedMetersPerSecond + speedSumMetersPerSecond) /
		(priorTripCount + float64(count))
}

// Apply 는 trip 하나의 수단별 속도를 사용자 프로파일에 수축 반영하고 그 trip 을 닫는다. 닫았으면 true.
// `ended_at IS NULL` 조건이 종료 권한이다 — 같은 trip 을 둘이 동시에 닫으려 하면 뒤진 쪽이 false 를 받고,
// 호출자가 트랜잭션을 되돌려 프로파일 갱신도 함께 취소한다. priorSpeedMetersPerSecond 는 수단별 사전값(walk·bicycle).
func Apply(ctx context.Context, transaction DB, tripID, userID string, estimates map[string]Estimate,
	priorSpeedMetersPerSecond map[string]float64) (bool, error) {
	var walkSpeedMetersPerSecond, bikeSpeedMetersPerSecond *float64
	for _, mode := range []string{"walk", "bicycle"} {
		estimate, has := estimates[mode]
		if !has || !estimate.OK {
			continue
		}
		speedMetersPerSecond := estimate.SpeedMetersPerSecond
		if mode == "walk" {
			walkSpeedMetersPerSecond = &speedMetersPerSecond
		} else {
			bikeSpeedMetersPerSecond = &speedMetersPerSecond
		}
		_, err := transaction.Exec(ctx,
			`INSERT INTO speed_profiles(user_id, mode, n_trips, sum_speed_mps, speed_mps, updated_at)
			VALUES ($1, $2, 1, $3, $4, now())
			ON CONFLICT (user_id, mode) DO UPDATE SET n_trips = speed_profiles.n_trips + 1,
				sum_speed_mps = speed_profiles.sum_speed_mps + EXCLUDED.sum_speed_mps,
				speed_mps = ($5::float8 * $6::float8 + speed_profiles.sum_speed_mps + EXCLUDED.sum_speed_mps)
					/ ($5::float8 + speed_profiles.n_trips + 1),
				updated_at = now()`,
			userID, mode, speedMetersPerSecond, shrink(priorSpeedMetersPerSecond[mode], speedMetersPerSecond, 1),
			priorTripCount, priorSpeedMetersPerSecond[mode])
		if err != nil {
			return false, err
		}
	}
	tag, err := transaction.Exec(ctx, `UPDATE trips SET ended_at = now(), walk_speed_mps = $2, bike_speed_mps = $3
		WHERE id = $1 AND ended_at IS NULL`, tripID, walkSpeedMetersPerSecond, bikeSpeedMetersPerSecond)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
