package handlers

import (
	"errors"
	"io"
	"mime/multipart"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type StickerHandler interface {
	StickerAcquireHandler(c fiber.Ctx) error
	StickerCancelHandler(c fiber.Ctx) error
	StickerListHandler(c fiber.Ctx) error
	StickerMineHandler(c fiber.Ctx) error
	StickerReviewHandler(c fiber.Ctx) error
	StickerReviewListHandler(c fiber.Ctx) error
	StickerSubmitHandler(c fiber.Ctx) error
}

type NuboStickerHandler struct{ service *services.Service }

func NewNuboStickerHandler(service *services.Service) *NuboStickerHandler {
	return &NuboStickerHandler{service: service}
}

func stickerResult(c fiber.Ctx, result any, err error) error {
	switch {
	case err == nil:
		return utils.Ok(c, result)
	case errors.Is(err, services.ErrStickerInvalid), errors.Is(err, services.ErrStickerReason), errors.Is(err, repositories.ErrStickerMissing):
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	case errors.Is(err, services.ErrStickerSize):
		return utils.Err(c, err.Error(), models.CODE_EXCEED_SIZE)
	case errors.Is(err, services.ErrStickerPending):
		return utils.Err(c, err.Error(), models.CODE_RATE_LIMITED)
	default:
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
}

func (h *NuboStickerHandler) list(c fiber.Ctx, admin bool) error {
	param := models.StickerListParam{}
	if err := c.Bind().Query(&param); err != nil || param.Status > models.STICKER_REMOVED {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if !admin {
		param.Status = models.STICKER_APPROVED
	}
	param.ViewerUid = viewerUid(c, h.service)
	result, err := h.service.Sticker.List(param)
	return stickerResult(c, result, err)
}

// 받을 수 있는 이모티콘 묶음 목록
func (h *NuboStickerHandler) StickerListHandler(c fiber.Ctx) error { return h.list(c, false) }

// 관리 화면의 이모티콘 목록. 검토를 기다리는 것도 볼 수 있다.
func (h *NuboStickerHandler) StickerReviewListHandler(c fiber.Ctx) error { return h.list(c, true) }

// 내가 받은 묶음과 내가 올린 묶음
func (h *NuboStickerHandler) StickerMineHandler(c fiber.Ctx) error {
	result, err := h.service.Sticker.Mine(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	return stickerResult(c, result, err)
}

func (h *NuboStickerHandler) StickerAcquireHandler(c fiber.Ctx) error {
	param := models.StickerReviewParam{}
	if err := c.Bind().Body(&param); err != nil || param.Uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	added, err := h.service.Sticker.Acquire(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), param.Uid)
	return stickerResult(c, added, err)
}

func (h *NuboStickerHandler) StickerCancelHandler(c fiber.Ctx) error {
	uid, err := strconv.ParseUint(c.Query("uid"), 10, 32)
	if err != nil || uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	return stickerResult(c, nil, h.service.Sticker.Cancel(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), uint(uid)))
}

func readUploaded(header *multipart.FileHeader) ([]byte, error) {
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, models.StickerMaxBytes+1))
}

// 이모티콘 묶음 올리기
func (h *NuboStickerHandler) StickerSubmitHandler(c fiber.Ctx) error {
	form, err := c.MultipartForm()
	if err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	files := form.File["images[]"]
	if len(files) > models.StickerMaxCount {
		return stickerResult(c, nil, services.ErrStickerInvalid)
	}
	param := models.StickerSubmitParam{
		UserUid: uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), Name: c.FormValue("name"), Description: c.FormValue("description"),
		Consent: c.FormValue("consent") == "true",
	}
	for _, header := range files {
		image, err := readUploaded(header)
		if err != nil {
			return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
		}
		param.Images = append(param.Images, image)
	}
	uid, err := h.service.Sticker.Submit(param)
	return stickerResult(c, uid, err)
}

// 이모티콘 묶음 승인·거절·내리기
func (h *NuboStickerHandler) StickerReviewHandler(c fiber.Ctx) error {
	param := models.StickerReviewParam{}
	if err := c.Bind().Body(&param); err != nil || param.Uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.AdminUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	return stickerResult(c, nil, h.service.Sticker.Review(param))
}
