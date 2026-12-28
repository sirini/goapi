package gnuboard

import (
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/sirini/goapi/pkg/utils"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// body는 그누보드 글 하나를 NUBO 본문으로 바꾸는 동안 필요한 것들이다.
type body struct {
	// asset은 그누보드 data 폴더의 파일을 가리키는 주소를 새 주소로 바꾼다. 우리 파일이 아니면 ok가 false다.
	asset func(address string, image bool) (moved string, ok bool)
	// token은 {이미지:0} 자리에 넣을 사진의 새 주소다.
	token func(number int) string
	// takeImage가 참을 돌려주면 그 사진은 본문에서 빼고 첨부 사진으로 옮긴다.
	takeImage func(moved string) bool
}

var (
	imageTokenPattern = regexp.MustCompile(`(?i)\{이미지:([0-9]+)[:]?[^}]*\}`)
	plainLinkPattern  = regexp.MustCompile(`https?://[^\s<>"'\x60]+`)
	flashPattern      = regexp.MustCompile(`(?i)^(?:https?:)?//(?:www\.)?youtube(?:-nocookie)?\.com/v/([A-Za-z0-9_-]{6,})`)
	pixelPattern      = regexp.MustCompile(`^[0-9]{1,4}(?:px)?$`)
	percentPattern    = regexp.MustCompile(`^[0-9]{1,3}%$`)
	colorPattern      = regexp.MustCompile(`^(?:#[0-9A-Fa-f]{3,8}|[A-Za-z]{3,20})$`)
	fontSizes         = map[string]string{"1": "0.75em", "2": "0.85em", "3": "1em", "4": "1.15em", "5": "1.5em", "6": "2em", "7": "2.5em"}
)

// convert는 저장된 글을 화면에 보이던 모습대로 HTML로 만들고 NUBO가 허용하는 태그만 남긴다.
func (b *body) convert(content, option string) string {
	html1, html2 := false, false
	for _, name := range strings.Split(option, ",") {
		html1, html2 = html1 || name == "html1", html2 || name == "html2"
	}
	content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	if !html1 && !html2 {
		content = plainToHTML(content)
	} else if html2 {
		content = strings.ReplaceAll(content, "\n", "<br>")
	}
	if b.token != nil {
		content = imageTokenPattern.ReplaceAllStringFunc(content, func(match string) string {
			number, _ := strconv.Atoi(imageTokenPattern.FindStringSubmatch(match)[1])
			if address := b.token(number); address != "" {
				return `<img src="` + address + `">`
			}
			return match
		})
	}
	if html1 || html2 || strings.Contains(content, "<img") {
		content = b.rewrite(content)
	}
	return strings.TrimSpace(utils.Sanitize(content))
}

// plainToHTML은 HTML을 쓰지 않은 글을 문단으로 나누고 주소에 링크를 건다.
func plainToHTML(text string) string {
	text = strings.Trim(text, "\n")
	var out strings.Builder
	for _, paragraph := range strings.Split(text, "\n\n") {
		if strings.TrimSpace(paragraph) == "" {
			continue
		}
		out.WriteString("<p>")
		for i, line := range strings.Split(strings.Trim(paragraph, "\n"), "\n") {
			if i > 0 {
				out.WriteString("<br>")
			}
			writeLine(&out, line)
		}
		out.WriteString("</p>")
	}
	return out.String()
}

func writeLine(out *strings.Builder, line string) {
	// 그누보드는 글자 그대로 쓴 &lt; 같은 표현을 해석해 보여 준다.
	write := func(text string) {
		text = utils.Escape(html.UnescapeString(text))
		out.WriteString(strings.ReplaceAll(text, "  ", "&nbsp; "))
	}
	last := 0
	for _, at := range plainLinkPattern.FindAllStringIndex(line, -1) {
		address := strings.TrimRight(line[at[0]:at[1]], ".,;:!?)]}")
		write(line[last:at[0]])
		escaped := utils.Escape(html.UnescapeString(address))
		out.WriteString(`<a href="` + escaped + `" target="_blank">` + escaped + `</a>`)
		last = at[0] + len(address)
	}
	write(line[last:])
}

// rewrite는 닫히지 않은 태그를 바로잡고, 옛 태그와 옛 파일 주소를 바꾼다.
func (b *body) rewrite(content string) string {
	context := &htmlnode.Node{Type: htmlnode.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := htmlnode.ParseFragment(strings.NewReader(content), context)
	if err != nil {
		// 지나치게 겹친 태그처럼 읽을 수 없는 글은 글자만 살린다.
		return "<p>" + utils.Escape(utils.PlainText(content)) + "</p>"
	}
	root := &htmlnode.Node{Type: htmlnode.ElementNode, Data: "div", DataAtom: atom.Div}
	for _, node := range nodes {
		root.AppendChild(node)
	}
	b.walk(root)
	var out strings.Builder
	for node := root.FirstChild; node != nil; node = node.NextSibling {
		if err := htmlnode.Render(&out, node); err != nil {
			return "<p>" + utils.Escape(utils.PlainText(content)) + "</p>"
		}
	}
	return out.String()
}

func (b *body) walk(parent *htmlnode.Node) {
	for node := parent.FirstChild; node != nil; {
		next := node.NextSibling
		if node.Type == htmlnode.ElementNode {
			if b.change(node) {
				b.walk(node)
			} else {
				parent.RemoveChild(node)
			}
		}
		node = next
	}
}

// change는 요소 하나를 고친다. 거짓이면 본문에서 뺀다.
func (b *body) change(node *htmlnode.Node) bool {
	rename := func(tag atom.Atom, style string) {
		node.DataAtom, node.Data = tag, tag.String()
		addStyle(node, style)
	}
	switch node.Data {
	case "font":
		color, size := attribute(node, "color"), fontSizes[attribute(node, "size")]
		if colorPattern.MatchString(color) {
			color = "color:" + color
		} else {
			color = ""
		}
		if size != "" {
			size = "font-size:" + size
		}
		rename(atom.Span, joinStyle(color, size))
	case "center":
		rename(atom.Div, "text-align:center")
	case "u", "ins":
		rename(atom.Span, "text-decoration:underline")
	case "del":
		rename(atom.S, "")
	case "sup":
		rename(atom.Span, "vertical-align:super;font-size:0.75em")
	case "sub":
		rename(atom.Span, "vertical-align:sub;font-size:0.75em")
	case "figure", "section", "article", "figcaption", "main", "header", "footer", "aside", "details", "summary", "dl", "dt", "dd", "address":
		rename(atom.Div, "")
	case "img":
		return b.changeImage(node)
	case "a":
		if address := attribute(node, "href"); address != "" {
			if moved, ok := b.moveAsset(address, false); ok {
				setAttribute(node, "href", moved)
			}
		}
	case "iframe":
		address := attribute(node, "src")
		if strings.HasPrefix(strings.ToLower(address), "http://") {
			setAttribute(node, "src", "https://"+address[len("http://"):])
		}
	case "object", "embed":
		return changeFlash(node)
	case "video", "audio":
		return b.changeMedia(node)
	}
	if align := strings.ToLower(attribute(node, "align")); align == "center" || align == "right" || align == "left" {
		if node.DataAtom != atom.Img && node.DataAtom != atom.Table {
			addStyle(node, "text-align:"+align)
		}
	}
	return true
}

func (b *body) moveAsset(address string, image bool) (string, bool) {
	if b.asset == nil {
		return "", false
	}
	return b.asset(address, image)
}

func (b *body) changeImage(node *htmlnode.Node) bool {
	address := strings.TrimSpace(attribute(node, "src"))
	if moved, ok := b.moveAsset(address, true); ok {
		setAttribute(node, "src", moved)
		address = moved
	}
	if b.takeImage != nil && b.takeImage(address) {
		return false
	}
	// 너비를 정해 둔 사진은 그 크기를 지키되 좁은 화면을 넘지 않게 한다.
	if width := attribute(node, "width"); !strings.Contains(strings.ToLower(attribute(node, "style")), "width") {
		if pixelPattern.MatchString(width) {
			addStyle(node, "width:"+strings.TrimSuffix(width, "px")+"px;max-width:100%")
		} else if percentPattern.MatchString(width) {
			addStyle(node, "width:"+width)
		}
	}
	return true
}

// changeFlash는 지금은 재생되지 않는 플래시 방식의 유튜브를 요즘 방식으로 바꾼다.
func changeFlash(node *htmlnode.Node) bool {
	video := ""
	var look func(*htmlnode.Node)
	look = func(at *htmlnode.Node) {
		for _, a := range at.Attr {
			if found := flashPattern.FindStringSubmatch(strings.TrimSpace(a.Val)); found != nil && video == "" {
				video = found[1]
			}
		}
		for child := at.FirstChild; child != nil; child = child.NextSibling {
			look(child)
		}
	}
	look(node)
	if video == "" {
		return false
	}
	replaceWith(node, atom.Iframe, htmlnode.Attribute{Key: "src", Val: "https://www.youtube.com/embed/" + video},
		htmlnode.Attribute{Key: "width", Val: "640"}, htmlnode.Attribute{Key: "height", Val: "360"}, htmlnode.Attribute{Key: "allowfullscreen"})
	return true
}

// changeMedia는 NUBO 본문에 넣을 수 없는 동영상과 소리를 링크로 바꾼다.
func (b *body) changeMedia(node *htmlnode.Node) bool {
	address := attribute(node, "src")
	for child := node.FirstChild; child != nil && address == ""; child = child.NextSibling {
		if child.Data == "source" {
			address = attribute(child, "src")
		}
	}
	if address == "" {
		return false
	}
	if moved, ok := b.moveAsset(address, false); ok {
		address = moved
	}
	label := "동영상 보기"
	if node.Data == "audio" {
		label = "소리 듣기"
	}
	replaceWith(node, atom.A, htmlnode.Attribute{Key: "href", Val: address}, htmlnode.Attribute{Key: "target", Val: "_blank"})
	node.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: label})
	return true
}

func replaceWith(node *htmlnode.Node, tag atom.Atom, attributes ...htmlnode.Attribute) {
	for node.FirstChild != nil {
		node.RemoveChild(node.FirstChild)
	}
	node.DataAtom, node.Data, node.Attr = tag, tag.String(), attributes
}

func attribute(node *htmlnode.Node, key string) string {
	for _, a := range node.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func setAttribute(node *htmlnode.Node, key, value string) {
	for i := range node.Attr {
		if node.Attr[i].Key == key {
			node.Attr[i].Val = value
			return
		}
	}
	node.Attr = append(node.Attr, htmlnode.Attribute{Key: key, Val: value})
}

func joinStyle(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.Trim(strings.TrimSpace(part), ";"); part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, ";")
}

func addStyle(node *htmlnode.Node, style string) {
	if style != "" {
		setAttribute(node, "style", joinStyle(attribute(node, "style"), style))
	}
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

// siteLink는 앞에 http://를 빼고 적은 링크까지 받아들인다.
func siteLink(address string) string {
	address = strings.TrimSpace(html.UnescapeString(address))
	if address == "" {
		return ""
	}
	if !strings.Contains(address, "://") {
		address = "http://" + strings.TrimLeft(address, "/")
	}
	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || !strings.Contains(parsed.Host, ".") {
		return ""
	}
	return address
}
