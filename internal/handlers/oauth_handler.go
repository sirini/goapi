package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/idtoken"
)

type OAuth2Handler interface {
	AndroidGoogleOAuthHandler(c fiber.Ctx) error
	AppleNonceHandler(c fiber.Ctx) error
	AppleSignInHandler(c fiber.Ctx) error
	AppleLinkNonceHandler(c fiber.Ctx) error
	AppleLinkHandler(c fiber.Ctx) error
	AppleStatusHandler(c fiber.Ctx) error
	AppleDeleteNonceHandler(c fiber.Ctx) error
	AppleDeleteAccountHandler(c fiber.Ctx) error
	GoogleOAuthRequestHandler(c fiber.Ctx) error
	GoogleOAuthCallbackHandler(c fiber.Ctx) error
	NaverOAuthRequestHandler(c fiber.Ctx) error
	NaverOAuthCallbackHandler(c fiber.Ctx) error
	NaverStatusHandler(c fiber.Ctx) error
	NaverLinkHandler(c fiber.Ctx) error
	NaverUnlinkHandler(c fiber.Ctx) error
	KakaoOAuthRequestHandler(c fiber.Ctx) error
	KakaoOAuthCallbackHandler(c fiber.Ctx) error
	UtilRegisterUser(id string, name string, profile string) uint
	UtilFinishLogin(c fiber.Ctx, userUid uint) error
}

type NuboOAuth2Handler struct {
	service       *services.Service
	appleVerifier services.AppleTokenVerifying
	appleRevoker  services.AppleAuthorizationRevoking
	fetchNaver    func(ctx context.Context, code string, state string) (models.NaverUser, error)
}

// services.Service 주입 받기
func NewNuboOAuth2Handler(service *services.Service) *NuboOAuth2Handler {
	return &NuboOAuth2Handler{
		service: service, appleVerifier: services.NewAppleTokenVerifier(),
		appleRevoker: services.NewAppleAuthorizationRevoker(),
		fetchNaver:   fetchNaverUser,
	}
}

const appleNonceSignIn = "signin"
const appleNonceLink = "link"
const appleNonceDelete = "delete"

// AppleNonceHandler는 로그인 요청에 묶을 짧은 수명의 일회성 nonce를 발급한다.
func (h *NuboOAuth2Handler) AppleNonceHandler(c fiber.Ctx) error {
	if len(configs.GetAppleClientIDs()) == 0 {
		return utils.Err(c, "apple oauth is not configured", models.CODE_FAILED_OPERATION)
	}
	nonce, err := h.service.OAuth.IssueAppleNonce(appleNonceSignIn, 0)
	if err != nil {
		return utils.Err(c, "failed to issue an Apple nonce", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, models.AppleNonceResult{Nonce: nonce})
}

// AppleSignInHandler는 Apple ID 토큰과 일회성 nonce를 검증한 뒤 로그인한다.
func (h *NuboOAuth2Handler) AppleSignInHandler(c fiber.Ctx) error {
	param, identity, ok := h.verifyAppleRequest(c)
	if !ok {
		return nil
	}
	consumed, err := h.service.OAuth.ConsumeAppleNonce(appleNonceSignIn, 0, param.Nonce)
	if err != nil {
		return utils.Err(c, "failed to consume the Apple nonce", models.CODE_FAILED_OPERATION)
	}
	if !consumed {
		return utils.Err(c, "invalid or expired Apple nonce", models.CODE_INVALID_TOKEN)
	}

	userUid, linked, err := h.service.OAuth.FindAppleUser(identity.Subject)
	if err != nil {
		return utils.Err(c, "failed to find the Apple account", models.CODE_FAILED_OPERATION)
	}
	if linked {
		if !h.service.Auth.CanAuthenticate(userUid) {
			return utils.Err(c, "this account is not allowed to sign in", models.CODE_NO_PERMISSION)
		}
		if err := h.service.OAuth.TouchAppleIdentity(identity.Subject); err != nil {
			return utils.Err(c, "failed to update the Apple account", models.CODE_FAILED_OPERATION)
		}
		return h.finishMobileLogin(c, userUid)
	}

	identity.Email = strings.ToLower(strings.TrimSpace(identity.Email))
	if identity.Email == "" || !identity.EmailVerified || !utils.IsValidEmail(identity.Email) {
		return utils.Err(c, "Apple did not provide a verified email for registration", models.CODE_INVALID_TOKEN)
	}
	if h.service.Auth.CheckEmailExists(identity.Email) {
		return utils.Err(c, "sign in to the existing account and link Apple ID", models.CODE_ACCOUNT_LINK_REQUIRED)
	}
	if !h.service.Auth.CanRegisterOAuthUser() {
		return utils.Err(c, "new account registration is disabled", models.CODE_SIGNUP_DISABLED)
	}
	name := h.appleDisplayName(param.Name, identity.Subject)
	userUid, err = h.service.OAuth.RegisterAppleUser(identity, name)
	if errors.Is(err, repositories.ErrOAuthAccountLinkRequired) {
		return utils.Err(c, "sign in to the existing account and link Apple ID", models.CODE_ACCOUNT_LINK_REQUIRED)
	}
	if errors.Is(err, repositories.ErrOAuthIdentityConflict) {
		return utils.Err(c, "Apple ID is already linked", models.CODE_DUPLICATED_VALUE)
	}
	if errors.Is(err, repositories.ErrOAuthNameConflict) {
		name = h.appleDisplayName("", identity.Subject+time.Now().String())
		userUid, err = h.service.OAuth.RegisterAppleUser(identity, name)
	}
	if err != nil || userUid < 1 {
		return utils.Err(c, "failed to register the Apple account", models.CODE_FAILED_OPERATION)
	}
	return h.finishMobileLogin(c, userUid)
}

// AppleLinkNonceHandler는 로그인한 사용자에게만 계정 연결용 nonce를 발급한다.
func (h *NuboOAuth2Handler) AppleLinkNonceHandler(c fiber.Ctx) error {
	if len(configs.GetAppleClientIDs()) == 0 {
		return utils.Err(c, "apple oauth is not configured", models.CODE_FAILED_OPERATION)
	}
	userUid := uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	nonce, err := h.service.OAuth.IssueAppleNonce(appleNonceLink, userUid)
	if err != nil {
		return utils.Err(c, "failed to issue an Apple link nonce", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, models.AppleNonceResult{Nonce: nonce})
}

// AppleLinkHandler는 현재 SENSTA 계정과 Apple 계정을 각각 증명한 뒤 연결한다.
func (h *NuboOAuth2Handler) AppleLinkHandler(c fiber.Ctx) error {
	param, identity, ok := h.verifyAppleRequest(c)
	if !ok {
		return nil
	}
	userUid := uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	consumed, err := h.service.OAuth.ConsumeAppleNonce(appleNonceLink, userUid, param.Nonce)
	if err != nil {
		return utils.Err(c, "failed to consume the Apple link nonce", models.CODE_FAILED_OPERATION)
	}
	if !consumed {
		return utils.Err(c, "invalid or expired Apple link nonce", models.CODE_INVALID_TOKEN)
	}
	identity.Email = strings.ToLower(strings.TrimSpace(identity.Email))
	if err := h.service.OAuth.LinkAppleIdentity(userUid, identity); err != nil {
		if errors.Is(err, repositories.ErrOAuthIdentityConflict) {
			return utils.Err(c, "Apple ID is already linked", models.CODE_DUPLICATED_VALUE)
		}
		return utils.Err(c, "failed to link the Apple account", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, models.OAuthIdentityStatus{Linked: true})
}

func (h *NuboOAuth2Handler) AppleStatusHandler(c fiber.Ctx) error {
	userUid := uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	linked, err := h.service.OAuth.AppleLinked(userUid)
	if err != nil {
		return utils.Err(c, "failed to load the Apple account status", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, models.OAuthIdentityStatus{Linked: linked})
}

// AppleDeleteNonceHandler는 연결된 Apple 계정의 탈퇴 재인증에만 쓸 nonce를 발급한다.
func (h *NuboOAuth2Handler) AppleDeleteNonceHandler(c fiber.Ctx) error {
	if len(configs.GetAppleClientIDs()) == 0 || h.appleRevoker == nil || !h.appleRevoker.Configured() {
		return utils.Err(c, "Apple token revocation is not configured", models.CODE_FAILED_OPERATION)
	}
	userUid := uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	linked, err := h.service.OAuth.AppleLinked(userUid)
	if err != nil {
		return utils.Err(c, "failed to load the Apple account status", models.CODE_FAILED_OPERATION)
	}
	if !linked {
		return utils.Err(c, "Apple ID is not linked", models.CODE_INVALID_PARAMETER)
	}
	nonce, err := h.service.OAuth.IssueAppleNonce(appleNonceDelete, userUid)
	if err != nil {
		return utils.Err(c, "failed to issue an Apple deletion nonce", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, models.AppleNonceResult{Nonce: nonce})
}

// AppleDeleteAccountHandler는 Apple 승인을 먼저 폐기한 뒤에만 로컬 계정을 삭제한다.
func (h *NuboOAuth2Handler) AppleDeleteAccountHandler(c fiber.Ctx) error {
	param := models.AppleDeleteAccountParam{}
	if err := c.Bind().Body(&param); err != nil || len(param.IdentityToken) > 20000 ||
		len(param.AuthorizationCode) > 10000 || len(param.Nonce) > 256 ||
		strings.TrimSpace(param.Confirmation) != "DELETE" {
		return utils.Err(c, "invalid Apple account deletion request", models.CODE_INVALID_PARAMETER)
	}
	if h.appleRevoker == nil || !h.appleRevoker.Configured() {
		return utils.Err(c, "Apple token revocation is not configured", models.CODE_FAILED_OPERATION)
	}
	userUid := uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	identity, err := h.appleVerifier.Verify(ctx, param.IdentityToken, param.Nonce, configs.GetAppleClientIDs())
	if err != nil {
		log.Printf("apple oauth: deletion identity verification failed: %v", err)
		return utils.Err(c, publicAppleVerificationError(err), models.CODE_INVALID_TOKEN)
	}
	linkedUserUid, linked, err := h.service.OAuth.FindAppleUser(identity.Subject)
	if err != nil {
		return utils.Err(c, "failed to find the Apple account", models.CODE_FAILED_OPERATION)
	}
	if !linked || linkedUserUid != userUid {
		return utils.Err(c, "Apple ID does not match the signed-in account", models.CODE_NO_PERMISSION)
	}
	consumed, err := h.service.OAuth.ConsumeAppleNonce(appleNonceDelete, userUid, param.Nonce)
	if err != nil {
		return utils.Err(c, "failed to consume the Apple deletion nonce", models.CODE_FAILED_OPERATION)
	}
	if !consumed {
		return utils.Err(c, "invalid or expired Apple nonce", models.CODE_INVALID_TOKEN)
	}
	exchange, err := h.appleRevoker.Exchange(ctx, identity.Audience, param.AuthorizationCode)
	if err != nil {
		log.Printf("apple oauth: authorization code exchange failed: %v", err)
		return utils.Err(c, "failed to validate Apple authorization", models.CODE_FAILED_OPERATION)
	}
	exchangedIdentity, err := h.appleVerifier.Verify(ctx, exchange.IdentityToken, param.Nonce, []string{identity.Audience})
	if err != nil || exchangedIdentity.Subject != identity.Subject {
		log.Printf("apple oauth: exchanged identity did not match deletion request")
		return utils.Err(c, "Apple authorization does not match the account", models.CODE_INVALID_TOKEN)
	}
	if err := h.appleRevoker.Revoke(ctx, identity.Audience, exchange.RefreshToken); err != nil {
		log.Printf("apple oauth: token revocation failed: %v", err)
		return utils.Err(c, "failed to revoke Apple authorization", models.CODE_FAILED_OPERATION)
	}
	if err := h.service.User.DeleteAccount(userUid, param.Confirmation); err != nil {
		return utils.Err(c, "failed to delete the account", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

func (h *NuboOAuth2Handler) verifyAppleRequest(c fiber.Ctx) (models.AppleAuthParam, models.AppleIdentity, bool) {
	param := models.AppleAuthParam{}
	if err := c.Bind().Body(&param); err != nil || len(param.IdentityToken) > 20000 || len(param.Nonce) > 256 {
		_ = utils.Err(c, "invalid Apple sign in request", models.CODE_INVALID_PARAMETER)
		return param, models.AppleIdentity{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	identity, err := h.appleVerifier.Verify(ctx, param.IdentityToken, param.Nonce, configs.GetAppleClientIDs())
	if err != nil {
		// 토큰 원문·subject·email은 남기지 않고 검증 단계만 운영 로그와 앱에 구분한다.
		log.Printf("apple oauth: identity token verification failed: %v", err)
		_ = utils.Err(c, publicAppleVerificationError(err), models.CODE_INVALID_TOKEN)
		return param, models.AppleIdentity{}, false
	}
	return param, identity, true
}

func publicAppleVerificationError(err error) string {
	message := err.Error()
	for _, allowed := range []string{
		"Apple token audience is not allowed",
		"Apple token nonce does not match",
		"Apple email is not verified",
	} {
		if strings.Contains(message, allowed) {
			return allowed
		}
	}
	return "invalid Apple identity token"
}

func (h *NuboOAuth2Handler) appleDisplayName(raw, subject string) string {
	name := strings.TrimSpace(utils.Escape(raw))
	runes := []rune(name)
	if len(runes) > 30 {
		name = string(runes[:30])
	}
	if len([]rune(name)) >= 2 && h.service.Auth.CheckNameAllowed(name) == nil && !h.service.Auth.CheckNameExists(name, 0) {
		return name
	}
	digest := sha256.Sum256([]byte(subject))
	return fmt.Sprintf("Apple 사용자 %x", digest[:4])
}

func (h *NuboOAuth2Handler) finishMobileLogin(c fiber.Ctx, userUid uint) error {
	auth, refresh := h.service.OAuth.GenerateTokens(userUid)
	if auth == "" || refresh == "" {
		return utils.Err(c, "failed to generate account tokens", models.CODE_FAILED_OPERATION)
	}
	h.service.OAuth.SaveRefreshToken(userUid, refresh, utils.DeviceName(c.Get("User-Agent")))
	user := h.service.OAuth.GetUserInfo(userUid)
	user.Token = auth
	user.Refresh = refresh
	return utils.Ok(c, user)
}

// 기존 Android 경로를 유지하면서 Android와 iOS의 Google ID 토큰을 검증한다.
func (h *NuboOAuth2Handler) AndroidGoogleOAuthHandler(c fiber.Ctx) error {
	androidClientID := configs.GetGoogleAndroidClientID()
	if androidClientID == "" {
		return utils.Err(c, "google oauth is not configured", models.CODE_FAILED_OPERATION)
	}
	idToken := c.FormValue("id_token")
	if len(idToken) < 1 {
		return utils.Err(c, "id_token is empty", models.CODE_INVALID_PARAMETER)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	payload, err := idtoken.Validate(ctx, idToken, androidClientID)
	if err != nil {
		return utils.Err(c, "invalid google token", models.CODE_INVALID_TOKEN)
	}
	userInfo := googleUserFromIDTokenPayload(payload)
	if !validGoogleIDTokenInfo(userInfo, androidClientID) {
		return utils.Err(c, "invalid google token claims", models.CODE_INVALID_TOKEN)
	}

	userUid := h.UtilRegisterUser(userInfo.Email, userInfo.Name, userInfo.Picture)
	if userUid < 1 {
		return utils.Err(c, "failed to registrate a user", models.CODE_FAILED_OPERATION)
	}
	if !h.service.Auth.CanAuthenticate(userUid) {
		return utils.Err(c, "this account is not allowed to sign in", models.CODE_NO_PERMISSION)
	}

	auth, refresh := h.service.OAuth.GenerateTokens(userUid)
	h.service.OAuth.SaveRefreshToken(userUid, refresh, utils.DeviceName(c.Get("User-Agent")))

	user := h.service.OAuth.GetUserInfo(userUid)
	user.Token = auth
	user.Refresh = refresh
	return utils.Ok(c, user)
}

// 구글 OAuth 로그인을 위해 리다이렉트
func (h *NuboOAuth2Handler) GoogleOAuthRequestHandler(c fiber.Ctx) error {
	state := beginOAuth(c)
	googleConfig := googleOAuthConfig()
	url := googleConfig.AuthCodeURL(state)
	return c.Redirect().To(url)
}

// 구글 OAuth 콜백 핸들러
func (h *NuboOAuth2Handler) GoogleOAuthCallbackHandler(c fiber.Ctx) error {
	if configs.Env.OAuthGoogleID == "" {
		return c.Redirect().To(configs.Env.Domain)
	}
	if configs.Env.OAuthGoogleSecret == "" {
		return oauthStopped(c, "google", "OAUTH_GOOGLE_SECRET is empty", nil)
	}

	googleConfig := googleOAuthConfig()
	token, err := utils.OAuth2ExchangeToken(c, googleConfig)
	if err != nil {
		return oauthStopped(c, "google", "could not exchange the code for a token", err)
	}

	client := googleConfig.Client(context.Background(), token)
	resp, err := client.Get("https://www.googleapis.com/oauth2/v2/userinfo")
	if err != nil {
		return oauthStopped(c, "google", "could not read the account", err)
	}
	defer resp.Body.Close()

	var userInfo models.GoogleUser
	err = json.NewDecoder(resp.Body).Decode(&userInfo)
	if err != nil {
		return oauthStopped(c, "google", "could not read the account", err)
	}
	if !userInfo.VerifiedEmail {
		return oauthStopped(c, "google", "the account has no verified email", nil)
	}

	userUid := h.UtilRegisterUser(userInfo.Email, userInfo.Name, userInfo.Picture)
	if userUid < 1 {
		return h.oauthNotRegistered(c, "google")
	}

	return h.UtilFinishLogin(c, userUid)
}

// 카카오 OAuth 로그인을 위해 리다이렉트
func (h *NuboOAuth2Handler) KakaoOAuthRequestHandler(c fiber.Ctx) error {
	state := beginOAuth(c)
	kakaoConfig := kakaoOAuthConfig()
	url := kakaoConfig.AuthCodeURL(state)
	return c.Redirect().To(url)
}

// 카카오 OAuth 콜백 핸들러
func (h *NuboOAuth2Handler) KakaoOAuthCallbackHandler(c fiber.Ctx) error {
	if configs.Env.OAuthKakaoID == "" {
		return c.Redirect().To(configs.Env.Domain)
	}
	if configs.Env.OAuthKakaoSecret == "" {
		return oauthStopped(c, "kakao", "OAUTH_KAKAO_SECRET is empty", nil)
	}

	kakaoConfig := kakaoOAuthConfig()
	token, err := utils.OAuth2ExchangeToken(c, kakaoConfig)
	if err != nil {
		return oauthStopped(c, "kakao", "could not exchange the code for a token", err)
	}

	client := kakaoConfig.Client(context.Background(), token)
	resp, err := client.Get("https://kapi.kakao.com/v2/user/me")
	if err != nil {
		return oauthStopped(c, "kakao", "could not read the account", err)
	}
	defer resp.Body.Close()

	var userInfo models.KakaoUser
	err = json.NewDecoder(resp.Body).Decode(&userInfo)
	if err != nil {
		return oauthStopped(c, "kakao", "could not read the account", err)
	}

	// 이메일이 기존 계정과의 연결 고리이므로 카카오가 확인한 주소만 받아들인다.
	if !userInfo.KakaoAccount.IsEmailValid || !userInfo.KakaoAccount.IsEmailVerified {
		return oauthStopped(c, "kakao", "the account has no verified email", nil)
	}

	id := userInfo.KakaoAccount.Email
	name := userInfo.KakaoAccount.Profile.Nickname
	profile := userInfo.KakaoAccount.Profile.ProfileImageUrl
	userUid := h.UtilRegisterUser(id, name, profile)
	if userUid < 1 {
		return h.oauthNotRegistered(c, "kakao")
	}
	return h.UtilFinishLogin(c, userUid)
}

// 소셜 로그인을 시작하며 확인용 값과 돌아갈 주소를 쿠키에 남긴다. 지난번에 남은 주소가 쓰이지 않도록 늘 덮어쓴다.
func beginOAuth(c fiber.Ctx) string {
	state := uuid.NewString()
	utils.SaveCookie(c, models.OAUTH_STATE, state, 1)
	utils.SaveCookie(c, models.OAUTH_RETURN, url.QueryEscape(utils.ReturnPath(c.Query("redirect"))), 1)
	return state
}

func oauthReturnPath(c fiber.Ctx) string {
	path, err := url.QueryUnescape(c.Cookies(models.OAUTH_RETURN))
	if err != nil {
		return ""
	}
	return utils.ReturnPath(path)
}

// 로그인 화면으로 돌려보내 까닭을 보여 준다. 돌아갈 주소는 그대로 이어 준다.
func oauthLoginPage(c fiber.Ctx, reason string) error {
	target := configs.Env.Domain + "/auth/login?oauth=" + reason
	if path := oauthReturnPath(c); path != "" {
		target += "&redirect=" + url.QueryEscape(path)
	}
	return c.Redirect().To(target)
}

// 소셜 로그인이 중간에 멈추면 로그인 화면으로 돌려보내고, 운영자가 까닭을 찾을 수 있게 서버 기록에 남긴다.
// 제공자의 오류 응답에는 코드나 비밀 값이 들어 있지 않다.
func oauthStopped(c fiber.Ctx, provider string, reason string, err error) error {
	if err != nil {
		log.Printf("%s oauth: login stopped: %s: %v", provider, reason, err)
	} else {
		log.Printf("%s oauth: login stopped: %s", provider, reason)
	}
	return oauthLoginPage(c, "stopped")
}

// 기존 회원이 아니고 새로 가입시키지도 못했다.
func (h *NuboOAuth2Handler) oauthNotRegistered(c fiber.Ctx, provider string) error {
	if !h.service.Auth.CanRegisterOAuthUser() {
		return oauthLoginPage(c, "closed")
	}
	return oauthStopped(c, provider, "no member could be found or created", nil)
}

// 이미 등록된 사용자인지 확인하고 필요 시 등록 후 고유번호 반환
func (h *NuboOAuth2Handler) UtilRegisterUser(id string, name string, profile string) uint {
	id = strings.TrimSpace(id)
	if !utils.IsValidEmail(id) {
		return 0
	}
	name = oauthDisplayName(name)
	isRegistered := h.service.Auth.CheckEmailExists(id)
	var userUid uint
	if !isRegistered {
		if !h.service.Auth.CanRegisterOAuthUser() {
			return 0
		}
		// 이름이 겹치거나 쓸 수 없으면 가입이 말없이 실패하므로 임시 이름을 준다. 회원이 나중에 바꿀 수 있다.
		if len([]rune(name)) < 2 || h.service.Auth.CheckNameAllowed(name) != nil || h.service.Auth.CheckNameExists(name, 0) {
			digest := sha256.Sum256([]byte(id + time.Now().String()))
			name = fmt.Sprintf("회원 %x", digest[:4])
		}
		userUid = h.service.OAuth.RegisterOAuthUser(id, name, profile)
	} else {
		userUid = h.service.OAuth.GetUserUid(id)
	}
	return userUid
}

// 토큰 저장 및 쿠키에 사용자 정보 전달
func (h *NuboOAuth2Handler) UtilFinishLogin(c fiber.Ctx, userUid uint) error {
	if !h.service.Auth.CanAuthenticate(userUid) {
		return oauthLoginPage(c, "stopped")
	}
	accessHours, refreshDays := configs.GetJWTAccessRefresh()
	auth, refresh := h.service.OAuth.GenerateTokens(userUid)
	h.service.OAuth.SaveRefreshToken(userUid, refresh, utils.DeviceName(c.Get("User-Agent")))

	utils.SaveCookie(c, models.AUTH_TOKEN, auth, accessHours)
	utils.SaveCookie(c, models.REFRESH_TOKEN, refresh, refreshDays*24)

	return c.Redirect().To(configs.Env.Domain + oauthReturnPath(c))
}

// 외부에서 받은 이름을 다른 가입 경로와 같이 이스케이프하고 이름 컬럼 길이(30자)에 맞춘다.
func oauthDisplayName(raw string) string {
	const maxNameLength = 30
	runes := []rune(strings.TrimSpace(raw))
	if len(runes) > maxNameLength {
		runes = runes[:maxNameLength]
	}
	for len(runes) > 0 {
		if name := utils.Escape(string(runes)); len([]rune(name)) <= maxNameLength {
			return name
		}
		runes = runes[:len(runes)-1]
	}
	return ""
}

func oauthRedirectURL(provider string) string {
	return fmt.Sprintf("%s/%s/auth/%s/callback", configs.Env.Domain, configs.Env.GoapiBase, provider)
}

func googleOAuthConfig() oauth2.Config {
	return oauth2.Config{
		RedirectURL:  oauthRedirectURL("google"),
		ClientID:     configs.Env.OAuthGoogleID,
		ClientSecret: configs.Env.OAuthGoogleSecret,
		Scopes:       []string{"https://www.googleapis.com/auth/userinfo.profile", "https://www.googleapis.com/auth/userinfo.email"},
		Endpoint:     google.Endpoint,
	}
}

func kakaoOAuthConfig() oauth2.Config {
	return oauth2.Config{
		RedirectURL:  oauthRedirectURL("kakao"),
		ClientID:     configs.Env.OAuthKakaoID,
		ClientSecret: configs.Env.OAuthKakaoSecret,
		Scopes:       []string{"account_email", "profile_image", "profile_nickname"},
		Endpoint: oauth2.Endpoint{
			AuthURL:  "https://kauth.kakao.com/oauth/authorize",
			TokenURL: "https://kauth.kakao.com/oauth/token",
		},
	}
}

func validGoogleIDTokenInfo(user models.GoogleUser, clientID string) bool {
	return clientID != "" && user.Audience == clientID && user.Email != "" && user.EmailVerified == "true"
}

func googleUserFromIDTokenPayload(payload *idtoken.Payload) models.GoogleUser {
	if payload == nil {
		return models.GoogleUser{}
	}
	claim := func(key string) string {
		value, _ := payload.Claims[key].(string)
		return value
	}
	verified, _ := payload.Claims["email_verified"].(bool)
	return models.GoogleUser{
		ID:            payload.Subject,
		Audience:      payload.Audience,
		Email:         claim("email"),
		EmailVerified: fmt.Sprintf("%t", verified),
		Name:          claim("name"),
		Picture:       claim("picture"),
	}
}
