package wordpress

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sirini/goapi/internal/importer"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var (
	youtubeLink = regexp.MustCompile(`(?i)^(?:https?:)?//(?:www\.|m\.|music\.)?(?:youtube(?:-nocookie)?\.com/(?:watch\?(?:[^#\s]*&)?v=|embed/|v/|shorts/|live/)|youtu\.be/)([A-Za-z0-9_-]{6,})`)
	vimeoLink   = regexp.MustCompile(`(?i)^(?:https?:)?//(?:www\.|player\.)?vimeo\.com/(?:video/)?([0-9]+)`)
	onlyLink    = regexp.MustCompile(`^https?://[^\s<>"]+$`)
	blankLines  = regexp.MustCompile(`\n[ \t\x{00a0}]*(?:\n[ \t\x{00a0}]*)+`)
	columnClass = regexp.MustCompile(`columns-([1-9])\b`)
	widthStyle  = regexp.MustCompile(`(?:^|;)\s*width:\s*([0-9]+(?:px|%))`)
)

var blockTags = map[string]bool{
	"p": true, "div": true, "ul": true, "ol": true, "dl": true, "table": true, "blockquote": true, "pre": true, "hr": true, "figure": true, "details": true, "section": true, "article": true,
	"header": true, "footer": true, "main": true, "aside": true, "nav": true, "form": true, "fieldset": true, "address": true, "iframe": true, "video": true, "audio": true, "object": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "script": true, "style": true,
}

// tidy는 워드프레스의 글 모양을 NUBO 편집기가 아는 모양으로 바꾼다. plain이면 빈 줄을 문단으로 나눈다.
func (p *plan) tidy(content string, plain bool) string {
	root := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(content), root)
	if err != nil {
		return content // 읽을 수 없는 글은 importer.Body가 글자만 살린다
	}
	for _, node := range nodes {
		root.AppendChild(node)
	}
	dropMarks(root)
	p.figures(root)
	if plain {
		paragraphs(root)
	}
	embeds(root)
	plainStyle(root)
	var out strings.Builder
	for node := root.FirstChild; node != nil; node = node.NextSibling {
		if html.Render(&out, node) != nil {
			return content
		}
	}
	return out.String()
}

func children(node *html.Node) []*html.Node {
	list := make([]*html.Node, 0)
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		list = append(list, child)
	}
	return list
}

func element(tag atom.Atom, inside ...*html.Node) *html.Node {
	node := &html.Node{Type: html.ElementNode, Data: tag.String(), DataAtom: tag}
	for _, child := range inside {
		if child.Parent != nil {
			child.Parent.RemoveChild(child)
		}
		node.AppendChild(child)
	}
	return node
}

func drop(node *html.Node, keys ...string) {
	node.Attr = slices.DeleteFunc(node.Attr, func(attr html.Attribute) bool { return slices.Contains(keys, attr.Key) })
}

func replace(node *html.Node, with ...*html.Node) {
	for _, next := range with {
		if next.Parent != nil {
			next.Parent.RemoveChild(next)
		}
		node.Parent.InsertBefore(next, node)
	}
	node.Parent.RemoveChild(node)
}

func hasClass(node *html.Node, name string) bool {
	for _, class := range strings.Fields(importer.Attribute(node, "class")) {
		if class == name {
			return true
		}
	}
	return false
}

// find는 안에 든 요소를 차례대로 모은다.
func find(node *html.Node, tags ...string) []*html.Node {
	list := make([]*html.Node, 0)
	var look func(*html.Node)
	look = func(at *html.Node) {
		for child := at.FirstChild; child != nil; child = child.NextSibling {
			for _, tag := range tags {
				if child.Type == html.ElementNode && child.Data == tag {
					list = append(list, child)
				}
			}
			look(child)
		}
	}
	look(node)
	return list
}

func textOf(node *html.Node) string {
	if node.Type == html.TextNode {
		return node.Data
	}
	var out strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		out.WriteString(textOf(child))
	}
	return out.String()
}

// dropMarks는 블록 표시, 빈 칸, 파일을 미리 보여 주는 틀처럼 NUBO에 필요 없는 것을 뺀다.
func dropMarks(node *html.Node) {
	for _, child := range children(node) {
		gone := child.Type == html.CommentNode
		if child.Type == html.ElementNode {
			gone = child.Data == "script" || child.Data == "style" || child.Data == "noscript" || hasClass(child, "wp-block-spacer") || hasClass(child, "wp-block-file__embed") || hasClass(child, "wp-block-file__button")
		}
		if gone {
			node.RemoveChild(child)
		} else {
			dropMarks(child)
		}
	}
}

// plainStyle은 테마가 쓰던 이름을 지운다. 글의 정렬은 이름 대신 NUBO가 읽는 모양으로 남긴다.
func plainStyle(node *html.Node) {
	for _, child := range children(node) {
		if child.Type != html.ElementNode {
			continue
		}
		plainStyle(child)
		if child.Data == "cite" && node.Data == "blockquote" {
			cite := element(atom.P, children(child)...)
			replace(child, cite)
			continue
		}
		for _, align := range []string{"center", "right"} {
			if hasClass(child, "has-text-align-"+align) && !strings.Contains(importer.Attribute(child, "style"), "text-align") {
				importer.SetAttribute(child, "style", strings.TrimPrefix(strings.TrimSuffix(importer.Attribute(child, "style"), ";")+"; text-align: "+align+";", "; "))
			}
		}
		if class := importer.Attribute(child, "class"); class != "" && !(child.Data == "code" && strings.HasPrefix(class, "language-")) {
			drop(child, "class")
		}
	}
}

// alignOf는 글쓴이가 고른 자리다.
func alignOf(nodes ...*html.Node) string {
	for _, node := range nodes {
		for _, align := range []string{"left", "right", "center"} {
			if node != nil && hasClass(node, "align"+align) {
				return align
			}
		}
	}
	return ""
}

// figures는 사진과 설명, 사진첩을 NUBO의 모양으로 바꾸고 그 밖의 figure는 푼다.
func (p *plan) figures(node *html.Node) {
	for _, child := range children(node) {
		if child.Type != html.ElementNode {
			continue
		}
		switch {
		case hasClass(child, "wp-block-gallery") || hasClass(child, "blocks-gallery-grid"):
			p.gallery(child)
		case child.Data == "figure":
			p.figure(child)
		case child.Data == "img":
			p.photo(child, alignOf(child))
		default:
			p.figures(child)
		}
	}
}

// photo는 사진 하나를 원본으로 바꾸고 크기와 자리를 남긴다.
func (p *plan) photo(image *html.Node, align string) {
	source := p.uploadPath(importer.Attribute(image, "src"))
	if source != "" {
		full, width := p.fullSize(source)
		importer.SetAttribute(image, "src", picture{file: full}.address())
		// 작게 넣은 사진은 원본으로 바꿔도 작게 보인다. 큰 사진은 화면에 맞춘다.
		if width > 0 && width < 700 && importer.Attribute(image, "width") == "" && !strings.Contains(importer.Attribute(image, "style"), "width") {
			importer.SetAttribute(image, "width", strconv.Itoa(width))
		}
	}
	// 너비는 style에 적힌 것만 지킨다. 나머지 모양은 테마의 것이다.
	if found := widthStyle.FindStringSubmatch(importer.Attribute(image, "style")); found != nil {
		importer.SetAttribute(image, "width", found[1])
	}
	// 큰 사진의 너비는 원본의 크기일 뿐이다.
	if width, err := strconv.Atoi(strings.TrimSuffix(importer.Attribute(image, "width"), "px")); err == nil && width >= 700 {
		drop(image, "width")
	}
	drop(image, "style", "class")
	if align != "" {
		importer.SetAttribute(image, "data-align", align)
	}
	// 눌러서 크게 보는 링크는 NUBO가 대신한다.
	if link := image.Parent; link != nil && link.Data == "a" {
		rel := importer.Attribute(link, "rel")
		if p.uploadPath(importer.Attribute(link, "href")) != "" || strings.Contains(rel, "attachment") {
			replace(link, children(link)...)
		}
	}
}

func (p *plan) figure(node *html.Node) {
	var caption *html.Node
	if list := find(node, "figcaption"); len(list) > 0 {
		caption = list[len(list)-1]
		caption.Parent.RemoveChild(caption)
		if strings.TrimSpace(textOf(caption)) == "" {
			caption = nil
		}
	}
	images := find(node, "img")
	if len(images) == 1 && len(find(node, "table", "iframe", "video", "audio", "pre", "blockquote")) == 0 {
		image := images[0]
		p.photo(image, alignOf(node, image, image.Parent))
		inside := image
		if image.Parent.Data == "a" {
			inside = image.Parent
		}
		if caption == nil {
			replace(node, inside)
			return
		}
		figure := element(atom.Figure, inside, element(atom.Figcaption, children(caption)...))
		if align := importer.Attribute(image, "data-align"); align != "" {
			importer.SetAttribute(figure, "data-align", align)
		}
		replace(node, figure)
		return
	}
	// 표, 영상, 인용을 감싼 figure는 풀고 설명은 아래 문단으로 둔다.
	p.figures(node)
	inside := children(node)
	if caption != nil {
		inside = append(inside, element(atom.P, children(caption)...))
	}
	replace(node, inside...)
}

// gallery는 사진첩을 두세 장씩 나란히 놓은 줄로 바꾼다.
func (p *plan) gallery(node *html.Node) {
	columns := 3
	if found := columnClass.FindStringSubmatch(importer.Attribute(node, "class")); found != nil {
		columns, _ = strconv.Atoi(found[1])
	}
	columns = min(3, columns)
	photos := make([]*html.Node, 0)
	used := make(map[*html.Node]bool)
	for _, image := range find(node, "img") {
		p.photo(image, "")
		drop(image, "width")
		photo := image
		for up := image.Parent; up != nil && up != node; up = up.Parent {
			if up.Data != "figure" && up.Data != "li" {
				continue
			}
			if list := find(up, "figcaption"); len(list) > 0 && strings.TrimSpace(textOf(list[0])) != "" {
				used[list[0]] = true
				photo = element(atom.Figure, image, element(atom.Figcaption, children(list[0])...))
			}
			break
		}
		photos = append(photos, photo)
	}
	rows := make([]*html.Node, 0)
	for len(photos) > 0 {
		size := min(columns, len(photos))
		// 마지막 줄에 한 장만 크게 남지 않게 나눈다.
		if len(photos) == columns+1 && columns == 3 {
			size = 2
		}
		if size == 1 {
			rows = append(rows, photos[0])
		} else {
			row := element(atom.Div, photos[:size]...)
			importer.SetAttribute(row, "data-photo-row", strconv.Itoa(size))
			rows = append(rows, row)
		}
		photos = photos[size:]
	}
	for _, caption := range find(node, "figcaption") {
		if !used[caption] && strings.TrimSpace(textOf(caption)) != "" {
			rows = append(rows, element(atom.P, children(caption)...))
		}
	}
	replace(node, rows...)
}

// paragraphs는 빈 줄로 나눈 옛 편집기의 글을 문단으로 묶고, 줄을 바꾼 곳에 <br>을 넣는다.
func paragraphs(parent *html.Node) {
	group := make([]*html.Node, 0)
	var before *html.Node
	flush := func() {
		inside := trimmed(group)
		group = group[:0]
		if len(inside) == 0 {
			return
		}
		if onlyPhotos(inside) {
			for _, node := range inside {
				if node.Type == html.ElementNode && node.Data != "br" {
					parent.InsertBefore(node, before)
				}
			}
			return
		}
		paragraph := element(atom.P, inside...)
		breaks(paragraph)
		parent.InsertBefore(paragraph, before)
	}
	for _, child := range children(parent) {
		before = child
		if child.Type == html.TextNode {
			parts := blankLines.Split(child.Data, -1)
			for i, part := range parts {
				if i > 0 {
					flush()
				}
				group = append(group, &html.Node{Type: html.TextNode, Data: part})
			}
			before = child.NextSibling
			parent.RemoveChild(child)
			continue
		}
		if child.Type != html.ElementNode || !blockTags[child.Data] {
			before = child.NextSibling
			parent.RemoveChild(child)
			group = append(group, child)
			continue
		}
		flush()
		switch child.Data {
		case "p", "h1", "h2", "h3", "h4", "h5", "h6":
			breaks(child)
		case "blockquote", "div", "section", "article", "details":
			if importer.Attribute(child, "data-photo-row") == "" {
				paragraphs(child)
			}
		}
		before = child.NextSibling
	}
	before = nil
	flush()
}

func blank(node *html.Node) bool {
	return node.Type == html.TextNode && strings.Trim(node.Data, " \t\n\u00a0") == ""
}

// trimmed는 앞뒤의 빈 글자를 뺀다.
func trimmed(list []*html.Node) []*html.Node {
	for len(list) > 0 && blank(list[0]) {
		list = list[1:]
	}
	for len(list) > 0 && blank(list[len(list)-1]) {
		list = list[:len(list)-1]
	}
	return list
}

func onlyPhotos(list []*html.Node) bool {
	photos := 0
	for _, node := range list {
		switch {
		case blank(node) || node.Data == "br" && node.Type == html.ElementNode:
		case node.Type == html.ElementNode && node.Data == "img":
			photos++
		case node.Type == html.ElementNode && node.Data == "a" && len(find(node, "img")) > 0 && strings.TrimSpace(textOf(node)) == "":
			photos++
		default:
			return false
		}
	}
	return photos > 0
}

func isBreak(node *html.Node) bool {
	return node != nil && node.Type == html.ElementNode && (node.Data == "br" || blockTags[node.Data])
}

// breaks는 글 안의 줄바꿈을 <br>로 바꾼다. 이미 <br>이 있는 곳에는 더하지 않는다.
func breaks(node *html.Node) {
	top := node.Data == "p" || node.Data[0] == 'h'
	for _, child := range children(node) {
		if child.Type == html.ElementNode {
			if child.Data != "pre" && child.Data != "code" && child.Data != "textarea" && !blockTags[child.Data] {
				breaks(child)
			}
			continue
		}
		if child.Type != html.TextNode || !strings.Contains(child.Data, "\n") {
			continue
		}
		text := child.Data
		if isBreak(child.PrevSibling) || (top && child.PrevSibling == nil) {
			text = strings.TrimLeft(text, " \t\n")
		}
		if isBreak(child.NextSibling) || (top && child.NextSibling == nil) {
			text = strings.TrimRight(text, " \t\n")
		}
		for i, line := range strings.Split(text, "\n") {
			if i > 0 {
				node.InsertBefore(element(atom.Br), child)
			}
			if line != "" {
				node.InsertBefore(&html.Node{Type: html.TextNode, Data: line}, child)
			}
		}
		node.RemoveChild(child)
	}
}

// embeds는 주소만 적어 둔 문단과 영상 틀을 영상이나 링크로 바꾼다.
func embeds(node *html.Node) {
	for _, child := range children(node) {
		if child.Type != html.ElementNode {
			continue
		}
		wrapper := hasClass(child, "wp-block-embed__wrapper")
		if child.Data != "p" && !wrapper {
			embeds(child)
			continue
		}
		address := strings.TrimSpace(textOf(child))
		if !onlyLink.MatchString(address) || len(find(child, "img", "iframe")) > 0 {
			continue
		}
		if video := videoOf(address); video != nil {
			replace(child, video)
		} else if wrapper {
			link := element(atom.A, &html.Node{Type: html.TextNode, Data: address})
			link.Attr = []html.Attribute{{Key: "href", Val: address}, {Key: "target", Val: "_blank"}}
			replace(child, element(atom.P, link))
		}
	}
}

// videoOf는 NUBO 편집기가 영상을 저장하는 모양이다.
func videoOf(address string) *html.Node {
	src := ""
	if found := youtubeLink.FindStringSubmatch(address); found != nil {
		src = "https://www.youtube-nocookie.com/embed/" + found[1]
	} else if found := vimeoLink.FindStringSubmatch(address); found != nil {
		src = "https://player.vimeo.com/video/" + found[1]
	} else {
		return nil
	}
	frame := element(atom.Iframe)
	frame.Attr = []html.Attribute{{Key: "src", Val: src}, {Key: "width", Val: "640"}, {Key: "height", Val: "360"}, {Key: "allowfullscreen", Val: "true"}}
	box := element(atom.Div, frame)
	if strings.Contains(src, "youtube") {
		box.Attr = []html.Attribute{{Key: "data-youtube-video"}}
	}
	return box
}
