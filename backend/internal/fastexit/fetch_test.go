package fastexit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func pageBody(total int, items ...string) string {
	return fmt.Sprintf(`{"response":{"header":{"resultCode":"00","resultMsg":"NORMAL_CODE"},`+
		`"body":{"items":{"item":[%s]},"totalCount":%d}}}`, strings.Join(items, ","), total)
}

func TestFetch(t *testing.T) {
	t.Run("pages_until_total_count_collected", checkFetchPagesUntilTotalCountCollected)
	t.Run("non_00_result_code_returns_error", checkFetchNon00ResultCodeReturnsError)
	t.Run("zero_rows_returns_error", checkFetchZeroRowsReturnsError)
	t.Run("connection_error_omits_key_and_url", checkFetchConnectionErrorOmitsKeyAndURL)
}

func checkFetchPagesUntilTotalCountCollected(t *testing.T) {
	bodies := map[string]string{
		"1": pageBody(3, `{"stnNm":"사당"}`, `{"stnNm":"방배"}`),
		"2": pageBody(3, `{"stnNm":"서울역"}`),
	}
	var pages []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("serviceKey") != "k+/=" || query.Get("dataType") != "JSON" || query.Get("numOfRows") != "1000" {
			t.Errorf("query = %v", query)
		}
		pages = append(pages, query.Get("pageNo"))
		fmt.Fprint(w, bodies[query.Get("pageNo")])
	}))
	defer upstream.Close()
	rows, err := Fetch(upstream.Client(), upstream.URL, "k+/=")
	if err != nil {
		t.Fatal(err)
	}
	want := []json.RawMessage{json.RawMessage(`{"stnNm":"사당"}`), json.RawMessage(`{"stnNm":"방배"}`),
		json.RawMessage(`{"stnNm":"서울역"}`)}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("rows = %s, want %s", rows, want)
	}
	if !reflect.DeepEqual(pages, []string{"1", "2"}) {
		t.Errorf("pages = %v, want [1 2]", pages)
	}
}

func checkFetchNon00ResultCodeReturnsError(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"response":{"header":{"resultCode":"22","resultMsg":"LIMITED"},"body":{}}}`)
	}))
	defer upstream.Close()
	if rows, err := Fetch(upstream.Client(), upstream.URL, "secret-key"); err == nil {
		t.Errorf("Fetch = %s, nil; want error", rows)
	}
}

// 0행을 그대로 주면 cmd/fastexit 이 쓰던 자료를 빈 파일로 덮어쓴다.
func checkFetchZeroRowsReturnsError(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, pageBody(0))
	}))
	defer upstream.Close()
	if rows, err := Fetch(upstream.Client(), upstream.URL, "k"); err == nil {
		t.Errorf("Fetch = %s, nil; want error", rows)
	}
}

func checkFetchConnectionErrorOmitsKeyAndURL(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	upstream.Close()
	_, err := Fetch(upstream.Client(), upstream.URL, "secret-key")
	if err == nil || strings.Contains(err.Error(), "secret-key") || strings.Contains(err.Error(), "serviceKey") {
		t.Errorf("err = %v, want error without key or URL", err)
	}
}

func escPage(rows ...string) string {
	return fmt.Sprintf(`{"tbTrfcEscalInstlPrst":{"RESULT":{"CODE":"INFO-000","MESSAGE":"정상 처리되었습니다"},`+
		`"row":[%s]}}`, strings.Join(rows, ","))
}

// fullEscPage 는 한 쪽(1,000행)을 꽉 채운 에스컬레이터 응답이다.
func fullEscPage() string {
	rows := make([]string, 1000)
	for i := range rows {
		rows[i] = `{"ESCAL_NO":"1"}`
	}
	return escPage(rows...)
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
		bodies := []string{fullEscPage(), `{"RESULT":{"CODE":"INFO-200","MESSAGE":"해당하는 데이터가 없습니다."}}`}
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
