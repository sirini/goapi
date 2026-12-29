package importer

import (
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

// Report는 여러 작업이 함께 쓰는 결과 기록이다. 경고는 파일에 모두 남기고 화면에는 앞의 몇 개만 보인다.
type Report struct {
	mu       sync.Mutex
	Log      io.Writer
	Screen   io.Writer
	shown    int
	warnings int

	MissingFiles, BrokenPhotos, Promoted, InlineImages, Attachments atomic.Int64
}

const shownWarnings = 20

func (r *Report) Warn(format string, values ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warnings++
	line := fmt.Sprintf(format, values...)
	if r.Log != nil {
		fmt.Fprintln(r.Log, "[주의] "+line)
	}
	if r.shown < shownWarnings && r.Screen != nil {
		r.shown++
		fmt.Fprintln(r.Screen, "  ⚠️ "+line)
	}
}

func (r *Report) Say(format string, values ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	line := fmt.Sprintf(format, values...)
	if r.Log != nil {
		fmt.Fprintln(r.Log, line)
	}
	if r.Screen != nil {
		fmt.Fprintln(r.Screen, line)
	}
}

// Comma는 세 자리마다 쉼표를 넣는다.
func Comma(number int) string {
	text := fmt.Sprint(number)
	for at := len(text) - 3; at > 0; at -= 3 {
		text = text[:at] + "," + text[at:]
	}
	return text
}
