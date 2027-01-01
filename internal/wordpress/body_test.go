package wordpress

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/pkg/utils"
)

func testPlan(t *testing.T, files ...string) *plan {
	t.Helper()
	root := t.TempDir()
	for _, name := range files {
		target := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &plan{src: &importer.Source{DataDir: root}, hosts: map[string]bool{"blog.example.com": true}, patterns: map[uint32]string{9: "<!-- wp:paragraph --><p>함께 쓰는 글</p><!-- /wp:paragraph -->"},
		files:    map[uint32]picture{1: {file: "a.jpg", alt: "가 & 나"}, 2: {file: "b.jpg", caption: "설명 <em>둘</em>"}, 3: {file: "c.jpg"}, 4: {file: "d.jpg"}, 5: {file: "doc.pdf"}},
		children: map[uint32][]uint32{77: {3, 4}}}
}

func convertText(p *plan, post uint32, content string) string {
	text, plain := p.expand(content, post)
	body := importer.Body{Asset: func(address string, _ bool) (string, bool) {
		source := p.uploadPath(address)
		return "/upload/" + source, source != "" && p.exists(source)
	}}
	return strings.TrimSpace(utils.Sanitize(body.Rewrite(p.tidy(text, plain))))
}

func TestBodyBecomesNuboContent(t *testing.T) {
	p := testPlan(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "doc.pdf", "2024/05/big.jpg", "2024/05/big-300x200.jpg", "2024/05/wide.jpg", "2024/05/wide-scaled.jpg", "2024/05/sq-150x150.jpg", "2024/05/sq.jpg", "한글.jpg")
	for _, c := range []struct{ name, from, want string }{
		{"빈 줄은 문단, 줄바꿈은 br", "첫 줄\n둘째 줄\r\n\r\n다음 <b>문단\n끝</b>\n\n\n", "<p>첫 줄<br/>둘째 줄</p><p>다음 <b>문단<br/>끝</b></p>"},
		{"제목과 목록 사이의 줄은 문단이 아니다", "<h2>제목</h2>\n글\n<ul>\n<li>하나</li>\n</ul>\n끝", "<h2>제목</h2><p>글</p><ul>\n<li>하나</li>\n</ul><p>끝</p>"},
		{"이미 있는 br에는 더하지 않는다", "가<br />\n나", "<p>가<br/>나</p>"},
		{"코드의 줄은 그대로", "<pre>a\n\nb</pre>\n\n글", "<pre>a\n\nb</pre><p>글</p>"},
		{"인용 안의 문단", "<blockquote>가\n\n나</blockquote>", "<blockquote><p>가</p><p>나</p></blockquote>"},
		{"줄여 둔 사진은 원본으로, 고른 너비는 지킨다", `<a href="https://blog.example.com/wp-content/uploads/2024/05/big.jpg"><img class="alignleft size-medium wp-image-3" src="http://blog.example.com/wp-content/uploads/2024/05/big-300x200.jpg" alt="산" width="300" height="200" /></a>`,
			`<img src="/upload/2024/05/big.jpg" alt="산" data-align="left" style="width:300px;max-width:100%"/>`},
		{"큰 사진의 너비는 화면에 맡긴다", `<img src="/wp-content/uploads/2024/05/wide-1024x683.jpg" width="1024" height="683">`, `<img src="/upload/2024/05/wide-scaled.jpg"/>`},
		{"잘라 낸 사진은 그대로", `<img src="/wp-content/uploads/2024/05/sq-150x150.jpg">`, `<img src="/upload/2024/05/sq-150x150.jpg" style="width:150px;max-width:100%"/>`},
		{"설명이 붙은 사진", "앞\n\n[caption id=\"attachment_3\" align=\"aligncenter\" width=\"1024\"]<img src=\"/wp-content/uploads/a.jpg\" /> 바다 <a href=\"https://x.example\">링크</a>[/caption]\n뒤",
			`<p>앞</p><figure data-align="center"><img src="/upload/a.jpg" data-align="center"/><figcaption>바다 <a href="https://x.example">링크</a></figcaption></figure><p>뒤</p>`},
		{"사진첩", `[gallery columns="2" ids="1,2,5,404"]`, `<div data-photo-row="2"><img src="/upload/a.jpg" alt="가 &amp; 나"/><figure><img src="/upload/b.jpg" alt=""/><figcaption>설명 <em>둘</em></figcaption></figure></div>`},
		{"번호를 적지 않은 사진첩은 그 글에 올린 사진", "[gallery]", `<div data-photo-row="2"><img src="/upload/c.jpg" alt=""/><img src="/upload/d.jpg" alt=""/></div>`},
		{"유튜브 주소만 있는 줄", "보세요\n\nhttps://youtu.be/dQw4w9WgXcQ?t=3\n\n끝", `<p>보세요</p><div data-youtube-video=""><iframe src="https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ" width="640" height="360" allowfullscreen="true"></iframe></div><p>끝</p>`},
		{"남의 사이트 사진은 그대로", `<img src="https://other.example/wp-content/uploads/a9.jpg">`, `<img src="https://other.example/wp-content/uploads/a9.jpg"/>`},
		{"젯팩이 보여 주던 사진", `<img src="https://i2.wp.com/blog.example.com/wp-content/uploads/a.jpg?resize=300%2C200&#038;ssl=1">`, `<img src="/upload/a.jpg"/>`},
		{"한글 이름", `<img src="/wp-content/uploads/%ED%95%9C%EA%B8%80.jpg">`, `<img src="/upload/%ED%95%9C%EA%B8%80.jpg"/>`},
		{"그냥 쓴 대괄호", "[공지] 읽어 주세요", "<p>[공지] 읽어 주세요</p>"},
		{"페이지 빌더의 틀", `[vc_row][vc_column width="1/2"]글[/vc_column][/vc_row]`, "<p>글</p>"},
		{"소리와 영상", `[audio mp3="/wp-content/uploads/doc.pdf"][/audio]`, `<a href="/upload/doc.pdf" target="_blank">소리 듣기</a>`},

		{"블록: 문단과 사진", "<!-- wp:paragraph -->\n<p>글\n이어서</p>\n<!-- /wp:paragraph -->\n\n<!-- wp:image {\"id\":3,\"sizeSlug\":\"large\"} -->\n<figure class=\"wp-block-image aligncenter size-large is-resized\"><img src=\"https://blog.example.com/wp-content/uploads/2024/05/wide-1024x683.jpg\" alt=\"넓은\" class=\"wp-image-3\" style=\"object-fit:cover;width:420px;height:auto\"/><figcaption class=\"wp-element-caption\">설명</figcaption></figure>\n<!-- /wp:image -->",
			"<p>글\n이어서</p>\n\n\n\n<figure data-align=\"center\"><img src=\"/upload/2024/05/wide-scaled.jpg\" alt=\"넓은\" data-align=\"center\" style=\"width:420px;max-width:100%\"/><figcaption>설명</figcaption></figure>"},
		{"블록: 사진첩 네 장은 두 장씩", "<!-- wp:gallery --><figure class=\"wp-block-gallery has-nested-images columns-default\">" + strings.Repeat(`<!-- wp:image --><figure class="wp-block-image size-large"><img src="/wp-content/uploads/a.jpg" alt=""/></figure><!-- /wp:image -->`, 4) + "<figcaption>모음</figcaption></figure><!-- /wp:gallery -->",
			strings.Repeat(`<div data-photo-row="2"><img src="/upload/a.jpg" alt=""/><img src="/upload/a.jpg" alt=""/></div>`, 2) + "<p>모음</p>"},
		{"블록: 영상", "<!-- wp:embed {\"url\":\"x\"} --><figure class=\"wp-block-embed is-type-video\"><div class=\"wp-block-embed__wrapper\">\nhttps://www.youtube.com/watch?v=dQw4w9WgXcQ\n</div><figcaption>영상</figcaption></figure><!-- /wp:embed -->",
			`<div data-youtube-video=""><iframe src="https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ" width="640" height="360" allowfullscreen="true"></iframe></div><p>영상</p>`},
		{"블록: 그 밖의 퍼온 주소", "<!-- wp:embed --><figure class=\"wp-block-embed\"><div class=\"wp-block-embed__wrapper\">\nhttps://x.example/status/1\n</div></figure><!-- /wp:embed -->", `<p><a href="https://x.example/status/1" target="_blank">https://x.example/status/1</a></p>`},
		{"블록: 표와 파일", "<!-- wp:table --><figure class=\"wp-block-table\"><table><tbody><tr><td>칸</td></tr></tbody></table></figure><!-- /wp:table --><!-- wp:file --><div class=\"wp-block-file\"><object class=\"wp-block-file__embed\" data=\"x\"></object><a href=\"/wp-content/uploads/doc.pdf\">문서</a><a href=\"/wp-content/uploads/doc.pdf\" class=\"wp-block-file__button\" download>내려받기</a></div><!-- /wp:file --><!-- wp:spacer --><div style=\"height:100px\" class=\"wp-block-spacer\"></div><!-- /wp:spacer -->",
			`<table><tbody><tr><td>칸</td></tr></tbody></table><div><a href="/upload/doc.pdf">문서</a></div>`},
		{"블록: 정렬과 인용의 출처", `<!-- wp:paragraph {"align":"center"} --><p class="has-text-align-center has-red-color" style="color:#f00">글</p><!-- /wp:paragraph --><blockquote class="wp-block-quote"><p>말</p><cite>사람</cite></blockquote><pre class="wp-block-code"><code class="language-go">a</code></pre>`,
			`<p style="color:#f00; text-align: center;">글</p><blockquote><p>말</p><p>사람</p></blockquote><pre><code class="language-go">a</code></pre>`},
		{"블록: 함께 쓰는 묶음", `<!-- wp:block {"ref":9} /-->`, "<p>함께 쓰는 글</p>"},
		{"실행되는 것은 남지 않는다", `<p onclick="x()">글</p><script>x()</script><a href="javascript:x()">누름</a>`, `<p>글</p><p>누름</p>`},
	} {
		if got := convertText(p, 77, c.from); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
	if got := strings.Join(leftCodes(`[공지] [note] [contact-form-7 id="3"] [su_box]글[/su_box] [contact-form-7 id="4"]`), ","); got != "contact-form-7,su_box" {
		t.Errorf("남은 숏코드: %s", got)
	}
}

func TestConfigIsReadWithoutRunningIt(t *testing.T) {
	config := parseConfig("<?php\n// define('DB_NAME', 'old');\ndefine( 'DB_NAME', 'blog' );define(\"DB_USER\", \"me\");\ndefine('DB_PASSWORD', 'a\\'b\\\\c$d');\ndefine('DB_HOST', getenv('HOST'));\n$table_prefix = 'x1_';\n")
	for key, want := range map[string]string{"DB_NAME": "blog", "DB_USER": "me", "DB_PASSWORD": `a'b\c$d`, "DB_HOST": "", "table_prefix": "x1_"} {
		if config[key] != want {
			t.Errorf("%s = %q, want %q", key, config[key], want)
		}
	}
}

func TestPatternsCannotGrowWithoutLimit(t *testing.T) {
	p := testPlan(t)
	var log bytes.Buffer
	p.report = &importer.Report{Log: &log}
	p.patterns[8] = strings.Repeat(`<!-- wp:block {"ref":8} /-->글`, 3000)
	text, _ := p.expand(`<!-- wp:block {"ref":8} /-->`, 5)
	if len(text) > 2*maxPatternText || !strings.Contains(log.String(), "5번 글") {
		t.Fatalf("%d bytes, log: %s", len(text), log.String())
	}
}
