package seoulbus

import (
	"os"
	"path/filepath"
)

// writeAtomic 은 같은 폴더의 임시 파일에 다 쓴 뒤 이름을 바꿔 path 를 바꾼다. 쓰는 도중 끊기거나 실패하면 이전 파일이
// 그대로 남는다(남은 임시 파일은 읽는 곳이 없다).
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
