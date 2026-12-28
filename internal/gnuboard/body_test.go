package gnuboard

import (
	"strings"
	"testing"
)

func TestConvertKeepsWhatGnuboardShowed(t *testing.T) {
	for _, item := range []struct{ name, content, option, want string }{
		{"글자만", "첫 줄\n둘째 <b>줄</b>\n\n새 문단", "", "<p>첫 줄<br>둘째 &lt;b&gt;줄&lt;/b&gt;</p><p>새 문단</p>"},
		{"글자로 쓴 기호", "A &amp; B &lt;c&gt;", "", "<p>A &amp; B &lt;c&gt;</p>"},
		{"링크 뒤의 문장부호", "보기: https://example.com/a?b=1&c=2.", "", `<p>보기: <a href="https://example.com/a?b=1&amp;c=2" target="_blank">https://example.com/a?b=1&amp;c=2</a>.</p>`},
		{"자동 줄바꿈", "<b>굵게</b>\r\n다음", "html2", "<b>굵게</b><br/>다음"},
		{"자동 줄바꿈이 아닌 HTML", "<p>하나</p>\n<p>둘</p>", "html1,secret", "<p>하나</p>\n<p>둘</p>"},
		{"닫지 않은 태그", "<div><b>굵게", "html1", "<div><b>굵게</b></div>"},
		{"남는 닫는 태그", "가</div></div>나", "html1", "가나"},
		{"옛 태그", `<font color="red" size="5">글</font><center>가운데</center><u>밑줄</u>`, "html1",
			`<span style="color:red;font-size:1.5em">글</span><div style="text-align:center">가운데</div><span style="text-decoration:underline">밑줄</span>`},
		{"정렬", `<p align="center">가</p>`, "html1", `<p style="text-align:center">가</p>`},
		{"사진 너비", `<img src="https://example.com/a.jpg" width="300">`, "html1", `<img src="https://example.com/a.jpg" style="width:300px;max-width:100%"/>`},
		{"플래시 유튜브", `<object><param name="movie" value="http://www.youtube.com/v/dQw4w9WgXcQ&hl=ko"><embed src="http://www.youtube.com/v/dQw4w9WgXcQ&hl=ko"></object>`, "html1",
			`<iframe src="https://www.youtube.com/embed/dQw4w9WgXcQ" width="640" height="360" allowfullscreen=""></iframe>`},
		{"동영상", `<video><source src="https://example.com/a.mp4"></video>`, "html1", `<a href="https://example.com/a.mp4" target="_blank">동영상 보기</a>`},
		{"실행되는 코드", `<img src="javascript:alert(1)"><p onclick="alert(1)">글</p><script>alert(1)</script><a href="javascript:alert(1)">링크</a>`, "html1", `<p>글</p>링크`},
	} {
		if got := (&body{}).convert(item.content, item.option); got != item.want {
			t.Errorf("%s:\n got %q\nwant %q", item.name, got, item.want)
		}
	}
}

func TestConvertSurvivesDeepNesting(t *testing.T) {
	got := (&body{}).convert(strings.Repeat("<div>", 3000)+"남은 글", "html1")
	if !strings.Contains(got, "남은 글") {
		t.Fatalf("text was lost: %.80q", got)
	}
}

func TestAssetPathStaysInsideContentFolders(t *testing.T) {
	for address, want := range map[string]string{
		"/data/editor/1802/abc.jpg":                      "editor/1802/abc.jpg",
		"https://old.example.com/g5/data/file/a/b.jpg?1": "file/a/b.jpg",
		"../data/editor/a%20b.jpg":                       "editor/a b.jpg",
		"data/cheditor4/1.gif":                           "cheditor4/1.gif",
		"/data/dbconfig.php":                             "",
		"/data/session/sess_1":                           "",
		"/data/editor/../dbconfig.php":                   "",
		"/data/editor/%2e%2e/%2e%2e/etc/passwd":          "",
		"javascript:/data/editor/a.jpg":                  "",
		"https://example.com/photo.jpg":                  "",
	} {
		if got := assetPath(address); got != want {
			t.Errorf("assetPath(%q) = %q, want %q", address, got, want)
		}
	}
}

func TestParseConfigReadsBothQuotes(t *testing.T) {
	values := parseConfig("<?php\ndefine('G5_MYSQL_PASSWORD', 'a\\'b\\\\c');\n  define(\"G5_MYSQL_DB\", \"my_db\");\n// define('G5_MYSQL_USER', 'no');\n")
	if values["G5_MYSQL_PASSWORD"] != `a'b\c` || values["G5_MYSQL_DB"] != "my_db" || values["G5_MYSQL_USER"] != "" {
		t.Fatalf("%q", values)
	}
}

func TestCutEscapedNeverSplitsAnEntity(t *testing.T) {
	if got := cutEscaped(strings.Repeat("&", 10), 12); got != "&amp;&amp;" {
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
