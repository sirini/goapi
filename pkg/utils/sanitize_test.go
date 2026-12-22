package utils

import (
	"strings"
	"testing"
)

func TestSanitizeRemovesExecutableURLs(t *testing.T) {
	for _, input := range []string{
		`<a href="javascript:alert(1)">x</a>`,
		`<a href=" JaVaScRiPt:alert(1)">x</a>`,
		`<a href="data:text/html,<script>alert(1)</script>">x</a>`,
		`<img src="javascript:alert(1)" onerror="alert(1)">`,
		`<iframe src="javascript:alert(1)"></iframe>`,
		`<iframe src="data:text/html,x"></iframe>`,
		`<iframe src="/upload/attachments/a.html"></iframe>`,
	} {
		out := strings.ToLower(Sanitize(input))
		if strings.Contains(out, "script:") || strings.Contains(out, "data:") || strings.Contains(out, "onerror") || strings.Contains(out, "<iframe src") {
			t.Errorf("Sanitize(%q) = %q", input, out)
		}
	}
}

func TestSanitizeKeepsEditorContent(t *testing.T) {
	for _, input := range []string{
		`<a href="https://example.com/a" target="_blank">x</a>`,
		`<a href="mailto:a@example.com">x</a>`,
		`<a href="/board/free/1">x</a>`,
		`<a href="#anchor">x</a>`,
		`<img src="/upload/images/2026/01/01/a.webp">`,
		`<img src="data:image/png;base64,iVBORw0KGgo=">`,
		`<iframe src="https://www.youtube-nocookie.com/embed/abc?controls=0" width="640"></iframe>`,
		`<p style="text-align: center">x</p>`,
	} {
		if out := Sanitize(input); out != input {
			t.Errorf("Sanitize(%q) = %q", input, out)
		}
	}
}
