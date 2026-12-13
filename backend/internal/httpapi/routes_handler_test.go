package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

func TestHandlePlan(t *testing.T) {
	server, pool := testServer(t)
	server.Planner = &route.Planner{OTP: okOTP{}}
	handler := server.Router()

	// 학습된 속도는 이동 중 평균이라 OTP 에는 평지 최대속도로 바꿔 넣는다(걷기 ÷0.973, 자전거 ÷0.89).
	t.Run("learned_speeds_convert_to_otp_speeds", func(t *testing.T) {
		token, userID := login(t, handler, pool, "")
		if _, err := pool.Exec(context.Background(),
			`INSERT INTO speed_profiles(user_id, mode, n_trips, speed_mps) VALUES ($1,'bicycle',3,3.6),($1,'walk',3,1.4)`,
			userID); err != nil {
			t.Fatalf("프로파일 저장: %v", err)
		}
		recorder, out := do(t, handler, http.MethodPost, "/routes/plan",
			`{"origin":{"latitude":37.5547,"longitude":126.9707},`+
				`"destination":{"latitude":37.4979,"longitude":127.0276}}`, token)
		if recorder.Code != http.StatusOK || out["walk_speed_mps"] != 1.4388489208633093 ||
			out["bike_speed_mps"] != 4.044943820224719 {
			t.Fatalf("code=%d walk=%v bike=%v, want 200 1.4388489208633093 4.044943820224719",
				recorder.Code, out["walk_speed_mps"], out["bike_speed_mps"])
		}
	})
}
