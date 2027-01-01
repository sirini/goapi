package utils

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/gofiber/fiber/v3"
	"github.com/microcosm-cc/bluemonday"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

var (
	once           sync.Once
	sanitizePolicy *bluemonday.Policy
)

// int 절대값 구하기
func Abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// 글 작성/수정 시 파라미터 검사 및 타입 변환
func CheckWriteParams(c fiber.Ctx) (models.EditorWriteParam, error) {
	result := models.EditorWriteParam{}
	actionUserUid := ExtractUserUid(c.Get(models.AUTH_KEY))
	boardUid, err := strconv.ParseUint(c.FormValue("boardUid"), 10, 32)
	if err != nil {
		return result, err
	}
	categoryUid, err := strconv.ParseUint(c.FormValue("categoryUid"), 10, 32)
	if err != nil {
		return result, err
	}
	isNotice, err := strconv.ParseBool(c.FormValue("isNotice"))
	if err != nil {
		return result, err
	}
	isSecret, err := strconv.ParseBool(c.FormValue("isSecret"))
	if err != nil {
		return result, err
	}

	var commentsClosed *bool
	if raw := c.FormValue("commentsClosed"); raw != "" {
		closed, err := strconv.ParseBool(raw)
		if err != nil {
			return result, err
		}
		commentsClosed = &closed
	}

	fields, poll, err := checkPostExtras(c)
	if err != nil {
		return result, err
	}

	title := Escape(c.FormValue("title"))
	if len(title) < 2 {
		return result, fmt.Errorf("invalid title, too short")
	}
	title = CutString(title, 299)

	content := Sanitize(c.FormValue("content"))
	if len(content) < 2 {
		return result, fmt.Errorf("invalid content, too short")
	}

	tags := c.FormValue("tags")
	tagArr := strings.Split(tags, ",")

	fileSizeLimit, _ := strconv.ParseInt(configs.Env.FileSizeLimit, 10, 32)
	form, err := c.MultipartForm()
	if err != nil {
		return result, err
	}
	attachments := form.File["attachments[]"]
	if len(attachments) > 0 {
		var totalFileSize int64
		for _, fileHeader := range attachments {
			totalFileSize += fileHeader.Size
		}

		if totalFileSize > fileSizeLimit {
			return result, fmt.Errorf("uploaded files exceed size limitation")
		}
	}

	deal, err := checkDealParams(c, form.Value)
	if err != nil {
		return result, err
	}
	itemUids, err := checkItemUids(c, form.Value)
	if err != nil {
		return result, err
	}

	result = models.EditorWriteParam{
		Deal:     deal,
		ItemUids: itemUids,

		CommentsClosed: commentsClosed,
		Fields:         fields,
		Poll:           poll,
		Meta:           checkPostMeta(c, form.Value),

		Context:     c,
		BoardUid:    uint(boardUid),
		UserUid:     uint(actionUserUid),
		CategoryUid: uint(categoryUid),
		Title:       title,
		Content:     content,
		Files:       attachments,
		Tags:        tagArr,
		IsNotice:    isNotice,
		IsSecret:    isSecret,
		ClientKey:   strings.ToLower(strings.TrimSpace(c.Get(models.CLIENT_HEADER))),
		AppVersion:  CutString(strings.TrimSpace(c.Get(models.APP_VERSION_HEADER)), 40),
	}
	if !models.IsSenstaClient(result.ClientKey) {
		result.ClientKey = ""
		result.AppVersion = ""
	}
	return result, nil
}

// (한글 포함) 문자열 안전하게 자르기
func CutString(s string, max int) string {
	runeCount := 0
	for i := range s {
		runeCount++
		if runeCount > max {
			return s[:i]
		}
	}
	return s
}

// 본문에 삽입하는 프레임은 외부 https 주소만 허용한다.
var embedURLPattern = regexp.MustCompile(`^(?i:https:)?//[^/\\]`)

// Sanitize 정책 초기화
func initSanitizePolicy() {
	sanitizePolicy = bluemonday.NewPolicy()
	allowedTags := []string{
		"a",
		"b",
		"blockquote",
		"br",
		"caption",
		"code",
		"col",
		"colgroup",
		"details",
		"div",
		"em",
		"figcaption",
		"figure",
		"h1",
		"h2",
		"h3",
		"h4",
		"h5",
		"h6",
		"hr",
		"i",
		"iframe",
		"img",
		"li",
		"mark",
		"nl",
		"ol",
		"p",
		"pre",
		"s",
		"span",
		"strike",
		"strong",
		"summary",
		"table",
		"tbody",
		"td",
		"th",
		"thead",
		"tr",
		"ul",
	}
	sanitizePolicy.AllowElements(allowedTags...)
	sanitizePolicy.AllowAttrs("style", "class").OnElements(allowedTags...)
	sanitizePolicy.AllowAttrs("href", "name", "target").OnElements("a")
	sanitizePolicy.AllowAttrs("src", "alt").OnElements("img")
	// 편집기가 다시 열 때 읽는 표시. 빠지면 글을 고치는 순간 영상, 사진 정렬, 합친 칸이 사라진다.
	sanitizePolicy.AllowAttrs("data-align").Matching(regexp.MustCompile(`^(?:left|center|right)$`)).OnElements("img", "figure")
	sanitizePolicy.AllowAttrs("width", "height").Matching(regexp.MustCompile(`^[1-9][0-9]{0,4}$`)).OnElements("img")
	sanitizePolicy.AllowAttrs("data-photo-row").Matching(regexp.MustCompile(`^[1-3]$`)).OnElements("div")
	sanitizePolicy.AllowAttrs("data-callout").Matching(regexp.MustCompile(`^(?:note|tip|warn)$`)).OnElements("div")
	sanitizePolicy.AllowAttrs("data-item-card").Matching(regexp.MustCompile(`^$`)).OnElements("div")
	sanitizePolicy.AllowAttrs("data-youtube-video").Matching(regexp.MustCompile(`^(?:true)?$`)).OnElements("div")
	sanitizePolicy.AllowAttrs("colspan", "rowspan").Matching(regexp.MustCompile(`^[1-9][0-9]{0,2}$`)).OnElements("td", "th")
	sanitizePolicy.AllowAttrs("colwidth").Matching(regexp.MustCompile(`^[0-9]{1,5}(?:,[0-9]{1,5})*$`)).OnElements("td", "th")
	sanitizePolicy.AllowAttrs("start").Matching(regexp.MustCompile(`^[0-9]{1,9}$`)).OnElements("ol")
	sanitizePolicy.AllowAttrs(
		"allowfullscreen",
		"autoplay",
		"disablekbcontrols",
		"enableiframeapi",
		"endtime",
		"height",
		"ivloadpolicy",
		"loop",
		"modestbranding",
		"origin",
		"playlist",
		"start",
		"width",
	).OnElements("iframe")
	sanitizePolicy.AllowAttrs("src").Matching(embedURLPattern).OnElements("iframe")

	// 스킴을 지정하지 않으면 javascript: 같은 실행 가능한 주소가 그대로 저장된다.
	sanitizePolicy.RequireParseableURLs(true)
	sanitizePolicy.AllowRelativeURLs(true)
	sanitizePolicy.AllowURLSchemes("http", "https", "mailto", "tel")
	sanitizePolicy.AllowDataURIImages()
}

// 게시글/댓글 상태값 반환
func GetContentStatus(isNotice bool, isSecret bool) models.Status {
	status := models.CONTENT_NORMAL
	if isNotice {
		status = models.CONTENT_NOTICE
	} else if isSecret {
		status = models.CONTENT_SECRET
	}
	return status
}

// Sanitize 정책 가져오기
func getSanitizePolicy() *bluemonday.Policy {
	once.Do(initSanitizePolicy)
	return sanitizePolicy
}

// 입력 문자열 중 HTML 태그들은 허용된 것만 남겨두기
func Sanitize(input string) string {
	policy := getSanitizePolicy()
	return policy.Sanitize(input)
}

var nonAlphaNumPattern = regexp.MustCompile(`[^\p{L}\d]`)

// 순수한 문자(영어는 소문자), 숫자만 남기고 특수기호, 공백 등은 제거
func Purify(input string) string {
	result := nonAlphaNumPattern.ReplaceAllString(input, "")
	return strings.ToLower(result)
}
