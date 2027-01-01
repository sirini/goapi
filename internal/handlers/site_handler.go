package handlers

import (
	"bytes"
	"fmt"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type SiteHandler interface {
	AdminImageUploadHandler(c fiber.Ctx) error
	AdminPageLoadHandler(c fiber.Ctx) error
	AdminPageListHandler(c fiber.Ctx) error
	AdminPageRemoveHandler(c fiber.Ctx) error
	AdminPageSaveHandler(c fiber.Ctx) error
	MemberExportHandler(c fiber.Ctx) error
	MenuSaveHandler(c fiber.Ctx) error
	PageLoadHandler(c fiber.Ctx) error
	PopupListHandler(c fiber.Ctx) error
	PopupSaveHandler(c fiber.Ctx) error
	StaffListHandler(c fiber.Ctx) error
	StaffSaveHandler(c fiber.Ctx) error
}

type NuboSiteHandler struct{ service *services.Service }

func NewNuboSiteHandler(service *services.Service) *NuboSiteHandler {
	return &NuboSiteHandler{service: service}
}

func answer[T any](c fiber.Ctx, result T, err error) error {
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func badParameter(c fiber.Ctx) error {
	return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
}

func (h *NuboSiteHandler) PageLoadHandler(c fiber.Ctx) error {
	user := uint(max(utils.ExtractUserUid(c.Get(models.AUTH_KEY)), 0))
	page, err := h.service.Site.GetPage(c.Params("slug"), user == 1 || h.service.Staff.Has(user, "Site"))
	return answer(c, page, err)
}

func (h *NuboSiteHandler) AdminPageListHandler(c fiber.Ctx) error {
	pages, err := h.service.Site.GetPages()
	return answer(c, pages, err)
}

func (h *NuboSiteHandler) AdminPageLoadHandler(c fiber.Ctx) error {
	uid, ok := queryUid(c, "uid")
	if !ok {
		return badParameter(c)
	}
	page, err := h.service.Site.GetPageByUid(uid)
	return answer(c, page, err)
}

func (h *NuboSiteHandler) AdminPageSaveHandler(c fiber.Ctx) error {
	page := models.SitePage{}
	if err := c.Bind().Body(&page); err != nil {
		return badParameter(c)
	}
	page, err := h.service.Site.SavePage(page)
	return answer(c, page, err)
}

func (h *NuboSiteHandler) AdminPageRemoveHandler(c fiber.Ctx) error {
	uid, ok := queryUid(c, "uid")
	if !ok {
		return badParameter(c)
	}
	return answer[any](c, nil, h.service.Site.RemovePage(uid))
}

func (h *NuboSiteHandler) AdminImageUploadHandler(c fiber.Ctx) error {
	form, err := c.MultipartForm()
	if err != nil || len(form.File["images[]"]) < 1 {
		return badParameter(c)
	}
	images := form.File["images[]"]
	limit, _ := strconv.ParseInt(configs.Env.FileSizeLimit, 10, 64)
	var total int64
	for _, image := range images {
		total += image.Size
	}
	if total > limit {
		return utils.Err(c, "Uploaded files exceed size limitation", models.CODE_EXCEED_SIZE)
	}
	paths, err := h.service.Site.UploadImages(images)
	return answer(c, paths, err)
}

func (h *NuboSiteHandler) PopupListHandler(c fiber.Ctx) error {
	popups, err := h.service.Site.GetPopups()
	return answer(c, popups, err)
}

func (h *NuboSiteHandler) PopupSaveHandler(c fiber.Ctx) error {
	param := struct {
		Popups []models.SitePopup `json:"popups"`
	}{}
	if err := c.Bind().Body(&param); err != nil {
		return badParameter(c)
	}
	popups, err := h.service.Site.SavePopups(param.Popups)
	return answer(c, popups, err)
}

func (h *NuboSiteHandler) MenuSaveHandler(c fiber.Ctx) error {
	menu := models.SiteMenu{}
	if err := c.Bind().Body(&menu); err != nil {
		return badParameter(c)
	}
	return answer[any](c, nil, h.service.Site.SaveMenu(menu))
}

func (h *NuboSiteHandler) StaffListHandler(c fiber.Ctx) error {
	staff, err := h.service.Staff.GetStaff()
	return answer(c, staff, err)
}

func (h *NuboSiteHandler) StaffSaveHandler(c fiber.Ctx) error {
	param := models.StaffParam{}
	if err := c.Bind().Body(&param); err != nil {
		return badParameter(c)
	}
	if err := h.service.Staff.SaveStaff(param); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return h.StaffListHandler(c)
}

// MemberExportHandler는 회원 목록을 엑셀 파일로 준다. 다 만든 뒤에 보내야 중간에 끊긴 파일이 나가지 않는다.
func (h *NuboSiteHandler) MemberExportHandler(c fiber.Ctx) error {
	file := bytes.Buffer{}
	if err := h.service.ExportMembers(&file); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	c.Set(fiber.HeaderContentType, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set(fiber.HeaderCacheControl, "no-store")
	c.Set(fiber.HeaderContentDisposition, fmt.Sprintf(`attachment; filename="members-%s.xlsx"`, time.Now().Format("20060102")))
	return c.Send(file.Bytes())
}
