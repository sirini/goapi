package gnuboard

import (
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

// report는 여러 작업이 함께 쓰는 결과 기록이다. 경고는 파일에 모두 남기고 화면에는 앞의 몇 개만 보인다.
type report struct {
	mu       sync.Mutex
	log      io.Writer
	screen   io.Writer
	shown    int
	warnings int

	missingFiles, brokenPhotos, promoted, inlineImages, attachments atomic.Int64
}

const shownWarnings = 20

func (r *report) warn(format string, values ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warnings++
	line := fmt.Sprintf(format, values...)
	if r.log != nil {
		fmt.Fprintln(r.log, "[주의] "+line)
	}
	if r.shown < shownWarnings && r.screen != nil {
		r.shown++
		fmt.Fprintln(r.screen, "  ⚠️ "+line)
	}
}

func (r *report) say(format string, values ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	line := fmt.Sprintf(format, values...)
	if r.log != nil {
		fmt.Fprintln(r.log, line)
	}
	if r.screen != nil {
		fmt.Fprintln(r.screen, line)
	}
}

// comma는 세 자리마다 쉼표를 넣는다.
func comma(number int) string {
	text := fmt.Sprint(number)
	for at := len(text) - 3; at > 0; at -= 3 {
		text = text[:at] + "," + text[at:]
	}
	return text
}
