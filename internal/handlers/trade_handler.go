package handlers

import (
	"errors"
	"net/url"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type TradeHandler interface {
	TradeListHandler(c fiber.Ctx) error
	TradeLoadPostHandler(c fiber.Ctx) error
	TradeModifyHandler(c fiber.Ctx) error
	TradeViewHandler(c fiber.Ctx) error
	TradeWriteHandler(c fiber.Ctx) error
	UpdateStatusHandler(c fiber.Ctx) error
	TradeMineHandler(c fiber.Ctx) error
	TradePartnersHandler(c fiber.Ctx) error
	TradeReputationHandler(c fiber.Ctx) error
	TradeContractReplyHandler(c fiber.Ctx) error
	TradeContractRequestHandler(c fiber.Ctx) error
	TradeReviewHandler(c fiber.Ctx) error
	TradeWatchHandler(c fiber.Ctx) error
}

type NuboTradeHandler struct{ service *services.Service }

func NewNuboTradeHandler(service *services.Service) *NuboTradeHandler {
	return &NuboTradeHandler{service: service}
}

func (h *NuboTradeHandler) TradeListHandler(c fiber.Ctx) error {
	actionUserUid := viewerUid(c, h.service)
	option, err := strconv.ParseUint(c.Query("option"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid search option", models.CODE_INVALID_PARAMETER)
	}
	keyword, err := url.QueryUnescape(c.Query("keyword"))
	if err != nil {
		return utils.Err(c, "invalid keyword", models.CODE_INVALID_PARAMETER)
	}
	page, err := strconv.ParseUint(c.Query("page"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid page", models.CODE_INVALID_PARAMETER)
	}
	filter, err := utils.CheckTradeFilter(c)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	boardUid := h.service.Board.GetBoardUid(c.Query("id"))
	config := h.service.Board.GetBoardConfig(boardUid)
	result, err := h.service.Trade.GetList(models.BoardListParam{
		BoardUid: boardUid, UserUid: actionUserUid, Option: models.Search(option),
		Keyword: utils.Escape(keyword), Page: uint(page), Limit: config.RowCount, Trade: filter,
	})
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboTradeHandler) TradeViewHandler(c fiber.Ctx) error {
	actionUserUid := viewerUid(c, h.service)
	param := models.BoardViewParam{}
	if err := c.Bind().Query(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = actionUserUid
	param.BoardUid = h.service.Board.GetBoardUid(param.Id)
	if param.BoardUid < 1 {
		return utils.Err(c, "invalid board id", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Trade.GetView(param)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboTradeHandler) TradeLoadPostHandler(c fiber.Ctx) error {
	actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
	boardUid, err := strconv.ParseUint(c.Query("boardUid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid board uid", models.CODE_INVALID_PARAMETER)
	}
	postUid, err := strconv.ParseUint(c.Query("postUid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid post uid", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Trade.LoadPost(uint(boardUid), uint(postUid), uint(actionUserUid))
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboTradeHandler) TradeWriteHandler(c fiber.Ctx) error {
	post, err := utils.CheckWriteParams(c)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	trade, err := utils.CheckTradeParams(c)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Trade.WriteTradePost(models.TradeWriteParam{EditorWriteParam: post, TradeCommonItem: trade})
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboTradeHandler) TradeModifyHandler(c fiber.Ctx) error {
	postUid, err := strconv.ParseUint(c.FormValue("postUid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid post uid", models.CODE_INVALID_PARAMETER)
	}
	post, err := utils.CheckWriteParams(c)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	trade, err := utils.CheckTradeParams(c)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	err = h.service.Trade.ModifyTradePost(models.TradeModifyParam{
		EditorModifyParam: models.EditorModifyParam{EditorWriteParam: post, PostUid: uint(postUid)},
		TradeCommonItem:   trade,
	})
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

func (h *NuboTradeHandler) UpdateStatusHandler(c fiber.Ctx) error {
	actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
	boardUid, err := strconv.ParseUint(c.FormValue("boardUid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid board uid", models.CODE_INVALID_PARAMETER)
	}
	postUid, err := strconv.ParseUint(c.FormValue("postUid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid post uid", models.CODE_INVALID_PARAMETER)
	}
	status, err := strconv.ParseUint(c.FormValue("status"), 10, 8)
	if err != nil {
		return utils.Err(c, "invalid trade status", models.CODE_INVALID_PARAMETER)
	}
	err = h.service.Trade.UpdateTradeStatus(models.TradeStatusParam{
		BoardUid: uint(boardUid), PostUid: uint(postUid), UserUid: uint(actionUserUid), Status: models.TradeStatus(status),
	})
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

func tradeResult(c fiber.Ctx, result any, err error) error {
	switch {
	case err == nil:
		return utils.Ok(c, result)
	case errors.Is(err, repositories.ErrTradeContractExists), errors.Is(err, repositories.ErrTradeReviewExists):
		return utils.Err(c, err.Error(), models.CODE_DUPLICATED_VALUE)
	case errors.Is(err, services.ErrTradeNotAllowed):
		return utils.Err(c, err.Error(), models.CODE_NO_PERMISSION)
	default:
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
}

// 관심 거래에 넣거나 빼기
func (h *NuboTradeHandler) TradeWatchHandler(c fiber.Ctx) error {
	param := models.TradeWatchParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	result, err := h.service.Trade.SetWatch(param)
	return tradeResult(c, result, err)
}

// 내 거래 기록과 관심 거래 보기
func (h *NuboTradeHandler) TradeMineHandler(c fiber.Ctx) error {
	result, err := h.service.Trade.GetMine(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	return tradeResult(c, result, err)
}

// 구매자로 고를 수 있는 회원 보기
func (h *NuboTradeHandler) TradePartnersHandler(c fiber.Ctx) error {
	boardUid, boardErr := strconv.ParseUint(c.Query("boardUid"), 10, 32)
	postUid, postErr := strconv.ParseUint(c.Query("postUid"), 10, 32)
	if boardErr != nil || postErr != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Trade.GetPartners(models.TradePostParam{
		BoardUid: uint(boardUid), PostUid: uint(postUid), UserUid: uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))),
	})
	return tradeResult(c, result, err)
}

// 판매자가 구매자를 골라 거래 확인 요청하기
func (h *NuboTradeHandler) TradeContractRequestHandler(c fiber.Ctx) error {
	param := models.TradeContractParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	return tradeResult(c, nil, h.service.Trade.RequestContract(param))
}

// 거래 확인·거절·요청 취소하기
func (h *NuboTradeHandler) TradeContractReplyHandler(c fiber.Ctx) error {
	param := models.TradeContractReplyParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	return tradeResult(c, nil, h.service.Trade.ReplyContract(param))
}

// 거래 후기 남기기
func (h *NuboTradeHandler) TradeReviewHandler(c fiber.Ctx) error {
	param := models.TradeReviewParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	return tradeResult(c, nil, h.service.Trade.WriteReview(param))
}

// 회원의 공개된 거래 후기 보기
func (h *NuboTradeHandler) TradeReputationHandler(c fiber.Ctx) error {
	userUid, err := strconv.ParseUint(c.Query("userUid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid user uid", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Trade.GetReputation(uint(userUid))
	return tradeResult(c, result, err)
}
