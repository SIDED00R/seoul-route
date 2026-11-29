package seoulbus

import (
	"os"
	"path/filepath"
	"testing"
)

// 바꾸기에 실패하면 이전 파일이 그대로다. Windows 에서 Go 는 파일을 FILE_SHARE_DELETE 없이 열어, 열려 있는 파일로는
// 이름을 바꿀 수 없다(덮어쓰기 열기는 된다 — os.WriteFile 이었다면 잘려 나간다).
func TestWriteAtomicKeepsOldFileOnFailure(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "stops_1.json")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	err = writeAtomic(p, []byte("new"))
	f.Close()
	if err == nil {
		t.Fatal("열린 파일을 바꿨는데 오류가 없다")
	}
	if b, _ := os.ReadFile(p); string(b) != "old" {
		t.Fatalf("실패했는데 내용이 바뀌었다: %q", b)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("임시 파일이 남았다: %v", entries)
	}
}
