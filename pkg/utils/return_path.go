package utils

import (
	"net/url"
	"strings"
)

const maxReturnPath = 500

// ReturnPath는 로그인한 뒤 돌아갈 주소를 확인한다. 이 사이트 안의 화면이 아니면 빈 글자를 돌려준다.
// 다른 사이트로 보내는 데 쓰이지 않도록 "//"와 "/\"로 시작하는 주소도 받지 않는다.
// 웹의 app/utils/returnPath.ts와 규칙이 같아야 한다.
func ReturnPath(raw string) string {
	if len(raw) < 2 || len(raw) > maxReturnPath || raw[0] != '/' || raw[1] == '/' {
		return ""
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] <= ' ' || raw[i] > '~' || raw[i] == '\\' {
			return ""
		}
	}
	target, err := url.Parse(raw)
	if err != nil || target.Host != "" || target.Scheme != "" {
		return ""
	}
	// 로그인 화면으로 되돌아오면 제자리를 맴돈다.
	if target.Path == "/auth" || strings.HasPrefix(target.Path, "/auth/") {
		return ""
	}
	return raw
}
