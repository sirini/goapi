package handlers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// 로그인이 선택인 공개 조회 API의 열람자 고유 번호를 반환한다.
// 토큰이 없거나 무효인 경우와 차단·탈퇴한 계정은 모두 비로그인 방문자(0)로 처리한다.
func viewerUid(c fiber.Ctx, service *services.Service) uint {
	userUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
	if userUid < 1 || !service.Auth.CanAuthenticate(uint(userUid)) {
		return 0
	}
	return uint(userUid)
}
