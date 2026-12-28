package handlers

import (
	"errors"
	"log"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type ConsentHandler interface {
	LoadConsentHandler(c fiber.Ctx) error
	SaveConsentHandler(c fiber.Ctx) error
	RequestContactHandler(c fiber.Ctx) error
	VerifyContactHandler(c fiber.Ctx) error
	RemoveContactHandler(c fiber.Ctx) error
	LoadNewsletterTokenHandler(c fiber.Ctx) error
	SaveNewsletterTokenHandler(c fiber.Ctx) error
	LoadNoticeSettingsHandler(c fiber.Ctx) error
	SaveNoticeSettingsHandler(c fiber.Ctx) error
	SaveLegalScheduleHandler(c fiber.Ctx) error
	AdminConsentHandler(c fiber.Ctx) error
}

type NuboConsentHandler struct{ service *services.Service }

func NewNuboConsentHandler(service *services.Service) *NuboConsentHandler {
	return &NuboConsentHandler{service: service}
}

func consentError(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, services.ErrMailNotConfigured):
		return utils.Err(c, err.Error(), models.CODE_MAIL_NOT_CONFIGURED)
	case errors.Is(err, services.ErrContactLimited):
		return utils.Err(c, err.Error(), models.CODE_RATE_LIMITED)
	case errors.Is(err, services.ErrNewsletterToken), errors.Is(err, services.ErrContactCode):
		return utils.Err(c, err.Error(), models.CODE_INVALID_TOKEN)
	case errors.Is(err, services.ErrConsentInvalid), errors.Is(err, services.ErrContactInvalid),
		errors.Is(err, services.ErrContactUndeliverable), errors.Is(err, services.ErrNewsletterDisabled), errors.Is(err, services.ErrLegalSchedule):
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	default:
		log.Printf("consent: %v", err)
		return utils.Err(c, "the request could not be completed", models.CODE_FAILED_OPERATION)
	}
}

func consentUser(c fiber.Ctx) uint {
	return uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
}

func (h *NuboConsentHandler) LoadConsentHandler(c fiber.Ctx) error {
	state, err := h.service.Consent.State(consentUser(c))
	if err != nil {
		return consentError(c, err)
	}
	return utils.Ok(c, state)
}

func (h *NuboConsentHandler) SaveConsentHandler(c fiber.Ctx) error {
	param := models.ConsentParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	userUid := consentUser(c)
	if err := h.service.Consent.Record(userUid, param); err != nil {
		return consentError(c, err)
	}
	return h.LoadConsentHandler(c)
}

func (h *NuboConsentHandler) RequestContactHandler(c fiber.Ctx) error {
	param := models.ContactEmailParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Consent.RequestContact(consentUser(c), param.Email); err != nil {
		return consentError(c, err)
	}
	return utils.Ok(c, nil)
}

func (h *NuboConsentHandler) VerifyContactHandler(c fiber.Ctx) error {
	param := models.ContactVerifyParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Consent.VerifyContact(consentUser(c), param.Code); err != nil {
		return consentError(c, err)
	}
	return h.LoadConsentHandler(c)
}

func (h *NuboConsentHandler) RemoveContactHandler(c fiber.Ctx) error {
	if err := h.service.Consent.RemoveContact(consentUser(c)); err != nil {
		return consentError(c, err)
	}
	return h.LoadConsentHandler(c)
}

func (h *NuboConsentHandler) LoadNewsletterTokenHandler(c fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	state, err := h.service.Consent.NewsletterByToken(c.Query("token"))
	if err != nil {
		return consentError(c, err)
	}
	return utils.Ok(c, state)
}

func (h *NuboConsentHandler) SaveNewsletterTokenHandler(c fiber.Ctx) error {
	param := models.NewsletterTokenParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Consent.SaveNewsletterByToken(param.Token, param.Granted); err != nil {
		return consentError(c, err)
	}
	return utils.Ok(c, models.NewsletterTokenState{Granted: param.Granted, Enabled: true})
}

func (h *NuboConsentHandler) LoadNoticeSettingsHandler(c fiber.Ctx) error {
	settings, err := h.service.Consent.NoticeSettings()
	if err != nil {
		return consentError(c, err)
	}
	return utils.Ok(c, settings)
}

func (h *NuboConsentHandler) SaveNoticeSettingsHandler(c fiber.Ctx) error {
	param := models.NoticeSettingsParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	settings, err := h.service.Consent.SaveNoticeSettings(param)
	if err != nil {
		return consentError(c, err)
	}
	return utils.Ok(c, settings)
}

func (h *NuboConsentHandler) SaveLegalScheduleHandler(c fiber.Ctx) error {
	param := models.LegalScheduleParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	settings, err := h.service.Consent.SaveLegalSchedule(param)
	if err != nil {
		return consentError(c, err)
	}
	return utils.Ok(c, settings)
}

func (h *NuboConsentHandler) AdminConsentHandler(c fiber.Ctx) error {
	uid, err := strconv.ParseUint(c.Params("uid"), 10, 32)
	if err != nil || uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	state, err := h.service.Consent.State(uint(uid))
	if err != nil {
		return consentError(c, err)
	}
	return utils.Ok(c, state)
}
