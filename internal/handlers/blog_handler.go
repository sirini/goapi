package handlers

import (
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/templates"
	"github.com/sirini/goapi/pkg/utils"
)

type BlogHandler interface {
	BlogRssLoadHandler(c fiber.Ctx) error
}

type NuboBlogHandler struct {
	service *services.Service
}

// services.Service 주입 받기
func NewNuboBlogHandler(service *services.Service) *NuboBlogHandler {
	return &NuboBlogHandler{service: service}
}

// 글 제목이나 이름이 RSS의 XML 구조를 깨거나 새 항목을 끼워 넣지 못하게 이스케이프한다.
func rssText(value string) string {
	var buffer strings.Builder
	if err := xml.EscapeText(&buffer, []byte(value)); err != nil {
		return ""
	}
	return buffer.String()
}

// RSS 불러오기 핸들러
func (h *NuboBlogHandler) BlogRssLoadHandler(c fiber.Ctx) error {
	c.Set("Content-Type", "application/rss+xml; charset=UTF-8")
	id := c.Params("id")
	boardUid := h.service.Board.GetBoardUid(id)
	config := h.service.Board.GetBoardConfig(boardUid)

	if boardUid < 1 || config.Uid < 1 || config.Level.List == models.GROUP_ONLY_LEVEL {
		return c.SendString(`<error>Invalid board id.</error>`)
	}

	posts, err := h.service.Blog.GetLatestPosts(boardUid, 50)
	if err != nil {
		return c.SendString(`<error>Unable to load the latest posts from server, please visit website instead.</error>`)
	}

	// 본문 보기에 레벨이나 포인트가 필요한 게시판은 제목만 공개한다.
	canReadBody := config.Level.View <= 0 && config.Point.View >= 0
	latestDate := ""
	var items []string
	for _, post := range posts {
		writer, err := h.service.User.GetUserInfo(post.UserUid)
		if err != nil {
			return c.SendString(`<error>Unable to find the information of writer.</error>`)
		}

		description := ""
		if canReadBody {
			description = post.Content
		}
		t := time.UnixMilli(int64(post.Submitted))
		pubDate := t.Format(time.RFC1123)
		item := fmt.Sprintf(`<item>
          <title>%s</title>
          <link>%s/board/%s/%d</link>
          <description>%s</description>
          <author>%s</author>
          <pubDate>%s</pubDate>
          <guid isPermaLink="true">%s/board/%s/%d</guid>
        </item>`,
			rssText(utils.Unescape(post.Title)),
			configs.Env.Domain, config.Id, post.Uid,
			rssText(description),
			rssText(utils.Unescape(writer.Name)),
			pubDate,
			configs.Env.Domain, config.Id, post.Uid,
		)
		items = append(items, item)

		if len(latestDate) < 1 {
			latestDate = pubDate
		}
	}

	var rss string
	rss = strings.ReplaceAll(templates.RssBody, "#BLOG.TITLE#", rssText(utils.Unescape(config.Name)))
	rss = strings.ReplaceAll(rss, "#BLOG.LINK#", fmt.Sprintf("%s/board/%s", configs.Env.Domain, config.Id))
	rss = strings.ReplaceAll(rss, "#BLOG.INFO#", rssText(utils.Unescape(config.Info)))
	rss = strings.ReplaceAll(rss, "#BLOG.LANG#", "ko-kr")
	rss = strings.ReplaceAll(rss, "#BLOG.DATE#", latestDate)
	rss = strings.ReplaceAll(rss, "#BLOG.GENERATOR#", fmt.Sprintf("NUBO %s", configs.Env.Version))
	rss = strings.ReplaceAll(rss, "#BLOG.ITEM#", strings.Join(items, ""))

	return c.SendString(rss)
}
