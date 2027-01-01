package handlers

import (
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type AdminHandler interface {
	BadgeDefinitionCreateHandler(c fiber.Ctx) error
	BadgeDefinitionListHandler(c fiber.Ctx) error
	BadgeDefinitionModifyHandler(c fiber.Ctx) error
	BadgeGrantHandler(c fiber.Ctx) error
	BoardGeneralLoadHandler(c fiber.Ctx) error
	ChangeGroupAdminHandler(c fiber.Ctx) error
	ChangeGroupIdHandler(c fiber.Ctx) error
	CreateBoardHandler(c fiber.Ctx) error
	CreateGroupHandler(c fiber.Ctx) error
	CreateUserHandler(c fiber.Ctx) error
	DashboardUploadUsageHandler(c fiber.Ctx) error
	DashboardItemLoadHandler(c fiber.Ctx) error
	DashboardStatisticLoadHandler(c fiber.Ctx) error
	GetAdminCandidatesHandler(c fiber.Ctx) error
	GroupGeneralLoadHandler(c fiber.Ctx) error
	GroupListLoadHandler(c fiber.Ctx) error
	LatestCommentSearchHandler(c fiber.Ctx) error
	LatestPostSearchHandler(c fiber.Ctx) error
	MailStatusHandler(c fiber.Ctx) error
	MailDeliveryListHandler(c fiber.Ctx) error
	MailCampaignListHandler(c fiber.Ctx) error
	MailCampaignLoadHandler(c fiber.Ctx) error
	MailCampaignPreviewHandler(c fiber.Ctx) error
	MailCampaignSaveHandler(c fiber.Ctx) error
	MailCampaignTestHandler(c fiber.Ctx) error
	MailCampaignPrepareHandler(c fiber.Ctx) error
	MailCampaignSendHandler(c fiber.Ctx) error
	SignupInviteCreateHandler(c fiber.Ctx) error
	SignupInviteListHandler(c fiber.Ctx) error
	SignupInviteRevokeHandler(c fiber.Ctx) error
	ModifyBoardHandler(c fiber.Ctx) error
	RemoveBoardHandler(c fiber.Ctx) error
	RemoveCommentHandler(c fiber.Ctx) error
	RemovePostHandler(c fiber.Ctx) error
	RemoveGroupHandler(c fiber.Ctx) error
	RemoveUserHandler(c fiber.Ctx) error
	ReportListSearchHandler(c fiber.Ctx) error
	ShowSimilarBoardIdHandler(c fiber.Ctx) error
	ShowSimilarGroupIdHandler(c fiber.Ctx) error
	UserInfoLoadHandler(c fiber.Ctx) error
	UserBadgeListHandler(c fiber.Ctx) error
	UserInfoModifyHandler(c fiber.Ctx) error
	UserListLoadHandler(c fiber.Ctx) error
	SkinSettingsLoadHandler(c fiber.Ctx) error
	SkinSettingModifyHandler(c fiber.Ctx) error
	ReportResolveHandler(c fiber.Ctx) error
}

func (h *NuboAdminHandler) SignupInviteListHandler(c fiber.Ctx) error {
	items, err := h.service.Auth.ListSignupInvites(100)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, items)
}

func (h *NuboAdminHandler) SignupInviteCreateHandler(c fiber.Ctx) error {
	param := models.SignupInviteCreateParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	createdBy := uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	result, err := h.service.Auth.CreateSignupInvite(param, createdBy)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboAdminHandler) SignupInviteRevokeHandler(c fiber.Ctx) error {
	uid, err := strconv.ParseUint(c.Params("uid"), 10, 32)
	if err != nil || uid < 1 {
		return utils.Err(c, "invalid invitation id", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Auth.RevokeSignupInvite(uint(uid)); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

func (h *NuboAdminHandler) MailStatusHandler(c fiber.Ctx) error {
	return utils.Ok(c, h.service.Admin.GetMailStatus())
}

func (h *NuboAdminHandler) MailDeliveryListHandler(c fiber.Ctx) error {
	page, _ := strconv.ParseUint(c.Query("page", "1"), 10, 32)
	limit, _ := strconv.ParseUint(c.Query("limit", "20"), 10, 32)
	result, err := h.service.Admin.GetMailDeliveries(models.MailDeliveryListParam{
		Page:  uint(page),
		Limit: uint(limit),
	})
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboAdminHandler) MailCampaignListHandler(c fiber.Ctx) error {
	limit, _ := strconv.ParseUint(c.Query("limit", "20"), 10, 32)
	result, err := h.service.Admin.GetMailCampaigns(uint(limit))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboAdminHandler) MailCampaignLoadHandler(c fiber.Ctx) error {
	uid, err := strconv.ParseUint(c.Params("uid"), 10, 32)
	if err != nil || uid < 1 {
		return utils.Err(c, "invalid campaign id", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Admin.GetMailCampaign(uint(uid))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboAdminHandler) MailCampaignPreviewHandler(c fiber.Ctx) error {
	param := models.MailCampaignPreviewParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Admin.PreviewMailCampaign(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, result)
}

func (h *NuboAdminHandler) MailCampaignSaveHandler(c fiber.Ctx) error {
	param := models.MailCampaignSaveParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Admin.SaveMailCampaign(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboAdminHandler) MailCampaignTestHandler(c fiber.Ctx) error {
	uid, err := mailCampaignUid(c)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Admin.SendMailCampaignTest(uid); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

func (h *NuboAdminHandler) MailCampaignPrepareHandler(c fiber.Ctx) error {
	uid, err := mailCampaignUid(c)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Admin.PrepareMailCampaign(uid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboAdminHandler) MailCampaignSendHandler(c fiber.Ctx) error {
	uid, err := mailCampaignUid(c)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Admin.SendMailCampaign(uid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func mailCampaignUid(c fiber.Ctx) (uint, error) {
	uid, err := strconv.ParseUint(c.Params("uid"), 10, 32)
	if err != nil || uid < 1 {
		return 0, fmt.Errorf("invalid campaign id")
	}
	return uint(uid), nil
}

func (h *NuboAdminHandler) SkinSettingsLoadHandler(c fiber.Ctx) error {
	setting, err := h.service.Admin.GetSkinSettings()
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	// 받은 맵은 여러 요청이 함께 쓰므로 고치지 않고 복사한다.
	setting = maps.Clone(setting)
	if services.MediumPhotosReady() {
		setting["mediumPhotos"] = "1"
	}
	if h.service.Consent != nil {
		maps.Copy(setting, h.service.Consent.PublicSettings())
	}
	if h.service.Site != nil {
		maps.Copy(setting, h.service.Site.PublicSettings())
	}
	return utils.Ok(c, setting)
}

func (h *NuboAdminHandler) SkinSettingModifyHandler(c fiber.Ctx) error {
	param := models.AdminSkinSettingParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Admin.SetSkinSetting(param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, nil)
}

func (h *NuboAdminHandler) ReportResolveHandler(c fiber.Ctx) error {
	param := models.AdminReportResolveParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Admin.ResolveReport(param); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

type NuboAdminHandler struct {
	service *services.Service
}

// services.Service 주입 받기
func NewNuboAdminHandler(service *services.Service) *NuboAdminHandler {
	return &NuboAdminHandler{service: service}
}

// 게시판 설정값 및 그룹 목록 불러오는 핸들러
func (h *NuboAdminHandler) BoardGeneralLoadHandler(c fiber.Ctx) error {
	id := c.Query("id")
	boardUid := h.service.Board.GetBoardUid(id)
	if boardUid < 1 {
		return utils.Err(c, "Invalid board ID", models.CODE_INVALID_PARAMETER)
	}
	config := h.service.Board.GetBoardConfig(boardUid)
	if config.Uid < 1 {
		return utils.Err(c, "Failed to load configuration", models.CODE_FAILED_OPERATION)
	}
	// 그룹에 맡긴 게시판이면 맡기기 전의 레벨을 보여 준다. 저장할 때도 그 레벨로 받는다.
	if err := h.service.Groups.FillLevels(&config); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}

	pairs := make([]models.Pair, 0)
	groups := h.service.Admin.GetGroupList()
	for _, group := range groups {
		pair := models.Pair{
			Uid:  group.Uid,
			Name: group.Id,
		}
		pairs = append(pairs, pair)
	}

	categories, err := h.service.Admin.GetBoardCategories(boardUid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, models.AdminBoardResult{
		Categories: categories,
		Config:     config,
		Groups:     pairs,
	})
}

// 그룹 관리자 변경하기 핸들러
func (h *NuboAdminHandler) ChangeGroupAdminHandler(c fiber.Ctx) error {
	groupUid, err := strconv.ParseUint(c.FormValue("groupUid"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	newAdminUid, err := strconv.ParseUint(c.FormValue("targetUserUid"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	if err := h.service.Groups.CheckGroupManager(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), uint(groupUid)); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	err = h.service.Admin.ChangeGroupAdmin(uint(groupUid), uint(newAdminUid))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

// 그룹 ID 변경하기 핸들러
func (h *NuboAdminHandler) ChangeGroupIdHandler(c fiber.Ctx) error {
	param := models.AdminGroupChangeParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	err := h.service.Admin.ChangeGroupId(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

// 게시판 생성하기 핸들러
func (h *NuboAdminHandler) CreateBoardHandler(c fiber.Ctx) error {
	param := models.AdminBoardCreateParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	boardUid, err := h.service.Admin.CreateNewBoard(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, boardUid)
}

// 그룹 생성하기 핸들러
func (h *NuboAdminHandler) CreateGroupHandler(c fiber.Ctx) error {
	param := models.AdminGroupCreateParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Admin.CreateNewGroup(param.NewGroupId)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, result)
}

// 사용자 계정 생성하기 핸들러
func (h *NuboAdminHandler) CreateUserHandler(c fiber.Ctx) error {
	param := models.AdminUserCreateParam{}
	if err := c.Bind().Form(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	param.Name = utils.Escape(param.Name)
	param.Signature = utils.Escape(param.Signature)

	newUserUid, err := h.service.Admin.CreateNewUser(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, newUserUid)
}

// 대시보드에서 업로드 폴더의 총 사용량 가져오는 핸들러
func (h *NuboAdminHandler) DashboardUploadUsageHandler(c fiber.Ctx) error {
	path := utils.UploadDirectory()
	size := h.service.Admin.GetDashboardUploadUsage(path)
	return utils.Ok(c, size)
}

// 대시보드에서 그룹,게시판,회원 목록들 불러오는 핸들러
func (h *NuboAdminHandler) DashboardItemLoadHandler(c fiber.Ctx) error {
	bunch, err := strconv.ParseUint(c.Query("limit"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	items := h.service.Admin.GetDashboardItems(uint(bunch))
	return utils.Ok(c, items)
}

// 대시보드에서 통계 데이터 불러오는 핸들러
func (h *NuboAdminHandler) DashboardStatisticLoadHandler(c fiber.Ctx) error {
	bunch, err := strconv.ParseUint(c.Query("limit"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	statistics := h.service.Admin.GetDashboardStatistics(uint(bunch))
	return utils.Ok(c, statistics)
}

// 관리자 변경 시 후보군 출력하는 핸들러
func (h *NuboAdminHandler) GetAdminCandidatesHandler(c fiber.Ctx) error {
	name, err := url.QueryUnescape(c.FormValue("name"))
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	name = utils.Escape(name)
	if len(name) < 2 {
		return utils.Err(c, "Invalid name, too short", models.CODE_INVALID_PARAMETER)
	}
	bunch, err := strconv.ParseUint(c.FormValue("limit"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	candidates, err := h.service.Admin.GetBoardAdminCandidates(name, uint(bunch))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, candidates)
}

// 그룹 설정 및 소속 게시판 목록 반환하는 핸들러
func (h *NuboAdminHandler) GroupGeneralLoadHandler(c fiber.Ctx) error {
	groupId := c.Query("id")
	config := h.service.Admin.GetGroupConfig(groupId)
	boards, err := h.service.Admin.GetBoardList(config.Uid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	return utils.Ok(c, models.AdminGroupListResult{
		Config: config,
		Boards: boards,
	})
}

// 그룹 목록 가져오는 핸들러
func (h *NuboAdminHandler) GroupListLoadHandler(c fiber.Ctx) error {
	list := h.service.Admin.GetGroupList()
	return utils.Ok(c, list)
}

// 댓글 검색하는 핸들러
func (h *NuboAdminHandler) LatestCommentSearchHandler(c fiber.Ctx) error {
	page, err := strconv.ParseUint(c.Query("page"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	limit, err := strconv.ParseUint(c.Query("limit"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	option, err := strconv.ParseUint(c.Query("option"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	keyword, err := url.QueryUnescape(c.Query("keyword"))
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	keyword = utils.Escape(keyword)

	param := models.AdminLatestParam{
		Page:    uint(page),
		Limit:   uint(limit),
		Option:  models.Search(option),
		Keyword: keyword,
	}
	comments := h.service.Admin.GetSearchedComments(param)
	return utils.Ok(c, comments)
}

// 게시글 검색하는 핸들러
func (h *NuboAdminHandler) LatestPostSearchHandler(c fiber.Ctx) error {
	option, err := strconv.ParseUint(c.Query("option"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	page, err := strconv.ParseUint(c.Query("page"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	limit, err := strconv.ParseUint(c.Query("limit"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	keyword, err := url.QueryUnescape(c.FormValue("keyword"))
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	keyword = utils.Escape(keyword)

	param := models.AdminLatestParam{
		Page:    uint(page),
		Limit:   uint(limit),
		Option:  models.Search(option),
		Keyword: keyword,
	}
	result := h.service.Admin.GetSearchedPosts(param)
	return utils.Ok(c, result)
}

// 게시판 설정 수정하기 핸들러
func (h *NuboAdminHandler) ModifyBoardHandler(c fiber.Ctx) error {
	param := models.AdminBoardModifyParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Groups.CheckManager(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), param.BoardUid); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	if err := h.service.Admin.ModifyExistBoard(param); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

// 게시판 삭제하기 핸들러
func (h *NuboAdminHandler) RemoveBoardHandler(c fiber.Ctx) error {
	boardUid, err := strconv.ParseUint(c.Query("boardUid"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	err = h.service.Admin.RemoveBoard(uint(boardUid))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

// 댓글 삭제하기 핸들러
func (h *NuboAdminHandler) RemoveCommentHandler(c fiber.Ctx) error {
	targets := strings.Split(c.FormValue("targets"), ",")
	for _, target := range targets {
		commentUid, err := strconv.ParseUint(target, 10, 32)
		if err != nil {
			return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
		}
		h.service.Admin.RemoveComment(uint(commentUid))
	}
	return utils.Ok(c, nil)
}

// 게시글 삭제하기 핸들러
func (h *NuboAdminHandler) RemovePostHandler(c fiber.Ctx) error {
	targets := strings.Split(c.FormValue("targets"), ",")
	for _, target := range targets {
		postUid, err := strconv.ParseUint(target, 10, 32)
		if err != nil {
			return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
		}
		if err := h.service.Manage.TrashPost(uint(postUid), uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))); err != nil {
			return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
		}
	}
	return utils.Ok(c, nil)
}

// 그룹 삭제하기 핸들러
func (h *NuboAdminHandler) RemoveGroupHandler(c fiber.Ctx) error {
	groupUid, err := strconv.ParseUint(c.Query("groupUid"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	if err := h.service.Admin.RemoveGroup(uint(groupUid)); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

// 사용자 삭제하기 핸들러
func (h *NuboAdminHandler) RemoveUserHandler(c fiber.Ctx) error {
	userUid, err := strconv.ParseUint(c.Query("userUid"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	if err := h.service.Admin.RemoveUser(uint(userUid)); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

// 신고 목록 검색하기 핸들러
func (h *NuboAdminHandler) ReportListSearchHandler(c fiber.Ctx) error {
	param := models.AdminReportSearchParam{}
	if err := c.Bind().Query(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	if param.Page < 1 {
		param.Page = 1
	}
	if param.Limit < 1 || param.Limit > 100 {
		param.Limit = 15
	}

	reports := h.service.Admin.GetSearchedReports(param)
	return utils.Ok(c, reports)
}

// 게시판 아이디 중복 방지를 위해 입력된 아이디와 유사한 목록 출력하는 핸들러
func (h *NuboAdminHandler) ShowSimilarBoardIdHandler(c fiber.Ctx) error {
	boardId := c.FormValue("id")
	bunch, err := strconv.ParseUint(c.FormValue("limit"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	list := h.service.Admin.GetExistBoardIds(boardId, uint(bunch))
	return utils.Ok(c, list)
}

// 그룹 아이디 중복 방지를 위해 입력된 아이디와 유사한 목록 출력하는 핸들러
func (h *NuboAdminHandler) ShowSimilarGroupIdHandler(c fiber.Ctx) error {
	groupId := c.FormValue("id")
	bunch, err := strconv.ParseUint(c.FormValue("limit"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	list := h.service.Admin.GetExistGroupIds(groupId, uint(bunch))
	return utils.Ok(c, list)
}

// 사용자 정보 가져오는 핸들러
func (h *NuboAdminHandler) UserInfoLoadHandler(c fiber.Ctx) error {
	userUid, err := strconv.ParseUint(c.Query("userUid"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	info := h.service.Admin.GetUserInfo(uint(userUid))
	return utils.Ok(c, info)
}

func (h *NuboAdminHandler) BadgeDefinitionListHandler(c fiber.Ctx) error {
	definitions, err := h.service.Admin.GetBadgeDefinitions()
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, definitions)
}

func (h *NuboAdminHandler) BadgeDefinitionCreateHandler(c fiber.Ctx) error {
	param := models.AdminBadgeDefinitionParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	definition, err := h.service.Admin.CreateBadgeDefinition(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, definition)
}

func (h *NuboAdminHandler) BadgeDefinitionModifyHandler(c fiber.Ctx) error {
	param := models.AdminBadgeDefinitionParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	definition, err := h.service.Admin.ModifyBadgeDefinition(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, definition)
}

func (h *NuboAdminHandler) UserBadgeListHandler(c fiber.Ctx) error {
	userUid, err := strconv.ParseUint(c.Query("userUid"), 10, 32)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	badges, err := h.service.Admin.GetUserBadges(uint(userUid))
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, badges)
}

func (h *NuboAdminHandler) BadgeGrantHandler(c fiber.Ctx) error {
	param := models.AdminBadgeGrantParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	actionUserUid := uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	granted, err := h.service.Admin.GrantBadge(param, actionUserUid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, granted)
}

// 사용자 정보 수정하는 핸들러
func (h *NuboAdminHandler) UserInfoModifyHandler(c fiber.Ctx) error {
	param := models.AdminUserModifyParam{}
	if err := c.Bind().Form(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	param.Name = utils.Escape(param.Name)
	param.Signature = utils.Escape(param.Signature)

	if actor := signedInUid(c); actor != 1 {
		if err := h.service.Staff.CanManage(actor, param.UserUid); err != nil {
			return utils.Fail(c, err, models.CODE_NO_PERMISSION)
		}
		// 비밀번호를 바꾸면 그 회원으로 로그인할 수 있으므로 최고 관리자만 한다.
		if strings.TrimSpace(param.Password) != "" {
			return utils.Err(c, services.ErrStaffPassword.Error(), models.CODE_NO_PERMISSION)
		}
		info, err := h.service.User.GetUserInfo(param.UserUid)
		if err != nil {
			return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
		}
		param.OldProfile = info.Profile
	}
	if err := h.service.Admin.ModifyUserAccount(param); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

// 사용자 목록 조회하는 핸들러
func (h *NuboAdminHandler) UserListLoadHandler(c fiber.Ctx) error {
	param := models.AdminUserParam{}
	if err := c.Bind().Query(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	if param.Page < 1 {
		param.Page = 1
	}
	if param.Limit < 1 || param.Limit > 100 {
		param.Limit = 15
	}
	param.Keyword = utils.Escape(param.Keyword)

	result := h.service.Admin.GetUserList(param)
	return utils.Ok(c, result)
}
