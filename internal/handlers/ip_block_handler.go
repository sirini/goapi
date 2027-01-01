package handlers

import (
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/securitylog"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type IpBlockHandler interface {
	Guard(c fiber.Ctx) error
	IpBlockListHandler(c fiber.Ctx) error
	IpBlockRemoveHandler(c fiber.Ctx) error
	IpBlockSaveHandler(c fiber.Ctx) error
}

type NuboIpBlockHandler struct{ service *services.Service }

func NewNuboIpBlockHandler(service *services.Service) *NuboIpBlockHandler {
	return &NuboIpBlockHandler{service: service}
}

// 막은 주소에서도 할 수 있는 요청. 읽는 데 필요하거나, 탈퇴와 수신 거부처럼 회원의 권리인 것이다.
// 로그인은 관리자가 스스로를 가두지 않도록 SigninHandler가 비밀번호를 확인한 뒤에 막는다.
var openToBlocked = []string{
	"/auth/signin", "/auth/logout", "/auth/refresh", "/auth/android/refresh", "/auth/account", "/auth/apple/account",
	"/auth/apple/delete/nonce", "/auth/newsletter", "/auth/user/consent", "/auth/user/session",
	"/home/page-visit", "/board/hit", "/home/noti/checked", "/chat/read",
}

// 조회처럼 보이지만 가입이나 로그인으로 이어지는 요청
func startsSocialLogin(path string) bool {
	return strings.Contains(path, "/auth/") && (strings.HasSuffix(path, "/request") || strings.HasSuffix(path, "/callback"))
}

func closedToBlocked(method string, path string) bool {
	path = strings.ToLower(strings.TrimRight(path, "/"))
	if method == fiber.MethodGet || method == fiber.MethodHead || method == fiber.MethodOptions {
		return startsSocialLogin(path)
	}
	path = strings.TrimPrefix(path, "/"+strings.ToLower(configs.Env.GoapiBase))
	for _, open := range openToBlocked {
		if path == open || strings.HasPrefix(path, open+"/") {
			return false
		}
	}
	return true
}

// Guard는 막은 주소에서 온 가입, 로그인, 글쓰기를 거절한다. 읽는 것은 막지 않는다.
func (h *NuboIpBlockHandler) Guard(c fiber.Ctx) error {
	if !closedToBlocked(c.Method(), c.Path()) || !h.service.IpBlock.IsBlocked(securitylog.RequestPeer(c)) {
		return c.Next()
	}
	if utils.ExtractUserUid(c.Get(models.AUTH_KEY)) == 1 {
		return c.Next()
	}
	if c.Method() == fiber.MethodGet {
		return c.Redirect().To(configs.Env.Domain + "/auth/login?oauth=blocked")
	}
	return utils.Err(c, services.ErrIpBlocked.Error(), models.CODE_FAILED_OPERATION)
}

func (h *NuboIpBlockHandler) IpBlockListHandler(c fiber.Ctx) error {
	list, err := h.service.IpBlock.GetBlocks(securitylog.RequestPeer(c))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, list)
}

func (h *NuboIpBlockHandler) IpBlockSaveHandler(c fiber.Ctx) error {
	param := models.IpBlockParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.IpBlock.Save(param, signedInUid(c), securitylog.RequestPeer(c)); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return h.IpBlockListHandler(c)
}

func (h *NuboIpBlockHandler) IpBlockRemoveHandler(c fiber.Ctx) error {
	uid, ok := queryUid(c, "uid")
	if !ok {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.IpBlock.Remove(uid); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return h.IpBlockListHandler(c)
}
