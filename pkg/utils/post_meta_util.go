package utils

import (
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/pkg/models"
)

// 표지는 이 사이트에 올린 그림만 쓴다. 다른 주소를 넣어 목록을 보는 사람을 추적하지 못하게 한다.
var localCover = regexp.MustCompile(`^/upload/[\w./-]+\.(?i:webp|avif|png|jpe?g|gif)$`)

func CleanPostMeta(meta models.PostMeta) models.PostMeta {
	summary := []rune(strings.Join(strings.Fields(meta.Summary), " "))
	meta.Summary = Escape(string(summary[:min(len(summary), models.MaxPostSummary)]))
	if len(meta.Cover) > 300 || strings.Contains(meta.Cover, "..") || !localCover.MatchString(meta.Cover) {
		meta.Cover = ""
	}
	return meta
}

// 두 항목을 모르는 앱이 글을 고칠 때는 nil을 돌려주어 저장한 값을 그대로 둔다.
func checkPostMeta(c fiber.Ctx, form map[string][]string) *models.PostMeta {
	_, hasSummary := form["summary"]
	_, hasCover := form["cover"]
	if !hasSummary && !hasCover {
		return nil
	}
	meta := CleanPostMeta(models.PostMeta{Summary: c.FormValue("summary"), Cover: c.FormValue("cover")})
	return &meta
}
