package importer

import (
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
