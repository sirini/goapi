package middlewares

import (
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gofiber/fiber/v3"
)

// 화면에 보이는 내용이 바뀔 수 있는 요청이 끝날 때마다 올라가는 번호.
// 웹 서버는 이 번호가 그대로인 동안에만 저장해 둔 화면을 다시 쓴다.
var (
	contentBoot    = strconv.FormatInt(time.Now().UnixNano(), 36)
	contentChanges atomic.Uint64
)

// 다른 사람에게 보이는 내용을 바꾸지 않는 요청. 여기 없는 변경 요청은 모두 내용 변경으로 본다.
var privateMutations = []string{
	"/home/page-visit", "/home/noti/", "/chat/", "/push/",
	"/auth/refresh", "/auth/android/refresh", "/auth/signin", "/auth/logout", "/auth/checkemail", "/auth/checkname",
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

// CountContentChanges는 처리가 끝난 뒤에 번호를 올려, 바뀌기 전 내용이 새 번호로 저장되지 않게 한다.
// 실패한 요청도 일부를 바꿨을 수 있으므로 함께 센다.
func CountContentChanges(c fiber.Ctx) error {
	if !changesContent(c.Method(), c.Path()) {
		return c.Next()
	}
	defer contentChanges.Add(1)
	return c.Next()
}

// ContentVersionHandler는 DB를 읽지 않고 현재 번호만 돌려준다. GOAPI를 다시 시작하면 앞부분이 바뀐다.
func ContentVersionHandler(c fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	return c.SendString(contentBoot + "-" + strconv.FormatUint(contentChanges.Load(), 36))
}
