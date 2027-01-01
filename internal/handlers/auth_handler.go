package handlers

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/securitylog"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler interface {
	CheckEmailHandler(c fiber.Ctx) error
	CheckNameHandler(c fiber.Ctx) error
	LoadMyInfoHandler(c fiber.Ctx) error
	LogoutHandler(c fiber.Ctx) error
	MobileRefreshAccessTokenHandler(c fiber.Ctx) error
	RequestResetPasswordHandler(c fiber.Ctx) error
	RefreshAccessTokenHandler(c fiber.Ctx) error
	SessionListHandler(c fiber.Ctx) error
	SessionRemoveHandler(c fiber.Ctx) error
	SigninHandler(c fiber.Ctx) error
	SignupStatusHandler(c fiber.Ctx) error
	SignupHandler(c fiber.Ctx) error
	VerifyCodeHandler(c fiber.Ctx) error
	UpdateMyInfoHandler(c fiber.Ctx) error
	UpdateMyLocaleHandler(c fiber.Ctx) error
}

func (h *NuboAuthHandler) SignupStatusHandler(c fiber.Ctx) error {
	return utils.Ok(c, h.service.Auth.SignupStatus())
}

type NuboAuthHandler struct {
	service *services.Service
}

// services.Service 주입 받기
func NewNuboAuthHandler(service *services.Service) *NuboAuthHandler {
	return &NuboAuthHandler{service: service}
}

// (회원가입 시) 이메일 주소가 이미 등록되어 있는지 확인하기
func (h *NuboAuthHandler) CheckEmailHandler(c fiber.Ctx) error {
	param := models.CheckEmailParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	id := param.Email
	if len(id) < 6 || !utils.IsValidEmail(id) {
		return utils.Err(c, "invalid email", models.CODE_INVALID_PARAMETER)
	}

	result := h.service.Auth.CheckEmailExists(id)
	return utils.Ok(c, result)
}

// (회원가입 시) 이름이 이미 등록되어 있는지 확인하기
func (h *NuboAuthHandler) CheckNameHandler(c fiber.Ctx) error {
	param := models.CheckNameParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	name := param.Name
	if len(name) < 2 {
		return utils.Err(c, "invalid name, too short", models.CODE_INVALID_PARAMETER)
	}

	if err := h.service.Auth.CheckNameAllowed(name); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	result := h.service.Auth.CheckNameExists(name, 0)
	return utils.Ok(c, result)
}

// 로그인 한 사용자의 정보 불러오기
func (h *NuboAuthHandler) LoadMyInfoHandler(c fiber.Ctx) error {
	actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
	myinfo := h.service.Auth.GetMyInfo(uint(actionUserUid))
	if myinfo.Uid < 1 {
		return utils.Err(c, "Unable to load your information", models.CODE_FAILED_OPERATION)
	}
	// 화면을 그리는 웹 서버는 알림 목록도 바로 읽는다. 개수를 함께 보내면 한 번에 준다.
	if limit, err := strconv.ParseUint(c.Query("notifications"), 10, 32); err == nil && limit > 0 {
		if items, err := h.service.Noti.GetUserNoti(myinfo.Uid, uint(min(limit, 100))); err == nil {
			return utils.Ok(c, models.MyInfoWithNotifications{MyInfoResult: myinfo, Notifications: items})
		}
	}
	return utils.Ok(c, myinfo)
}

// 로그아웃 처리하기
func (h *NuboAuthHandler) LogoutHandler(c fiber.Ctx) error {
	token := c.Get(models.AUTH_KEY)
	if actionUserUid := utils.ExtractUserUid(token); actionUserUid > 0 {
		h.service.Auth.Logout(uint(actionUserUid), utils.ExtractSession(token))
	}
	c.ClearCookie(
		models.AUTH_TOKEN,
		models.REFRESH_TOKEN,
	)

	return utils.Ok(c, nil)
}

// 로그인해 있는 기기 목록
func (h *NuboAuthHandler) SessionListHandler(c fiber.Ctx) error {
	token := c.Get(models.AUTH_KEY)
	items, err := h.service.Auth.GetSessions(uint(utils.ExtractUserUid(token)), utils.ExtractSession(token))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, items)
}

// 다른 기기에서 로그아웃시키기
func (h *NuboAuthHandler) SessionRemoveHandler(c fiber.Ctx) error {
	session := c.Query("id")
	if len(session) != 32 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	h.service.Auth.Logout(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), session)
	return utils.Ok(c, nil)
}

// 비밀번호 초기화 요청하기 핸들러
func (h *NuboAuthHandler) RequestResetPasswordHandler(c fiber.Ctx) error {
	param := models.ResetPasswordParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	if len(param.Email) < 6 || !utils.IsValidEmail(param.Email) {
		return utils.Err(c, "invalid email", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Auth.ResetPassword(param); err != nil {
		if errors.Is(err, services.ErrMailNotConfigured) {
			return utils.Fail(c, err, models.CODE_MAIL_NOT_CONFIGURED)
		}
		// Keep the public response indistinguishable from an unknown email address.
		return utils.Ok(c, true)
	}
	return utils.Ok(c, true)
}

// 사용자의 기존 (액세스) 토큰이 만료되었을 때, 리프레시 토큰 유효한지 보고 새로 발급
func (h *NuboAuthHandler) RefreshAccessTokenHandler(c fiber.Ctx) error {
	refreshToken := c.Cookies(models.REFRESH_TOKEN)
	if len(refreshToken) < 1 {
		return utils.Err(c, "Invalid refresh token", models.CODE_INVALID_PARAMETER)
	}

	actionUserUid := utils.ExtractUserUidFrom(refreshToken)
	if actionUserUid < 1 || !h.service.Auth.CanAuthenticate(uint(actionUserUid)) {
		return utils.Err(c, "Expired token", models.CODE_FAILED_OPERATION)
	}

	newAuthToken, err := h.service.Auth.RotateTokensInCookie(c, uint(actionUserUid), refreshToken)
	if err != nil {
		return utils.Err(c, "Failed to save tokens: "+utils.PublicError(err), models.CODE_FAILED_OPERATION)
	}

	return utils.Ok(c, newAuthToken)
}

// HTTP 쿠키를 유지할 수 없는 네이티브 앱의 토큰 쌍을 회전한다.
func (h *NuboAuthHandler) MobileRefreshAccessTokenHandler(c fiber.Ctx) error {
	param := models.MobileRefreshParam{}
	if err := c.Bind().Body(&param); err != nil || strings.TrimSpace(param.Refresh) == "" {
		return utils.Err(c, "Invalid refresh token", models.CODE_INVALID_PARAMETER)
	}

	userUid := utils.ExtractUserUidFrom(param.Refresh)
	if userUid < 1 || !h.service.Auth.CanAuthenticate(uint(userUid)) {
		return utils.Err(c, "Expired token", models.CODE_FAILED_OPERATION)
	}

	tokens, err := h.service.Auth.RotateTokens(uint(userUid), param.Refresh)
	if err != nil {
		return utils.Err(c, "Failed to rotate tokens: "+utils.PublicError(err), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, tokens)
}

// 같은 계정에 대한 연속 로그인 실패 허용 횟수
var signinAttempts = utils.NewAttemptLimiter(10, 10*time.Minute)

// 같은 회원이 현재 비밀번호를 연속으로 틀릴 수 있는 횟수
var passwordChangeAttempts = utils.NewAttemptLimiter(10, 10*time.Minute)

// 로그인 하기
func (h *NuboAuthHandler) SigninHandler(c fiber.Ctx) error {
	form := models.SigninParam{}
	if err := c.Bind().Body(&form); err != nil {
		return utils.Err(c, "Unable to marshal given input", models.CODE_INVALID_PARAMETER)
	}

	id := form.ID
	pw := form.Password // 일반 문자열이어야 함

	// 다른 게시판 프로그램에서 옮겨 온 회원은 메일 대신 예전 아이디를 적어도 된다.
	if id != "" && len(id) <= 100 && !utils.IsValidEmail(id) {
		id = h.service.Auth.FindImportedId(id)
	}
	if len(pw) < 1 || !utils.IsValidEmail(id) {
		return utils.Err(c, "Failed to sign in, invalid ID or password", models.CODE_INVALID_PARAMETER)
	}

	// 접속 주소와 계정 조합으로 제한해 다른 곳에서 접속한 실제 사용자는 잠기지 않게 한다.
	attemptKey := strings.ToLower(id) + "|" + securitylog.RequestPeer(c)
	if !signinAttempts.Reserve(attemptKey, time.Now()) {
		return utils.Err(c, "Too many failed sign-in attempts, please try again later", models.CODE_RATE_LIMITED)
	}

	user, storedHash := h.service.Auth.GetUserAndHash(id)
	if user.Uid < 1 {
		return utils.Err(c, "Unable to get an information, invalid ID or password", models.CODE_FAILED_OPERATION)
	}

	matched, legacy := utils.MatchPassword(storedHash, pw)
	if !matched {
		return utils.Err(c, "Failed to sign in, invalid ID or password", models.CODE_INVALID_PARAMETER)
	}
	// 관리자가 스스로를 가두지 않도록, 누구인지 안 뒤에 막는다.
	if user.Uid != 1 && h.service.IpBlock != nil && h.service.IpBlock.IsBlocked(securitylog.RequestPeer(c)) {
		return utils.Err(c, services.ErrIpBlocked.Error(), models.CODE_FAILED_OPERATION)
	}
	// 예전 방식의 비밀번호는 맞는 것을 확인한 지금 bcrypt로 바꾼다. 바꾸지 못하면 원래 값으로 로그인한다.
	if legacy {
		if newBcryptHash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost); err == nil {
			if h.service.Auth.ChangeHashForPassword(user.Uid, string(newBcryptHash)) == nil {
				storedHash = string(newBcryptHash)
			}
		}
	}

	user = h.service.Auth.Signin(id, storedHash, utils.DeviceName(c.Get("User-Agent")))
	if user.Uid < 1 {
		return utils.Err(c, "Failed to sign in", models.CODE_FAILED_OPERATION)
	}
	signinAttempts.Reset(attemptKey)
	accessHours, refreshDays := configs.GetJWTAccessRefresh()

	utils.SaveCookie(c, models.AUTH_TOKEN, user.Token, accessHours)
	utils.SaveCookie(c, models.REFRESH_TOKEN, user.Refresh, refreshDays*24)

	return utils.Ok(c, user)
}

// 회원가입 하기
func (h *NuboAuthHandler) SignupHandler(c fiber.Ctx) error {
	param := models.SignupParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	if !utils.IsValidEmail(param.ID) {
		return utils.Err(c, "invalid id, not an email address", models.CODE_INVALID_PARAMETER)
	}
	if len(param.Name) < 2 || len(param.Name) > 30 || !utils.IsValidSignupPassword(param.Password) {
		return utils.Err(c, "invalid signup credentials", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Auth.Signup(param)
	if err != nil {
		if errors.Is(err, services.ErrMailNotConfigured) {
			return utils.Fail(c, err, models.CODE_MAIL_NOT_CONFIGURED)
		}
		if errors.Is(err, services.ErrMailRateLimited) {
			return utils.Fail(c, err, models.CODE_RATE_LIMITED)
		}
		if errors.Is(err, services.ErrSignupDisabled) {
			return utils.Fail(c, err, models.CODE_SIGNUP_DISABLED)
		}
		if errors.Is(err, services.ErrInvalidInvite) {
			return utils.Fail(c, err, models.CODE_INVALID_INVITE)
		}
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

// 인증 완료하기
func (h *NuboAuthHandler) VerifyCodeHandler(c fiber.Ctx) error {
	param := models.VerifyParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	if !utils.IsValidEmail(param.ID) {
		return utils.Err(c, "invalid id, not an email address", models.CODE_INVALID_PARAMETER)
	}
	if len(param.Name) < 2 {
		return utils.Err(c, "invalid name, too short", models.CODE_INVALID_PARAMETER)
	}
	if !utils.IsValidSignupPassword(param.Password) {
		return utils.Err(c, "invalid password", models.CODE_INVALID_PARAMETER)
	}
	if len(param.Code) != 6 {
		return utils.Err(c, "invalid code, wrong length", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Auth.VerifyEmail(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_SIGNUP_DISABLED)
	}
	return utils.Ok(c, result)
}

// 로그인 한 사용자 정보 업데이트
func (h *NuboAuthHandler) UpdateMyInfoHandler(c fiber.Ctx) error {
	actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
	name := c.FormValue("name")
	signature := c.FormValue("signature")
	password := c.FormValue("password") // 일반 문자열이어야 함, 비어 있으면 변경하지 않음
	currentPassword := c.FormValue("currentPassword")

	if len(name) < 2 || len(name) > 30 {
		return utils.Err(c, "invalid length of name (2~30 characters would be acceptable)", models.CODE_INVALID_PARAMETER)
	}
	if isDup := h.service.Auth.CheckNameExists(name, uint(actionUserUid)); isDup {
		return utils.Err(c, "duplicated name, please choose another one", models.CODE_DUPLICATED_VALUE)
	}
	userInfo, err := h.service.User.GetUserInfo(uint(actionUserUid))
	if err != nil {
		return utils.Err(c, "unable to find your information", models.CODE_FAILED_OPERATION)
	}

	if err := h.service.User.CheckRename(uint(actionUserUid), name); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}

	header, _ := c.FormFile("profile")
	localeValue := ""
	hasLocale := false
	if form, err := c.MultipartForm(); err == nil && form != nil {
		if values, ok := form.Value["locale"]; ok {
			hasLocale = true
			if len(values) > 0 {
				localeValue = values[0]
			}
		}
	} else if c.Request().PostArgs().Has("locale") {
		hasLocale = true
		localeValue = c.FormValue("locale")
	}
	if hasLocale {
		if _, ok := utils.NormalizeLocale(localeValue); !ok {
			return utils.Err(c, "invalid locale", models.CODE_INVALID_PARAMETER)
		}
	}

	// 로그인한 화면을 넘겨받은 사람이 계정을 가로채지 못하도록 현재 비밀번호를 먼저 확인한다.
	var newBcryptHash []byte
	if password != "" {
		if len(password) < 8 {
			return utils.Err(c, "new password is too short (at least 8 characters)", models.CODE_INVALID_PARAMETER)
		}
		attemptKey := strconv.FormatUint(uint64(actionUserUid), 10)
		if !passwordChangeAttempts.Reserve(attemptKey, time.Now()) {
			return utils.Err(c, "too many attempts, please try again later", models.CODE_RATE_LIMITED)
		}
		if !h.service.Auth.CheckPassword(uint(actionUserUid), currentPassword) {
			return utils.Err(c, "current password does not match", models.CODE_NO_PERMISSION)
		}
		passwordChangeAttempts.Reset(attemptKey)
		newBcryptHash, err = bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return utils.Err(c, "unable to update your password", models.CODE_FAILED_OPERATION)
		}
	}

	parameter := models.UpdateUserInfoParam{
		UserUid:    uint(actionUserUid),
		Name:       name,
		Signature:  signature,
		Password:   password,
		Locale:     localeValue,
		HasLocale:  hasLocale,
		Profile:    header,
		OldProfile: userInfo.Profile,
	}
	if err := h.service.User.ChangeUserInfo(parameter); err != nil {
		return utils.Err(c, "unable to update your information", models.CODE_FAILED_OPERATION)
	}
	if newBcryptHash != nil {
		if err := h.service.Auth.ChangeHashForPassword(uint(actionUserUid), string(newBcryptHash)); err != nil {
			return utils.Err(c, "unable to update your password", models.CODE_FAILED_OPERATION)
		}
		// 다른 기기는 모두 로그아웃시키고, 지금 쓰는 브라우저에는 새 토큰을 준다.
		h.service.Auth.LogoutAll(uint(actionUserUid))
		_, _, _ = h.service.Auth.SaveTokensInCookie(c, uint(actionUserUid))
	}
	return utils.Ok(c, nil)
}

// 로그인 한 사용자의 선호 언어(locale)만 가볍게 변경
func (h *NuboAuthHandler) UpdateMyLocaleHandler(c fiber.Ctx) error {
	actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
	param := models.UpdateUserLocaleParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	normalized, ok := utils.NormalizeLocale(param.Locale)
	if !ok {
		return utils.Err(c, "invalid locale", models.CODE_INVALID_PARAMETER)
	}
	saved, err := h.service.User.ChangeUserLocale(uint(actionUserUid), normalized)
	if err != nil {
		return utils.Err(c, "unable to update your locale", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, fiber.Map{"locale": saved})
}
