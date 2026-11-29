package seoulbus

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// 다시 받은 응답은 임시 파일을 거쳐 바꾼다(writeAtomic). 캐시 파일이 열려 있어 바꾸지 못하면 오류이고 이전 내용이
// 그대로다 — 그 자리에 바로 덮어썼다면 잘려 새 내용이 된다(Windows 에서 Go 는 FILE_SHARE_DELETE 없이 연다).
func TestRefetchWritesThroughTempFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "stops_100.json")
	old := `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[{"seq":"1","stationNm":"OLD"}]}}`
	if err := os.WriteFile(p, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	c := clientReturning(dir, http.StatusOK,
		`{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[{"seq":"1","stationNm":"NEW"}]}}`)
	c.Refetch = true
	_, err = c.StopsByRoute("100")
	f.Close()
	if err == nil {
		t.Fatal("열린 캐시 파일을 바꿨는데 오류가 없다")
	}
	if b, _ := os.ReadFile(p); string(b) != old {
		t.Fatalf("실패했는데 내용이 바뀌었다: %s", b)
	}
}
