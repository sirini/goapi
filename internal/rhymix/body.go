package rhymix

import (
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/sirini/goapi/internal/importer"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var (
	downloadPath = regexp.MustCompile(`/files/download/(?:link/)?([0-9]+)/`)
	youtubeLink  = regexp.MustCompile(`(?i)^(?:https?:)?//(?:www\.|m\.)?(?:youtube(?:-nocookie)?\.com/(?:watch\?(?:[^#]*&)?v=|embed/|v/|shorts/)|youtu\.be/)([A-Za-z0-9_-]{6,})`)
)

// attachPath는 주소에서 라이믹스 폴더 아래의 경로를 꺼낸다. 글에 올린 파일이 있는 폴더만 인정한다.
func attachPath(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	const folder = "files/attach/"
	at := strings.Index(parsed.Path, folder)
	if at < 0 || (at > 0 && parsed.Path[at-1] != '/') {
		return ""
	}
	inside := parsed.Path[at:]
	if strings.HasSuffix(inside, "/") || strings.ContainsAny(inside, "\x00\\") || path.Clean(inside) != inside {
		return ""
	}
	return inside
}

// fileNumber는 내려받기 주소에 적힌 파일 번호다. 없으면 빈 값이다.
func fileNumber(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return ""
	}
	if found := downloadPath.FindStringSubmatch(parsed.Path); found != nil {
		return found[1]
	}
	if query := parsed.Query(); query.Get("act") == "procFileDownload" || query.Get("act") == "procFileOutput" {
		return query.Get("file_srl")
	}
	return ""
}

// component는 라이믹스 편집기가 사진 태그 모양으로 넣어 둔 것들을 바꾼다. 투표는 번호만 모으고 본문에서 뺀다.
func component(node *html.Node, polls *[]string) bool {
	// PC에서 원본을 늦게 불러오는 사진은 진짜 주소가 다른 칸에 있다.
	if node.Data == "img" {
		if lazy := importer.Attribute(node, "data-src"); lazy != "" && attachPath(lazy) != "" {
			importer.SetAttribute(node, "src", lazy)
		}
	}
	switch importer.Attribute(node, "editor_component") {
	case "poll_maker":
		if srl := importer.Attribute(node, "poll_srl"); srl != "" {
			*polls = append(*polls, srl)
		}
		return false
	case "image_gallery":
		images := strings.Fields(importer.Attribute(node, "images_list"))
		importer.ReplaceWith(node, atom.Div)
		for _, address := range images {
			node.AppendChild(&html.Node{Type: html.ElementNode, DataAtom: atom.Img, Data: "img", Attr: []html.Attribute{{Key: "src", Val: address}}})
		}
	case "multimedia_link":
		address := strings.TrimSpace(importer.Attribute(node, "multimedia_src"))
		if address == "" {
			return false
		}
		if video := youtubeLink.FindStringSubmatch(address); video != nil {
			importer.ReplaceWith(node, atom.Iframe, html.Attribute{Key: "src", Val: "https://www.youtube.com/embed/" + video[1]},
				html.Attribute{Key: "width", Val: "640"}, html.Attribute{Key: "height", Val: "360"}, html.Attribute{Key: "allowfullscreen"})
			return true
		}
		importer.ReplaceWith(node, atom.A, html.Attribute{Key: "href", Val: address}, html.Attribute{Key: "target", Val: "_blank"})
		node.AppendChild(&html.Node{Type: html.TextNode, Data: "동영상 보기"})
	}
	return true
}
