package utils

import (
	"strings"
	"testing"
)

func TestReturnPath(t *testing.T) {
	for _, path := range []string{"/board/free/12", "/board/free/12?page=2#comment-3", "/board/free/search/tag/%ED%82%A4/1", "/author/1"} {
		if got := ReturnPath(path); got != path {
			t.Errorf("ReturnPath(%q) = %q", path, got)
		}
	}
	for _, path := range []string{"", "/", "board/1", "//evil.example", "/\\evil.example", "/a\\b", "https://evil.example/", "javascript:alert(1)",
		"/auth", "/auth/login?redirect=/", "/%61uth/login", "/board\r\nSet-Cookie: a=b", "/board/키보드", "/" + strings.Repeat("a", 500)} {
		if got := ReturnPath(path); got != "" {
			t.Errorf("ReturnPath(%q) = %q, want empty", path, got)
		}
	}
}
