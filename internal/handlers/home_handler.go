package handlers

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type HomeHandler interface {
	ShowVersionHandler(c fiber.Ctx) error
	CountingVisitorHandler(c fiber.Ctx) error
	LoadSidebarLinkHandler(c fiber.Ctx) error
	LoadAllPostsHandler(c fiber.Ctx) error
	LoadPostsByIdHandler(c fiber.Ctx) error
	LoadSitemapHandler(c fiber.Ctx) error
	ImportedPostHandler(c fiber.Ctx) error
}

type NuboHomeHandler struct {
	service *services.Service
}

// services.Service 주입 받기
func NewNuboHomeHandler(service *services.Service) *NuboHomeHandler {
	return &NuboHomeHandler{service: service}
}

// 메세지 출력 테스트용 핸들러
func (h *NuboHomeHandler) ShowVersionHandler(c fiber.Ctx) error {
	return utils.Ok(c, &models.HomeVisitResult{
		Success:         true,
		OfficialWebsite: "nubohub.org",
		Version:         configs.Env.Version,
		License:         "MIT",
		Github:          "github.com/sirini/nubo",
	})
}

// 방문자 조회수 올리기 핸들러
func (h *NuboHomeHandler) CountingVisitorHandler(c fiber.Ctx) error {
	userUid := max(utils.ExtractUserUid(c.Get(models.AUTH_KEY)), 0)
	if userUid > 0 && !h.service.Auth.CanAuthenticate(uint(userUid)) {
		userUid = 0
	}
	h.service.Home.AddVisitorLog(uint(userUid))
	return utils.Ok(c, nil)
}

// 홈화면의 게시판 링크들 가져오기 핸들러
func (h *NuboHomeHandler) LoadSidebarLinkHandler(c fiber.Ctx) error {
	links, err := h.service.Home.GetSidebarLinks()
	if err != nil {
		return utils.Err(c, "Unable to load group/board links", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, links)
}

// 홈화면에서 모든 최근 게시글들 가져오기 (검색 지원) 핸들러
func (h *NuboHomeHandler) LoadAllPostsHandler(c fiber.Ctx) error {
	actionUserUid := viewerUid(c, h.service)
	param := models.HomeLoadAllPostParam{}
	if err := c.Bind().Query(&param); err != nil {
		return utils.Err(c, "Invalid parameter", models.CODE_INVALID_PARAMETER)
	}
	param.Keyword = utils.Escape(param.Keyword)
	// 0이면 맨 앞부터, 아니면 이 번호보다 오래된 글을 준다.
	if param.SinceUid < 1 {
		param.SinceUid = h.service.Board.GetMaxUid() + 1
	}

	parameter := models.HomePostParam{
		HomeLoadAllPostParam: models.HomeLoadAllPostParam{
			SinceUid: param.SinceUid,
			Bunch:    param.Bunch,
			Option:   models.Search(param.Option),
			Keyword:  param.Keyword,
		},
		UserUid:  actionUserUid,
		BoardUid: 0,
	}

	result, searching, err := h.service.Home.SearchLatestPosts(parameter)
	if err != nil {
		return utils.Err(c, "Failed to get latest posts", models.CODE_FAILED_OPERATION)
	}

	return c.JSON(models.HomeLatestResponse{
		ResponseCommon: models.ResponseCommon{Success: true, Result: result, Code: models.CODE_SUCCESS},
		Searching:      searching,
	})
}

// 홈화면에서 지정된 게시판 ID에 해당하는 최근 게시글들 가져오기 핸들러
func (h *NuboHomeHandler) LoadPostsByIdHandler(c fiber.Ctx) error {
	actionUserUid := viewerUid(c, h.service)
	id := c.Params("id")
	limit, err := strconv.ParseUint(c.Query("limit"), 10, 32)
	if err != nil || limit < 1 || limit > 100 {
		return utils.Err(c, "Invalid limit, not a valid number", models.CODE_INVALID_PARAMETER)
	}

	boardUid := h.service.Board.GetBoardUid(id)
	if boardUid < 1 {
		return utils.Err(c, "Invalid board id, unable to find board", models.CODE_INVALID_PARAMETER)
	}

	parameter := models.HomePostParam{
		HomeLoadAllPostParam: models.HomeLoadAllPostParam{
			SinceUid: h.service.Board.GetMaxUid() + 1,
			Bunch:    uint(limit),
			Option:   models.SEARCH_NONE,
			Keyword:  "",
		},
		UserUid:  actionUserUid,
		BoardUid: uint(boardUid),
	}
	items, err := h.service.Home.GetLatestPosts(parameter)
	if err != nil {
		return utils.Err(c, "Failed to get latest posts from specific board", models.CODE_FAILED_OPERATION)
	}

	// 그룹 회원이 아니면 게시판의 이름과 안내 글도 알려 주지 않는다.
	config := models.BoardConfig{}
	if h.service.Groups.CanEnter(actionUserUid, boardUid) {
		config = h.service.Board.GetBoardConfig(boardUid)
	}
	return utils.Ok(c, models.BoardHomePostResult{
		Items:  items,
		Config: config,
	})
}

// 사이트맵에 넣을 공개 주소들 가져오기 핸들러
func (h *NuboHomeHandler) LoadSitemapHandler(c fiber.Ctx) error {
	result, err := h.service.Home.GetSitemap()
	if err != nil {
		return utils.Err(c, "Failed to get public pages", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

// 다른 게시판 프로그램에서 쓰던 글 주소를 지금 주소로 바꿔 주는 핸들러. 글 번호만 알려 주므로 권한은 글 화면이 확인한다.
func (h *NuboHomeHandler) ImportedPostHandler(c fiber.Ctx) error {
	board, slug := c.Query("board"), c.Query("slug")
	oldId, _ := strconv.ParseUint(c.Query("id", "0"), 10, 32)
	if len(board) > 40 || len(slug) > 1000 || (board == "" && slug == "" && oldId < 1) {
		return utils.Err(c, "Invalid old address", models.CODE_INVALID_PARAMETER)
	}
	result, found := h.service.Home.FindImportedPost(board, uint(oldId), slug)
	if !found {
		// 옮겨 온 것이 없는 사이트면 웹이 다시 묻지 않는다.
		if !h.service.Home.HasImportedPosts() {
			return utils.Err(c, "Nothing was imported", models.CODE_FAILED_OPERATION)
		}
		return utils.Err(c, "Not found", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}
