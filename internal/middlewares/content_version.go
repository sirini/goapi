package middlewares

import (
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/pkg/utils"
)

// 다른 사람에게 보이는 내용을 바꾸지 않는 요청. 여기 없는 변경 요청은 모두 내용 변경으로 본다.
var privateMutations = []string{
	"/home/page-visit", "/board/hit", "/home/noti/", "/board/scrap", "/chat/", "/push/",
	"/auth/refresh", "/auth/android/refresh", "/auth/signin", "/auth/logout", "/auth/checkemail", "/auth/checkname",
	"/auth/user/consent", "/auth/user/contact", "/auth/user/session", "/auth/newsletter",
	"/editor/upload/images", "/editor/draft", "/editor/link/preview", "/editor/ai/assist",
}

func changesContent(method string, path string) bool {
	if method == fiber.MethodGet || method == fiber.MethodHead || method == fiber.MethodOptions {
		return false
	}
	for _, private := range privateMutations {
		if strings.Contains(path, private) {
			return false
		}
	}
	return true
}

// CountContentChanges는 내용을 바꾸는 요청이 끝날 때마다 기록을 남긴다.
// 핸들러가 utils.ChangedPost로 범위를 알려 주지 않으면(실패한 요청 포함) 전부 바뀐 것으로 남긴다.
func CountContentChanges(c fiber.Ctx) error {
	if !changesContent(c.Method(), c.Path()) {
		return c.Next()
	}
	changes.Begin()
	defer func() {
		board, post := utils.ChangedScope(c)
		changes.End(changes.Change{Board: board, Post: post})
	}()
	return c.Next()
}

// ContentVersionHandler는 DB를 읽지 않고 since번 이후의 변경 기록을 돌려준다. 웹 서버만 쓴다.
func ContentVersionHandler(c fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	since, err := strconv.ParseUint(c.Query("since", "0"), 10, 64)
	if err != nil {
		return c.SendStatus(fiber.StatusBadRequest)
	}
	return c.JSON(changes.Since(c.Query("boot"), since))
}
