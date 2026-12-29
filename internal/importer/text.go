package importer

import (
	"strings"
	"unicode/utf8"

	"github.com/sirini/goapi/pkg/utils"
)

// CutEscaped는 이스케이프한 뒤에도 max 글자를 넘지 않게 자른다. &amp; 가운데가 잘리지 않는다.
func CutEscaped(text string, max int) string {
	text = strings.TrimSpace(text)
	for limit := max; ; limit-- {
		escaped := utils.Escape(utils.CutString(text, limit))
		if utf8.RuneCountInString(escaped) <= max {
			return escaped
		}
	}
}

// GuestLine은 비회원이 쓴 글 맨 위에 남기는 이름이다.
func GuestLine(name string) string {
	return "<p><strong>" + CutEscaped(name, 60) + "</strong> (비회원)</p>"
}
