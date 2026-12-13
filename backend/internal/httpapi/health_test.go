package httpapi

import (
	"net/http"
	"testing"
)

// otpAlive 는 200 이어도 GraphQL 정상 본문이 아니면 실패해야 한다.
func TestOTPAlive(t *testing.T) {
	base, _ := testServer(t)
	cases := []struct {
		name, body, want string
	}{
		{"graphql_typename_reports_ok", `{"data":{"__typename":"QueryType"}}`, "ok"},
		{"graphql_errors_report_fail", `{"errors":[{"message":"Validation error"}]}`, "fail"},
		{"html_body_reports_fail", `<html>oops</html>`, "fail"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := freshServer(base)
			s.OTPURL = fixedServer(t, tc.body, nil)
			if rr, out := do(t, s.Router(), http.MethodGet, "/health", "", ""); out["otp"] != tc.want {
				t.Fatalf("code=%d body=%v, want otp=%s", rr.Code, out, tc.want)
			}
		})
	}
}
