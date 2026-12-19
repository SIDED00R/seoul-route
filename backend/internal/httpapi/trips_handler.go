package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/SIDED00R/seoul-route/backend/internal/route"
	"github.com/SIDED00R/seoul-route/backend/internal/speed"
)

// MaxTraceBatch: 한 업로드의 샘플 상한. 앱은 20개(5초 간격 100초)마다 올리므로 재전송 누적을 넉넉히 받는다. 앱 TraceUploader.maxPerRequest 와 같은 값.
// MaxClockSkew: 샘플 ts 가 서버 시각보다 이만큼 넘게 미래면 저장하지 않는다. 궤적 30일 삭제(speed.PurgeOldTraces)가 ts 기준이라
// 미래 ts 는 그만큼 오래 남기 때문. 5분은 휴대폰 시계 오차(보통 수 초)보다 넉넉한 값.
const (
	MaxTraceBatch = 1000
	MaxClockSkew  = 5 * time.Minute
)

// PriorSpeedMetersPerSecond: 수단별 학습 사전값(m/s). 표본에서 재는 이동 중 평균이라 OTP 에 넣는
// route.DefaultWalkSpeedMetersPerSecond/DefaultBikeSpeedMetersPerSecond(평지 최대속도)와 의미가 다르다 — 걷기
// 기본값은 이 값을 route.WalkOTPSpeed 로 바꾼 것이다.
// 자전거는 표본이 0건이라 사전값 3.5 와 기본값 5.0 이 아직 서로 다른 출처다(docs/speed-learning.md).
// cmd/api 의 오래 조용한 trip 마감도 같은 값을 써야 해서 내보낸다.
var PriorSpeedMetersPerSecond = map[string]float64{"walk": 1.2, "bicycle": 3.5}

// handleStartTrip 은 안내 1회를 trip 으로 발급한다. 앱은 이 id 로만 궤적을 올린다.
func (s *Server) handleStartTrip(w http.ResponseWriter, r *http.Request) {
	var id string
	var startedAt time.Time
	err := s.DB.QueryRow(r.Context(), `INSERT INTO trips(user_id) VALUES ($1) RETURNING id, started_at`,
		userIDFrom(r.Context())).Scan(&id, &startedAt)
	if err != nil {
		s.Log.Error("start trip", "err", err)
		writeError(w, http.StatusInternalServerError, "trip 발급 실패")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"trip_id": id, "started_at": startedAt})
}

type traceSample struct {
	Timestamp      time.Time `json:"timestamp"`
	Latitude       float64   `json:"latitude"`
	Longitude      float64   `json:"longitude"`
	AccuracyMeters float64   `json:"accuracy_meters"`
	Mode           string    `json:"mode"`
	Activity       string    `json:"activity"` // 폰 활동 인식 판정(speed.Activities), 없으면 빈 값
	// 앱이 활동 인식에서 받은 원시 판정과 신뢰도 등급(WALKING·IN_VEHICLE·HIGH 등). 진단용이라 값 목록을 검사하지 않고
	// 길이만 본다. 속도 학습은 Activity 만 쓴다.
	ActivityRaw        string `json:"activity_raw"`
	ActivityConfidence string `json:"activity_confidence"`
}

// MaxActivityRawLength 는 activity_raw·activity_confidence 의 최대 길이. 활동 인식 type·confidence 이름(IN_VEHICLE·HIGH)은
// 20자를 넘지 않는다.
const MaxActivityRawLength = 32

// nullIfEmpty 는 빈 문자열을 NULL 로 넣는다(traces 의 선택 열은 NULL 이 "없음").
func nullIfEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// ownTrip 은 trip 이 요청 사용자 것인지와 종료 여부를 돌려준다. 남의 trip 은 404 로 숨긴다.
func (s *Server) ownTrip(w http.ResponseWriter, r *http.Request) (id string, ended bool, ok bool) {
	id = chi.URLParam(r, "id")
	err := s.DB.QueryRow(r.Context(), `SELECT ended_at IS NOT NULL FROM trips WHERE id = $1 AND user_id = $2`,
		id, userIDFrom(r.Context())).Scan(&ended)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusNotFound, "trip 없음")
	case err != nil: // id 가 UUID 형식이 아닐 때도 여기로 온다
		writeError(w, http.StatusNotFound, "trip 없음")
	default:
		ok = true
	}
	return
}

// valid 는 샘플의 필수 값과 수단·활동 이름이 받을 수 있는 것인지 본다. 좌표 범위와 미래 시각은 traceInserts 가 거른다.
func (p traceSample) valid() bool {
	if p.Timestamp.IsZero() || p.AccuracyMeters < 0 {
		return false
	}
	if speed.MaxSpeedMetersPerSecond[p.Mode] == 0 && p.Mode != "transit" ||
		p.Activity != "" && !speed.Activities[p.Activity] {
		return false
	}
	return len(p.ActivityRaw) <= MaxActivityRawLength && len(p.ActivityConfidence) <= MaxActivityRawLength
}

// traceInserts 는 샘플을 INSERT 배치로 만든다. 서울 밖 좌표와 now 보다 MaxClockSkew 넘게 미래인 ts 는 그 샘플만
// 건너뛰고 건너뛴 수를 돌려준다.
func traceInserts(tripID string, samples []traceSample, now time.Time) (*pgx.Batch, int) {
	latest := now.Add(MaxClockSkew)
	batch := &pgx.Batch{}
	skipped := 0
	for _, sample := range samples {
		if sample.Timestamp.After(latest) || sample.Latitude < route.MinLatitude || sample.Latitude > route.MaxLatitude ||
			sample.Longitude < route.MinLongitude || sample.Longitude > route.MaxLongitude {
			skipped++
			continue
		}
		batch.Queue(`INSERT INTO traces(trip_id, ts, lat, lon, accuracy_m, mode, activity, activity_raw, activity_conf)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT DO NOTHING`,
			tripID, sample.Timestamp, sample.Latitude, sample.Longitude, sample.AccuracyMeters, sample.Mode,
			nullIfEmpty(sample.Activity), nullIfEmpty(sample.ActivityRaw), nullIfEmpty(sample.ActivityConfidence))
	}
	return batch, skipped
}

// handleUploadTraces 는 샘플 배치를 저장한다. (trip_id, ts) 가 같은 행은 무시하므로 앱이 실패분을 재전송해도 된다.
func (s *Server) handleUploadTraces(w http.ResponseWriter, r *http.Request) {
	id, ended, ok := s.ownTrip(w, r)
	if !ok {
		return
	}
	if ended {
		writeError(w, http.StatusConflict, "종료된 trip")
		return
	}
	var body struct {
		Samples []traceSample `json:"samples"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "요청 본문 오류")
		return
	}
	if len(body.Samples) == 0 || len(body.Samples) > MaxTraceBatch {
		writeError(w, http.StatusBadRequest, "samples 는 1~1000개")
		return
	}
	for _, sample := range body.Samples {
		if !sample.valid() {
			writeError(w, http.StatusBadRequest,
				"샘플 오류(timestamp·accuracy_meters·mode walk/bicycle/transit·"+
					"activity walk/bicycle/vehicle/still/unknown)")
			return
		}
	}
	batch, skipped := traceInserts(id, body.Samples, time.Now())
	if batch.Len() > 0 {
		if err := s.DB.SendBatch(r.Context(), batch).Close(); err != nil {
			s.Log.Error("upload traces", "trip", id, "err", err)
			writeError(w, http.StatusInternalServerError, "저장 실패")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"accepted": batch.Len(), "skipped": skipped})
}

// handleEndTrip 은 trip 을 닫고 궤적으로 수단별 속도를 내 사용자 프로파일에 수축 반영한다. 두 번 부르면 409.
func (s *Server) handleEndTrip(w http.ResponseWriter, r *http.Request) {
	id, ended, ok := s.ownTrip(w, r)
	if !ok {
		return
	}
	if ended {
		writeError(w, http.StatusConflict, "이미 종료된 trip")
		return
	}
	ctx := r.Context()
	userID := userIDFrom(ctx)
	samples, err := speed.LoadSamples(ctx, s.DB, id)
	if err != nil {
		s.Log.Error("end trip query", "err", err)
		writeError(w, http.StatusInternalServerError, "종료 실패")
		return
	}
	estimates := speed.TripSpeeds(samples)
	closed, err := s.closeTrip(ctx, id, userID, estimates)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "종료 실패")
		return
	}
	if !closed {
		writeError(w, http.StatusConflict, "이미 종료된 trip")
		return
	}
	profile, err := s.speedProfile(r)
	if err != nil {
		s.Log.Error("profile read", "err", err)
		writeError(w, http.StatusInternalServerError, "종료 실패")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"trip_id": id, "samples": len(samples), "trip": tripSummary(estimates), "profile": profile})
}

// tripSummary 는 이번 trip 에서 수단별로 잰 것을 응답 형태로 만든다.
func tripSummary(estimates map[string]speed.Estimate) map[string]any {
	out := map[string]any{}
	for _, mode := range []string{"walk", "bicycle"} {
		estimate, has := estimates[mode]
		entry := map[string]any{"pairs": estimate.PairCount, "mismatch": estimate.MismatchCount,
			"used": has && estimate.OK}
		if has && estimate.PairCount > 0 { // 활동 불일치로만 채워진 수단은 속도가 없다(MismatchCount 만 보고)
			entry["speed_mps"] = estimate.SpeedMetersPerSecond
		}
		out[mode] = entry
	}
	return out
}

// closeTrip 은 한 트랜잭션에서 프로파일 반영과 종료를 한다. 이미 닫힌 trip 이면 false 다.
func (s *Server) closeTrip(ctx context.Context, id, userID string, estimates map[string]speed.Estimate) (bool, error) {
	transaction, err := s.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer transaction.Rollback(ctx)
	// 프로파일 반영과 종료는 speed.Apply 가 한다 — 오래 조용한 trip 을 자동으로 닫는 speed.CloseStaleTrips 와
	// 같은 계산을 쓰게 한 곳에 뒀다. ended_at IS NULL 조건이 종료 권한이라, 같은 trip 의 /end 가 겹치면(앱 타임아웃
	// 뒤 재시도) 뒤진 쪽은 false 를 받고 프로파일 갱신까지 롤백된다 — ownTrip 의 사전 검사는 트랜잭션 밖이라 이를
	// 막지 못한다.
	closed, err := speed.Apply(ctx, transaction, id, userID, estimates, PriorSpeedMetersPerSecond)
	if err != nil {
		s.Log.Error("end trip apply", "err", err)
		return false, err
	}
	if !closed {
		return false, nil
	}
	return true, transaction.Commit(ctx)
}

// handleGetSpeed: GET /users/me/speed. 수단별 {speed_mps, trip_count, prior_mps}. 표본이 없으면 speed_mps = prior_mps.
func (s *Server) handleGetSpeed(w http.ResponseWriter, r *http.Request) {
	profile, err := s.speedProfile(r)
	if err != nil {
		s.Log.Error("profile read", "err", err)
		writeError(w, http.StatusInternalServerError, "조회 실패")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) speedProfile(r *http.Request) (map[string]any, error) {
	out := map[string]any{}
	for mode, priorSpeedMetersPerSecond := range PriorSpeedMetersPerSecond {
		out[mode] = map[string]any{"speed_mps": priorSpeedMetersPerSecond, "trip_count": 0,
			"prior_mps": priorSpeedMetersPerSecond}
	}
	rows, err := s.DB.Query(r.Context(),
		`SELECT mode, n_trips, speed_mps FROM speed_profiles WHERE user_id = $1 AND speed_mps IS NOT NULL`,
		userIDFrom(r.Context()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mode string
		var tripCount int
		var speedMetersPerSecond float64
		if err := rows.Scan(&mode, &tripCount, &speedMetersPerSecond); err != nil {
			return nil, err
		}
		out[mode] = map[string]any{"speed_mps": speedMetersPerSecond, "trip_count": tripCount,
			"prior_mps": PriorSpeedMetersPerSecond[mode]}
	}
	return out, rows.Err()
}
