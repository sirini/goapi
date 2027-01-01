package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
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
)

const naverRequestTimeout = 10 * time.Second
const naverResponseLimit = 1 << 20

// 네이버 OAuth 로그인을 위해 리다이렉트
func (h *NuboOAuth2Handler) NaverOAuthRequestHandler(c fiber.Ctx) error {
	state := uuid.NewString()
	utils.SaveCookie(c, models.OAUTH_STATE, state, 1)
	return c.Redirect().To(naverAuthorizeURL(state))
}

// 로그인한 회원의 네이버 연결 여부
func (h *NuboOAuth2Handler) NaverStatusHandler(c fiber.Ctx) error {
	if configs.Env.OAuthNaverID == "" {
		return utils.Ok(c, models.NaverLinkStatus{})
	}
	linked, err := h.service.OAuth.NaverLinked(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	if err != nil {
		return utils.Err(c, "failed to load the Naver account status", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, models.NaverLinkStatus{Available: true, Linked: linked})
}

// 로그인한 회원이 자신의 네이버 계정을 연결하도록 이동할 주소를 발급
func (h *NuboOAuth2Handler) NaverLinkHandler(c fiber.Ctx) error {
	if configs.Env.OAuthNaverID == "" {
		return utils.Err(c, "naver oauth is not configured", models.CODE_FAILED_OPERATION)
	}
	state, err := h.service.OAuth.IssueNaverLinkState(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	if err != nil {
		return utils.Err(c, "failed to start linking the Naver account", models.CODE_FAILED_OPERATION)
	}
	utils.SaveCookie(c, models.OAUTH_STATE, state, 1)
	return utils.Ok(c, models.OAuthLinkResult{URL: naverAuthorizeURL(state)})
}

// 네이버 연결 해제
func (h *NuboOAuth2Handler) NaverUnlinkHandler(c fiber.Ctx) error {
	if err := h.service.OAuth.UnlinkNaver(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))); err != nil {
		return utils.Err(c, "failed to unlink the Naver account", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

// 네이버 OAuth 콜백 핸들러
func (h *NuboOAuth2Handler) NaverOAuthCallbackHandler(c fiber.Ctx) error {
	state := c.FormValue("state")
	if configs.Env.OAuthNaverID == "" || !utils.OAuthStateMatches(c.Cookies(models.OAUTH_STATE), state) {
		return c.Redirect().To(configs.Env.Domain)
	}
	c.ClearCookie(models.OAUTH_STATE)

	ctx, cancel := context.WithTimeout(context.Background(), naverRequestTimeout)
	defer cancel()
	user, err := h.fetchNaver(ctx, c.FormValue("code"), state)
	if err != nil {
		// 네이버의 토큰 주소에는 비밀 값과 인증 코드가 들어 있으므로, 주소가 붙은 오류는 까닭만 남긴다.
		var requestError *url.Error
		if errors.As(err, &requestError) {
			err = requestError.Err
		}
		return oauthStopped(c, "naver", "could not exchange the code or read the account", err)
	}
	if !validNaverSubject(user.Response.ID) {
		return oauthStopped(c, "naver", "the account came back without an id", nil)
	}
	if services.IsNaverLinkState(state) {
		return h.finishNaverLink(c, state, user)
	}
	return h.finishNaverLogin(c, user)
}

// 로그인한 상태에서 시작한 요청이므로 네이버 고유 ID를 그 회원에게 연결한다.
func (h *NuboOAuth2Handler) finishNaverLink(c fiber.Ctx, state string, user models.NaverUser) error {
	userUid, ok, err := h.service.OAuth.ConsumeNaverLinkState(state)
	if err != nil || !ok || !h.service.Auth.CanAuthenticate(userUid) {
		return c.Redirect().To(configs.Env.Domain)
	}
	result := "linked"
	if err := h.service.OAuth.LinkNaverIdentity(userUid, user.Response.ID, naverEmail(user)); err != nil {
		result = "failed"
		if errors.Is(err, repositories.ErrOAuthIdentityConflict) {
			result = "conflict"
		} else {
			log.Printf("naver oauth: linking failed: %v", err)
		}
	}
	return c.Redirect().To(fmt.Sprintf("%s/user/%d?naver=%s", configs.Env.Domain, userUid, result))
}

// 연결된 고유 ID로만 기존 회원을 찾는다. 이메일만 같은 회원이 있으면 로그인시키지 않고 연결을 안내한다.
func (h *NuboOAuth2Handler) finishNaverLogin(c fiber.Ctx, user models.NaverUser) error {
	subject := user.Response.ID
	userUid, linked, err := h.service.OAuth.FindNaverUser(subject)
	if err != nil {
		log.Printf("naver oauth: failed to find the linked account: %v", err)
		return c.Redirect().To(configs.Env.Domain)
	}
	if linked {
		return h.UtilFinishLogin(c, userUid)
	}

	email := naverEmail(user)
	if email == "" {
		return c.Redirect().To(configs.Env.Domain)
	}
	linkRequired := configs.Env.Domain + "/auth/login?oauth=naver-link"
	if h.service.Auth.CheckEmailExists(email) {
		return c.Redirect().To(linkRequired)
	}
	if !h.service.Auth.CanRegisterOAuthUser() {
		return c.Redirect().To(configs.Env.Domain)
	}
	fallback := naverFallbackName(subject)
	name := oauthDisplayName(user.Response.Nickname)
	if len([]rune(name)) < 2 || h.service.Auth.CheckNameAllowed(name) != nil {
		name = fallback
	}
	userUid, err = h.service.OAuth.RegisterNaverUser(subject, email, name, user.Response.ProfileImage)
	if errors.Is(err, repositories.ErrOAuthNameConflict) {
		userUid, err = h.service.OAuth.RegisterNaverUser(subject, email, fallback, user.Response.ProfileImage)
	}
	if errors.Is(err, repositories.ErrOAuthAccountLinkRequired) {
		return c.Redirect().To(linkRequired)
	}
	if err != nil || userUid < 1 {
		log.Printf("naver oauth: registration failed: %v", err)
		return c.Redirect().To(configs.Env.Domain)
	}
	return h.UtilFinishLogin(c, userUid)
}

func naverAuthorizeURL(state string) string {
	query := url.Values{
		"response_type": {"code"},
		"client_id":     {configs.Env.OAuthNaverID},
		"redirect_uri":  {oauthRedirectURL("naver")},
		"state":         {state},
	}
	return "https://nid.naver.com/oauth2.0/authorize?" + query.Encode()
}

// 고유 ID는 ascii 컬럼(255자)에 저장하므로 그 밖의 값은 받지 않는다.
func validNaverSubject(subject string) bool {
	if subject == "" || len(subject) > 255 {
		return false
	}
	for _, char := range subject {
		if char <= ' ' || char > '~' {
			return false
		}
	}
	return true
}

func naverEmail(user models.NaverUser) string {
	email := strings.ToLower(strings.TrimSpace(user.Response.Email))
	if len(email) > 100 || !utils.IsValidEmail(email) {
		return ""
	}
	return email
}

func naverFallbackName(subject string) string {
	digest := sha256.Sum256([]byte(subject))
	return fmt.Sprintf("네이버 사용자 %x", digest[:4])
}

// 인증 코드를 토큰으로 바꾸고 네이버 회원 정보를 가져온다.
func fetchNaverUser(ctx context.Context, code string, state string) (models.NaverUser, error) {
	user := models.NaverUser{}
	query := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {configs.Env.OAuthNaverID},
		"client_secret": {configs.Env.OAuthNaverSecret},
		"redirect_uri":  {oauthRedirectURL("naver")},
		"code":          {code},
		"state":         {state},
	}
	token := struct {
		AccessToken string `json:"access_token"`
	}{}
	if err := naverGet(ctx, "https://nid.naver.com/oauth2.0/token?"+query.Encode(), "", &token); err != nil {
		return user, err
	}
	if token.AccessToken == "" {
		return user, fmt.Errorf("naver did not return an access token")
	}
	err := naverGet(ctx, "https://openapi.naver.com/v1/nid/me", token.AccessToken, &user)
	return user, err
}

func naverGet(ctx context.Context, target string, accessToken string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("naver responded with status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, naverResponseLimit)).Decode(result)
}
