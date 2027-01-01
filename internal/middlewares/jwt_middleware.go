package middlewares

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// 로그인 여부를 확인하는 미들웨어
func JWTMiddleware(canAuthenticate func(uint) bool) fiber.Handler {
	return func(c fiber.Ctx) error {
		actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
		if actionUserUid < 1 {
			return c.SendStatus(fiber.StatusUnauthorized)
		}
		if canAuthenticate == nil || !canAuthenticate(uint(actionUserUid)) {
			return c.SendStatus(fiber.StatusUnauthorized)
		}
		c.Locals("securityLogActor", uint(actionUserUid))
		return c.Next()
	}
}

// 최고 관리자이거나 이 관리 메뉴를 맡은 회원인지 확인하는 미들웨어
func AdminMiddleware(canAuthenticate func(uint) bool, staffCanOpen ...func(userUid uint, path string) bool) fiber.Handler {
	return func(c fiber.Ctx) error {
		actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
		if actionUserUid < 1 {
			return c.SendStatus(fiber.StatusUnauthorized)
		}
		if canAuthenticate == nil || !canAuthenticate(uint(actionUserUid)) {
			return c.SendStatus(fiber.StatusUnauthorized)
		}
		if actionUserUid != 1 && (len(staffCanOpen) < 1 || staffCanOpen[0] == nil || !staffCanOpen[0](uint(actionUserUid), c.Path())) {
			return utils.Err(c, "unauthorized: you are not an administrator", models.CODE_NOT_ADMIN)
		}
		c.Locals("securityLogActor", uint(actionUserUid))
		return c.Next()
	}
}
