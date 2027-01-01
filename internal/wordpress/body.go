package wordpress

import (
	"html"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/pkg/utils"
	"golang.org/x/text/unicode/norm"
)

// 본문에 적힌 대괄호 표시(숏코드)와 블록 표시를 푼다. 워드프레스는 화면에 그릴 때마다 풀지만 NUBO는 옮길 때 한 번만 한다.

var (
	blockMark      = "<!-- wp:"
	patternBlock   = regexp.MustCompile(`<!--\s+wp:block\s+\{[^}]*"ref":\s*([0-9]+)[^}]*\}\s+/-->`)
	captionCode    = regexp.MustCompile(`(?s)\[(?:wp_)?caption([^\]]*)\](.*?)\[/(?:wp_)?caption\]`)
	captionedImage = regexp.MustCompile(`(?s)^\s*((?:<a\b[^>]*>\s*)?<img\b[^>]*>(?:\s*</a>)?)(.*)$`)
	galleryCode    = regexp.MustCompile(`\[gallery([^\]]*)\]`)
	embedCode      = regexp.MustCompile(`(?s)\[embed[^\]]*\](.*?)\[/embed\]`)
	youtubeCode    = regexp.MustCompile(`\[youtube[\s=]+"?(https?://[^\]\s"]+)"?[^\]]*\]`)
	mediaCode      = regexp.MustCompile(`(?s)\[(video|audio)\s([^\]]*)\](?:.*?\[/(?:video|audio)\])?`)
	builderCode    = regexp.MustCompile(`\[/?(?:vc_|et_pb_|fusion_|av_)[a-z0-9_]+[^\]]*\]`)
	otherCode      = regexp.MustCompile(`\[([a-z][a-z0-9_-]{2,40})(?:\s+[a-z_-]+=[^\]]*)?/?\]`)
	codeValue      = regexp.MustCompile(`([a-z0-9_]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"']+))`)
	sizedName      = regexp.MustCompile(`^(.*)-([0-9]{2,5})x([0-9]{2,5})(\.[A-Za-z0-9]+)$`)
)

// codeValues는 [이름 키="값"] 안의 값이다.
func codeValues(text string) map[string]string {
	values := make(map[string]string)
	for _, match := range codeValue.FindAllStringSubmatch(text, -1) {
		values[match[1]] = html.UnescapeString(match[2] + match[3] + match[4])
	}
	return values
}

// picture는 사진첩에 넣을 사진 하나다.
type picture struct{ file, alt, caption string }

func (p picture) html() string {
	out := `<figure><img src="` + utils.Escape(p.address()) + `" alt="` + utils.Escape(p.alt) + `">`
	if p.caption != "" {
		out += "<figcaption>" + p.caption + "</figcaption>"
	}
	return out + "</figure>"
}

// uploadsMark는 어느 사이트든 올린 파일의 주소에 들어 있는 부분이다. 본문을 바꾸는 동안 우리 파일은 모두 이 주소로 적는다.
const uploadsMark = "/wp-content/uploads/"

func (p picture) address() string { return (&url.URL{Path: uploadsMark + p.file}).EscapedPath() }

// maxPatternText는 글 하나에 더할 함께 쓰는 블록의 길이다.
const maxPatternText = 4 << 20

// expand는 표시를 풀어 HTML로 만든다. 문단으로 나누어야 하는 옛 편집기의 글이면 plain이 참이다.
func (p *plan) expand(content string, post uint32) (text string, plain bool) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	plain = !strings.Contains(content, blockMark)
	// 여러 글에 함께 쓰는 블록 묶음은 내용이 따로 있다. 묶음 안에 묶음이 있을 수 있다.
	// 스스로를 수없이 부르는 묶음이 메모리를 다 쓰지 않게 더하는 길이를 정해 둔다.
	room := maxPatternText
	for range 3 {
		if !strings.Contains(content, "wp:block ") {
			break
		}
		content = patternBlock.ReplaceAllStringFunc(content, func(mark string) string {
			id, _ := strconv.ParseUint(patternBlock.FindStringSubmatch(mark)[1], 10, 32)
			pattern := p.patterns[uint32(id)]
			if room -= len(pattern); room < 0 {
				return ""
			}
			return pattern
		})
	}
	if room < 0 {
		p.report.Warn("%d번 글에는 함께 쓰는 블록이 너무 많아 일부를 옮기지 않습니다.", post)
	}
	if !strings.Contains(content, "[") {
		return content, plain
	}
	content = captionCode.ReplaceAllStringFunc(content, func(code string) string {
		match := captionCode.FindStringSubmatch(code)
		values, inside := codeValues(match[1]), captionedImage.FindStringSubmatch(match[2])
		if inside == nil {
			return match[2]
		}
		caption := strings.TrimSpace(inside[2])
		if caption == "" {
			caption = utils.Escape(values["caption"])
		}
		return "\n\n<figure class=\"" + utils.Escape(values["align"]) + "\">" + inside[1] + "<figcaption>" + caption + "</figcaption></figure>\n\n"
	})
	content = galleryCode.ReplaceAllStringFunc(content, func(code string) string {
		values := codeValues(galleryCode.FindStringSubmatch(code)[1])
		ids := p.children[post]
		if list := values["ids"] + values["include"]; list != "" {
			ids = nil
			for _, id := range strings.Split(list, ",") {
				if number, err := strconv.ParseUint(strings.TrimSpace(id), 10, 32); err == nil {
					ids = append(ids, uint32(number))
				}
			}
		}
		var out strings.Builder
		for _, id := range ids {
			if file := p.files[id]; utils.IsImage(file.file) {
				out.WriteString(file.html())
			}
		}
		if out.Len() == 0 {
			return ""
		}
		return "\n\n<figure class=\"wp-block-gallery columns-" + utils.Escape(values["columns"]) + "\">" + out.String() + "</figure>\n\n"
	})
	content = embedCode.ReplaceAllString(content, "\n\n$1\n\n")
	content = youtubeCode.ReplaceAllString(content, "\n\n$1\n\n")
	content = mediaCode.ReplaceAllStringFunc(content, func(code string) string {
		match := mediaCode.FindStringSubmatch(code)
		values := codeValues(match[2])
		for _, key := range []string{"src", "mp4", "mp3", "m4a", "webm", "ogg", "wav", "m4v", "mov"} {
			if address := values[key]; address != "" {
				return "\n\n<" + match[1] + ` src="` + utils.Escape(address) + `"></` + match[1] + ">\n\n"
			}
		}
		return ""
	})
	return builderCode.ReplaceAllString(content, ""), plain
}

// leftCodes는 풀지 못해 글자 그대로 남을 숏코드의 이름이다. [공지]처럼 그냥 쓴 대괄호와 헷갈리지 않게 값이나 닫는 표시가 있는 것만 센다.
func leftCodes(content string) []string {
	names, seen := make([]string, 0), make(map[string]bool)
	for _, match := range otherCode.FindAllStringSubmatch(content, -1) {
		name := match[1]
		if !seen[name] && (strings.Contains(match[0], "=") || strings.Contains(content, "[/"+name+"]")) {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

// uploadPath는 주소에서 uploads 폴더 아래의 경로를 꺼낸다. 다른 사이트의 파일이면 빈 값이다.
func (p *plan) uploadPath(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	_, inside, found := strings.Cut(parsed.Path, uploadsMark)
	if !found || inside == "" || strings.HasSuffix(inside, "/") || strings.ContainsAny(inside, "\x00\\") || path.Clean("/"+inside) != "/"+inside {
		return ""
	}
	host := strings.ToLower(strings.TrimPrefix(parsed.Hostname(), "www."))
	// 젯팩은 사진을 i0.wp.com/내주소/wp-content/... 로 보여 준다.
	if strings.HasSuffix(host, ".wp.com") {
		host, _, _ = strings.Cut(strings.TrimPrefix(parsed.Path, "/"), "/")
		host = strings.ToLower(strings.TrimPrefix(host, "www."))
	}
	// 맥에서 올린 한글 이름은 글자가 풀려 저장되기도 한다.
	for _, name := range []string{inside, norm.NFC.String(inside), norm.NFD.String(inside)} {
		if p.exists(name) {
			return name
		}
	}
	// 파일이 없어도 우리 사이트의 주소면 없다고 기록에 남긴다. 남의 사이트 사진은 그대로 둔다.
	if host == "" || p.hosts[host] {
		return inside
	}
	return ""
}

// fullSize는 줄여 둔 사진(이름-300x200.jpg) 대신 원본을 찾고, 글쓴이가 고른 너비를 돌려준다.
func (p *plan) fullSize(source string) (string, int) {
	match := sizedName.FindStringSubmatch(source)
	if match == nil {
		return source, 0
	}
	width, _ := strconv.Atoi(match[2])
	height, _ := strconv.Atoi(match[3])
	if width == height && p.exists(source) {
		return source, width // 가운데만 잘라 낸 사진일 수 있다
	}
	for _, full := range []string{match[1] + "-scaled" + match[4], match[1] + match[4]} {
		if p.exists(full) {
			return full, width
		}
	}
	return source, width
}

func (p *plan) exists(relative string) bool {
	return (&importer.Writer{DataDir: p.src.DataDir}).Exists(relative)
}
