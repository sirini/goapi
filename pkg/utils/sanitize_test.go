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
		`<img src="/upload/images/a.webp" data-align="center" style="width: 50%;">`,
		`<div data-youtube-video=""><iframe src="https://www.youtube-nocookie.com/embed/abc" width="640"></iframe></div>`,
		`<table style="min-width: 50px;"><colgroup><col style="width: 120px;"></colgroup><tbody><tr><th colspan="2" rowspan="1" colwidth="120,80"><p>x</p></th></tr></tbody></table>`,
		`<ol start="3"><li><p>x</p></li></ol>`,
		`<figure data-align="center"><img src="/upload/images/a.webp" width="2048" height="1365"><figcaption>설명 <a href="/x">출처</a></figcaption></figure>`,
		`<div data-photo-row="2"><img src="/upload/images/a.webp"><img src="/upload/images/b.webp"></div>`,
		`<details><summary>더 보기</summary><p>x</p></details>`,
		`<div data-callout="warn"><p>x</p></div>`,
		`<div data-item-card=""><a href="/item/a"><strong>x</strong></a></div>`,
	} {
		if out := Sanitize(input); out != input {
			t.Errorf("Sanitize(%q) = %q", input, out)
		}
	}
}
