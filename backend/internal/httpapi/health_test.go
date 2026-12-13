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
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server := freshServer(base)
			server.OTPURL = fixedServer(t, testCase.body, nil)
			if recorder, out := do(t, server.Router(), http.MethodGet, "/health", "", ""); out["otp"] != testCase.want {
				t.Fatalf("code=%d body=%v, want otp=%s", recorder.Code, out, testCase.want)
			}
		})
	}
}
