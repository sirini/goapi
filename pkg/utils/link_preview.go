package utils

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/sirini/goapi/pkg/linkurl"
	"github.com/sirini/goapi/pkg/models"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const (
	linkPreviewTimeout   = 8 * time.Second
	linkPreviewMaxBytes  = 1 << 20
	linkPreviewRedirects = 5
	maxPublicURLLength   = 1000
	maxPageTextLength    = 9000
)

var (
	ErrUnsafeURL         = errors.New("the address is not a public web page")
	ErrPreviewNotFound   = errors.New("product information was not found on the page")
	pricePattern         = regexp.MustCompile(`\d[\d.,]*`)
	currencyPattern      = regexp.MustCompile(`^[A-Z]{3}$`)
	aliTitlePattern      = regexp.MustCompile(`\s*-\s*AliExpress(\s+\d+)?$`)
	blockedPreviewRanges = parsePrefixes(
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		// 안쪽에 IPv4 주소를 담는 IPv6 대역은 사설망으로 이어질 수 있다.
		"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "2001::/23", "2001:db8::/32", "2002::/16", "fec0::/10",
	)
)

func parsePrefixes(values ...string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		prefixes = append(prefixes, netip.MustParsePrefix(value))
	}
	return prefixes
}

// NormalizePublicURL은 화면에 링크로 낼 수 있는 http(s) 주소만 돌려준다.
func NormalizePublicURL(raw string, maxLength int) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxLength || strings.ContainsAny(raw, "\r\n\t\\ <>\"") {
		return "", ErrUnsafeURL
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || parsed.Opaque != "" || !strings.Contains(parsed.Hostname(), ".") {
		return "", ErrUnsafeURL
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", ErrUnsafeURL
	}
	return parsed.String(), nil
}

// 서버가 접속해도 되는 공인 주소인지 판단한다.
func isPublicAddress(address netip.Addr) bool {
	address = address.Unmap()
	if !address.IsGlobalUnicast() || address.IsPrivate() || address.IsLoopback() || address.IsLinkLocalUnicast() {
		return false
	}
	for _, prefix := range blockedPreviewRanges {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}

// 이름 풀이가 끝난 실제 접속 주소를 검사하므로 도메인을 사설 주소로 바꿔 놓아도 접속하지 않는다.
func guardPreviewDial(_ string, address string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil || (target.Port() != 80 && target.Port() != 443) || !isPublicAddress(target.Addr()) {
		return ErrUnsafeURL
	}
	return nil
}

func newPreviewClient(control func(string, string, syscall.RawConn) error) *http.Client {
	dialer := &net.Dialer{Timeout: 4 * time.Second, Control: control}
	return &http.Client{
		Timeout: linkPreviewTimeout,
		Transport: &http.Transport{
			Proxy: nil, DialContext: dialer.DialContext, DisableKeepAlives: true,
			TLSHandshakeTimeout: 4 * time.Second, ResponseHeaderTimeout: 5 * time.Second,
			MaxResponseHeaderBytes: 64 << 10,
		},
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= linkPreviewRedirects {
				return errors.New("too many redirects")
			}
			_, err := NormalizePublicURL(request.URL.String(), 4*maxPublicURLLength)
			return err
		},
	}
}

var previewClient = newPreviewClient(guardPreviewDial)

// FetchLinkPreview는 제품 소개 페이지에서 제목·설명·대표 이미지·가격 후보를 읽는다.
// 페이지를 저장하거나 주기적으로 수집하지 않고, 작성자가 요청한 한 번만 읽는다.
func FetchLinkPreview(ctx context.Context, raw string) (models.LinkPreview, error) {
	page, err := FetchLinkPage(ctx, raw)
	return page.Preview, err
}

// FetchLinkPage는 미리보기와 함께 페이지에 보이는 글자를 읽는다.
func FetchLinkPage(ctx context.Context, raw string) (models.LinkPage, error) {
	target, err := NormalizePublicURL(raw, 4*maxPublicURLLength)
	if err != nil {
		return models.LinkPage{}, err
	}
	return fetchLinkPage(ctx, previewClient, target)
}

func fetchLinkPreview(ctx context.Context, client *http.Client, target string) (models.LinkPreview, error) {
	page, err := fetchLinkPage(ctx, client, target)
	return page.Preview, err
}

func fetchLinkPage(ctx context.Context, client *http.Client, target string) (models.LinkPage, error) {
	page := models.LinkPage{Preview: models.LinkPreview{Url: linkurl.Clean(target, false), Affiliate: linkurl.IsAffiliate(target)}}
	readLinkPrice(target, &page.Preview)
	err := readLinkPage(ctx, client, target, &page)
	return page, err
}

func readLinkPage(ctx context.Context, client *http.Client, target string, page *models.LinkPage) error {
	result := &page.Preview
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return ErrUnsafeURL
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; LinkPreview/1.0)")
	request.Header.Set("Accept", "text/html,application/xhtml+xml")
	request.Header.Set("Accept-Language", "ko-KR,ko;q=0.9,en;q=0.7")
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, ErrUnsafeURL) {
			return ErrUnsafeURL
		}
		return fmt.Errorf("the page could not be opened")
	}
	defer response.Body.Close()
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode != http.StatusOK || (mediaType != "text/html" && mediaType != "application/xhtml+xml") {
		return ErrPreviewNotFound
	}
	reader, err := charset.NewReader(io.LimitReader(response.Body, linkPreviewMaxBytes), response.Header.Get("Content-Type"))
	if err != nil {
		return ErrPreviewNotFound
	}
	document, err := io.ReadAll(reader)
	if err != nil {
		return ErrPreviewNotFound
	}
	linked := *result
	parseLinkPreview(bytes.NewReader(document), response.Request.URL, result)
	if linked.Price > 0 {
		// 회원이 실제로 본 가격이 검색엔진용 가격보다 정확하다.
		result.Price, result.OriginalPrice, result.Currency = linked.Price, linked.OriginalPrice, linked.Currency
	}
	tidyShopPreview(result)
	page.Text = visiblePageText(document, maxPageTextLength)
	if result.Title == "" && result.Image == "" {
		return ErrPreviewNotFound
	}
	return nil
}

func parseLinkPreview(reader io.Reader, base *url.URL, result *models.LinkPreview) {
	meta := make(map[string]string)
	title := ""
	products := make([]string, 0)
	tokenizer := html.NewTokenizer(reader)
	textTarget := ""
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			break
		}
		switch kind {
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokenizer.Token()
			attributes := make(map[string]string, len(token.Attr))
			for _, attribute := range token.Attr {
				attributes[strings.ToLower(attribute.Key)] = attribute.Val
			}
			textTarget = ""
			switch token.Data {
			case "meta":
				name := strings.ToLower(strings.TrimSpace(attributes["property"]))
				if name == "" {
					name = strings.ToLower(strings.TrimSpace(attributes["name"]))
				}
				if _, exists := meta[name]; name != "" && !exists {
					meta[name] = strings.TrimSpace(attributes["content"])
				}
			case "title":
				if kind == html.StartTagToken && title == "" {
					textTarget = "title"
				}
			case "script":
				if kind == html.StartTagToken && strings.EqualFold(strings.TrimSpace(attributes["type"]), "application/ld+json") {
					textTarget = "product"
				}
			}
		case html.TextToken:
			switch textTarget {
			case "title":
				title += string(tokenizer.Text())
			case "product":
				products = append(products, string(tokenizer.Raw()))
			}
		case html.EndTagToken:
			textTarget = ""
		}
	}
	first := func(keys ...string) string {
		for _, key := range keys {
			if value := meta[key]; value != "" {
				return value
			}
		}
		return ""
	}
	result.Title = first("og:title", "twitter:title")
	if result.Title == "" {
		result.Title = html.UnescapeString(title)
	}
	result.Title = tidyPreviewText(result.Title, 200)
	result.Description = tidyPreviewText(first("og:description", "description", "twitter:description"), 300)
	result.SiteName = tidyPreviewText(first("og:site_name"), 60)
	result.Price = parsePreviewPrice(first("product:sale_price:amount", "product:price:amount", "og:price:amount"))
	result.Currency = strings.ToUpper(first("product:sale_price:currency", "product:price:currency", "og:price:currency"))
	image := first("og:image:secure_url", "og:image", "twitter:image")
	for _, raw := range products {
		readProductData(raw, result, &image)
	}
	if result.Price <= 0 || !currencyPattern.MatchString(result.Currency) {
		result.Currency = ""
	}
	if image != "" {
		if parsed, err := base.Parse(image); err == nil {
			// http 이미지는 https 사이트에서 표시되지 않고 방문 정보가 노출될 수 있으므로 쓰지 않는다.
			if normalized, err := NormalizePublicURL(parsed.String(), maxPublicURLLength); err == nil && strings.HasPrefix(normalized, "https://") {
				result.Image = normalized
			}
		}
	}
}

// 상품과 관계없는 판매처의 기본 문구를 지운다.
func tidyShopPreview(result *models.LinkPreview) {
	parsed, err := url.Parse(result.Url)
	if err != nil || !linkurl.HostIs(strings.ToLower(parsed.Hostname()), "aliexpress.com", "aliexpress.us") {
		return
	}
	result.SiteName = "AliExpress"
	result.Title = aliTitlePattern.ReplaceAllString(result.Title, "")
	if strings.HasPrefix(result.Description, "Smarter Shopping, Better Living") {
		result.Description = ""
	}
}

// 메뉴와 스크립트를 뺀 본문 글자를 모은다. main이나 article이 있으면 그 안만 읽는다.
func visiblePageText(document []byte, limit int) string {
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return ""
	}
	var find func(node *html.Node, name string) *html.Node
	find = func(node *html.Node, name string) *html.Node {
		if node.Type == html.ElementNode && node.Data == name {
			return node
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if found := find(child, name); found != nil {
				return found
			}
		}
		return nil
	}
	collect := func(node *html.Node) string {
		text := strings.Builder{}
		var walk func(node *html.Node)
		walk = func(node *html.Node) {
			if node.Type == html.TextNode {
				if value := strings.Join(strings.Fields(node.Data), " "); value != "" {
					text.WriteString(value)
					text.WriteByte(' ')
				}
				return
			}
			if node.Type == html.ElementNode {
				switch node.Data {
				case "script", "style", "noscript", "template", "svg", "nav", "header", "footer", "select", "iframe":
					return
				}
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
			if node.Type == html.ElementNode {
				switch node.Data {
				case "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "br", "section":
					text.WriteByte('\n')
				}
			}
		}
		walk(node)
		return text.String()
	}
	body := ""
	for _, name := range []string{"main", "article"} {
		if node := find(root, name); node != nil {
			if body = collect(node); len(strings.TrimSpace(body)) > 200 {
				break
			}
		}
	}
	if len(strings.TrimSpace(body)) <= 200 {
		body = collect(root)
	}
	lines := make([]string, 0)
	for _, line := range strings.Split(strings.ToValidUTF8(body, ""), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return CutString(strings.Join(lines, "\n"), limit)
}

func tidyPreviewText(value string, limit int) string {
	return CutString(strings.Join(strings.Fields(strings.ToValidUTF8(value, "")), " "), limit)
}

func parsePreviewPrice(raw string) float64 {
	match := pricePattern.FindString(raw)
	if match == "" {
		return 0
	}
	// 12,900은 천 단위, 12,90은 소수 구분으로 본다.
	if comma := strings.LastIndex(match, ","); comma >= 0 && comma > strings.LastIndex(match, ".") && len(match)-comma-1 != 3 {
		match = strings.ReplaceAll(match[:comma], ".", "") + "." + match[comma+1:]
	}
	price, err := strconv.ParseFloat(strings.TrimRight(strings.ReplaceAll(match, ",", ""), "."), 64)
	if err != nil || math.IsNaN(price) || math.IsInf(price, 0) || price > models.MaxDealPrice {
		return 0
	}
	return price
}

// 많은 쇼핑몰이 검색엔진용으로 넣어 둔 schema.org Product 정보를 읽는다.
func readProductData(raw string, result *models.LinkPreview, image *string) {
	var document any
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &document) != nil {
		return
	}
	var walk func(node any, depth int)
	walk = func(node any, depth int) {
		if depth > 6 {
			return
		}
		switch value := node.(type) {
		case []any:
			for _, child := range value {
				walk(child, depth+1)
			}
		case map[string]any:
			if graph, ok := value["@graph"]; ok {
				walk(graph, depth+1)
			}
			if !hasSchemaType(value["@type"], "Product") {
				return
			}
			if name, ok := value["name"].(string); ok && result.Title == "" {
				result.Title = tidyPreviewText(html.UnescapeString(name), 200)
			}
			if *image == "" {
				*image = firstString(value["image"])
			}
			offers := value["offers"]
			if list, ok := offers.([]any); ok && len(list) > 0 {
				offers = list[0]
			}
			if offer, ok := offers.(map[string]any); ok && result.Price <= 0 {
				for _, key := range []string{"price", "lowPrice"} {
					if price := parsePreviewPrice(fmt.Sprint(offer[key])); offer[key] != nil && price > 0 {
						result.Price = price
						result.Currency = strings.ToUpper(firstString(offer["priceCurrency"]))
						break
					}
				}
			}
		}
	}
	walk(document, 0)
}

func hasSchemaType(value any, expected string) bool {
	switch kind := value.(type) {
	case string:
		return kind == expected
	case []any:
		for _, child := range kind {
			if child == expected {
				return true
			}
		}
	}
	return false
}

func firstString(value any) string {
	switch kind := value.(type) {
	case string:
		return kind
	case []any:
		if len(kind) > 0 {
			return firstString(kind[0])
		}
	case map[string]any:
		return firstString(kind["url"])
	}
	return ""
}
