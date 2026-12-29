package fastexit

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func escalatorPageBody(rows ...string) string {
	return fmt.Sprintf(`{"tbTrfcEscalInstlPrst":{"RESULT":{"CODE":"INFO-000","MESSAGE":"정상 처리되었습니다"},`+
		`"row":[%s]}}`, strings.Join(rows, ","))
}

// fullEscalatorPageBody 는 한 쪽(1,000행)을 꽉 채운 에스컬레이터 응답이다.
func fullEscalatorPageBody() string {
	rows := make([]string, 1000)
	for i := range rows {
		rows[i] = `{"ESCAL_NO":"1"}`
	}
	return escalatorPageBody(rows...)
}

func TestFetchEscalators(t *testing.T) {
	// 오류가 HTTP 200 으로 오는 봉투 세 가지를 전부 막는지.
	envelopes := []struct{ name, body string }{
		{"top_level_result_error_returns_error", `{"RESULT":{"CODE":"ERROR-500","MESSAGE":"서버 오류입니다"}}`},
		{"flat_code_error_returns_error", `{"CODE":"ERROR-334","MESSAGE":"요청 범위 오류"}`},
		{"wrapped_result_error_returns_error",
			`{"tbTrfcEscalInstlPrst":{"RESULT":{"CODE":"ERROR-600","MESSAGE":"DB 오류"}}}`},
	}
	for _, testCase := range envelopes {
		t.Run(testCase.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, testCase.body)
			}))
			defer upstream.Close()
			rows, err := FetchEscalators(upstream.Client(), upstream.URL, "secret-key")
			if err == nil || strings.Contains(err.Error(), "secret-key") {
				t.Errorf("rows=%d err=%v, want error without key", len(rows), err)
			}
		})
	}

	// INFO-200 은 오류가 아니라 "범위 밖 = 빈 페이지" 다. 전체 행수가 정확히 1,000의 배수면 마지막 쪽에서 이걸 받는다.
	t.Run("info_200_after_full_page_returns_collected_rows", func(t *testing.T) {
		bodies := []string{fullEscalatorPageBody(),
			`{"RESULT":{"CODE":"INFO-200","MESSAGE":"해당하는 데이터가 없습니다."}}`}
		calls := 0
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, bodies[calls])
			calls++
		}))
		defer upstream.Close()
		rows, err := FetchEscalators(upstream.Client(), upstream.URL, "k")
		if err != nil || len(rows) != 1000 {
			t.Fatalf("rows=%d err=%v, want 1000 rows and nil", len(rows), err)
		}
	})
}
