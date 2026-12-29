package gnuboard

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/pkg/utils"
)

var imageTokenPattern = regexp.MustCompile(`(?i)\{이미지:([0-9]+)[:]?[^}]*\}`)

// convert는 저장된 글을 화면에 보이던 모습대로 HTML로 만들고 NUBO가 허용하는 태그만 남긴다.
func convert(b *importer.Body, token func(number int) string, content, option string) string {
	html1, html2 := false, false
	for _, name := range strings.Split(option, ",") {
		html1, html2 = html1 || name == "html1", html2 || name == "html2"
	}
	content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	if !html1 && !html2 {
		content = importer.PlainToHTML(content)
	} else if html2 {
		content = strings.ReplaceAll(content, "\n", "<br>")
	}
	if token != nil {
		content = imageTokenPattern.ReplaceAllStringFunc(content, func(match string) string {
			number, _ := strconv.Atoi(imageTokenPattern.FindStringSubmatch(match)[1])
			if address := token(number); address != "" {
				return `<img src="` + address + `">`
			}
			return match
		})
	}
	if html1 || html2 || strings.Contains(content, "<img") {
		content = b.Rewrite(content)
	}
	return strings.TrimSpace(utils.Sanitize(content))
}

// assetPath는 주소에서 data 폴더 아래의 경로를 꺼낸다. 글에 넣는 파일이 있는 폴더만 인정한다.
func assetPath(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	_, inside, found := strings.Cut(parsed.Path, "/data/")
	if !found {
		// ../data/editor/처럼 상대 주소로 쓴 글도 있다.
		if inside, found = strings.CutPrefix(parsed.Path, "data/"); !found {
			return ""
		}
	}
	folder, name, _ := strings.Cut(inside, "/")
	folder = strings.ToLower(folder)
	if name == "" || strings.HasSuffix(name, "/") || strings.ContainsAny(inside, "\x00\\") {
		return ""
	}
	if folder != "editor" && folder != "file" && !strings.HasPrefix(folder, "cheditor") && !strings.HasPrefix(folder, "geditor") {
		return ""
	}
	for _, part := range strings.Split(inside, "/") {
		if part == ".." || part == "." || part == "" {
			return ""
		}
	}
	return inside
}
