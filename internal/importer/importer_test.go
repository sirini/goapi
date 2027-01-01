package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCutEscapedNeverSplitsAnEntity(t *testing.T) {
	if got := CutEscaped(strings.Repeat("&", 10), 12); got != "&amp;&amp;" {
		t.Fatalf("%q", got)
	}
}

func TestPhotoWorkersFitInMemory(t *testing.T) {
	for available, want := range map[uint64]int{0: 2, 300 << 20: 1, 1 << 30: 2, 16 << 30: 32} {
		if got := photoWorkers(available); got != want {
			t.Errorf("%d bytes: %d workers, want %d", available, got, want)
		}
	}
	if availableMemory() == 0 {
		t.Skip("no /proc/meminfo")
	}
}

// 공격받은 적이 있는 사이트에 남은 링크를 따라가 서버의 다른 파일을 공개 폴더로 복사하면 안 된다.
func TestSourceFileStaysInsideTheFolder(t *testing.T) {
	outside, real := t.TempDir(), t.TempDir()
	root := filepath.Join(t.TempDir(), "uploads")
	for _, name := range []string{filepath.Join(outside, "secret.txt"), filepath.Join(real, "a.txt")} {
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// 폴더 자체가 다른 디스크를 가리키는 링크인 것은 괜찮다.
	for link, target := range map[string]string{root: real, filepath.Join(real, "leak.txt"): filepath.Join(outside, "secret.txt"), filepath.Join(real, "dir"): outside, filepath.Join(real, "same.txt"): "a.txt"} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	w := &Writer{DataDir: root}
	for name, want := range map[string]bool{"a.txt": true, "same.txt": true, "leak.txt": false, "dir/secret.txt": false, "../" + filepath.Base(outside) + "/secret.txt": false, "": false, "none.txt": false} {
		if got := w.Exists(name); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
}
