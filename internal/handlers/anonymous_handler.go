package handlers

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/securitylog"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type AnonymousHandler interface {
	AnonymousLoadHandler(c fiber.Ctx) error
	AnonymousEnableHandler(c fiber.Ctx) error
	HideAnonymousHandler(c fiber.Ctx) error
}

type NuboAnonymousHandler struct{ service *services.Service }

func NewNuboAnonymousHandler(service *services.Service) *NuboAnonymousHandler {
	return &NuboAnonymousHandler{service: service}
}

func (h *NuboAnonymousHandler) AnonymousLoadHandler(c fiber.Ctx) error {
	boardUid, ok := queryUid(c, "boardUid")
	if !ok {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	state, err := h.service.Anonymous.GetState(boardUid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, state)
}

func (h *NuboAnonymousHandler) AnonymousEnableHandler(c fiber.Ctx) error {
	param := models.AnonymousBoardParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	state, err := h.service.Anonymous.Enable(param.BoardUid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, state)
}

// HideAnonymousHandler는 익명 게시판에 글이나 댓글을 쓰고 고치고 지우는 요청을 운영 기록에 남기지 않는다.
// 로그인이 만료돼 거절된 첫 요청도 시각과 IP를 남기므로 로그인 확인보다 먼저 거쳐야 한다.
func (h *NuboAnonymousHandler) HideAnonymousHandler(c fiber.Ctx) error {
	if h.service.Anonymous.IsAnonymous(requestBoardUid(c)) {
		securitylog.Hide(c)
	}
	return c.Next()
}

// 게시판 번호는 주소, 글쓰기 양식, JSON 본문 가운데 한 곳에 있다.
func requestBoardUid(c fiber.Ctx) uint {
	if strings.HasPrefix(c.Get(fiber.HeaderContentType), fiber.MIMEApplicationJSON) {
		param := models.AnonymousBoardParam{}
		if json.Unmarshal(c.Body(), &param) == nil && param.BoardUid > 0 {
			return param.BoardUid
		}
	}
	uid, err := strconv.ParseUint(c.FormValue("boardUid"), 10, 32)
	if err != nil {
		return 0
	}
	return uint(uid)
}

// 익명 글을 쓴 브라우저가 보낸 열쇠
func anonymousKey(c fiber.Ctx) string { return c.Get(models.ANONYMOUS_KEY_HEADER) }
