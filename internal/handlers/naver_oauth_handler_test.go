package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
)

type naverOAuthStub struct {
	services.OAuthService
	owner         uint
	linkOwner     uint
	linkErr       error
	linkedTo      uint
	signedIn      uint
	registered    []string
	nameConflicts int
}

func (s *naverOAuthStub) FindNaverUser(string) (uint, bool, error) { return s.owner, s.owner > 0, nil }
func (s *naverOAuthStub) ConsumeNaverLinkState(string) (uint, bool, error) {
	return s.linkOwner, s.linkOwner > 0, nil
}
func (s *naverOAuthStub) LinkNaverIdentity(uid uint, _ string, _ string) error {
	if s.linkErr == nil {
		s.linkedTo = uid
	}
	return s.linkErr
}
func (s *naverOAuthStub) RegisterNaverUser(_ string, _ string, name string, _ string) (uint, error) {
	s.registered = append(s.registered, name)
	if len(s.registered) <= s.nameConflicts {
		return 0, repositories.ErrOAuthNameConflict
	}
	return 31, nil
}
func (*naverOAuthStub) GenerateTokens(uint) (string, string)     { return "access", "refresh" }
func (s *naverOAuthStub) SaveRefreshToken(uid uint, _, _ string) { s.signedIn = uid }

type naverAuthStub struct {
	services.AuthService
	emailExists bool
	noSignup    bool
}

func (*naverAuthStub) CheckNameAllowed(string) error  { return nil }
func (*naverAuthStub) CanAuthenticate(uid uint) bool  { return uid > 0 }
func (s *naverAuthStub) CheckEmailExists(string) bool { return s.emailExists }
func (s *naverAuthStub) CanRegisterOAuthUser() bool   { return !s.noSignup }

func TestNaverCallback(t *testing.T) {
	previous := configs.Env
	configs.Env.OAuthNaverID = "naver-client"
	configs.Env.Domain = "https://example.com"
	t.Cleanup(func() { configs.Env = previous })
	const home = "https://example.com"

	for _, test := range []struct {
		name       string
		state      string
		cookie     string
		subject    string
		email      string
		oauth      naverOAuthStub
		auth       naverAuthStub
		location   string
		signedIn   uint
		linkedTo   uint
		registered int
		returnTo   string
	}{
		{name: "linked member signs in even after the email changed", state: "s", subject: "naver-1", email: "new@example.com",
			oauth: naverOAuthStub{owner: 7}, location: home, signedIn: 7},
		{name: "matching email alone never signs in", state: "s", subject: "attacker", email: "victim@example.com",
			auth: naverAuthStub{emailExists: true}, location: home + "/auth/login?oauth=naver-link"},
		{name: "new member is registered with the subject", state: "s", subject: "naver-2", email: "new@example.com",
			location: home, signedIn: 31, registered: 1},
		{name: "taken nickname falls back", state: "s", subject: "naver-2", email: "new@example.com",
			oauth: naverOAuthStub{nameConflicts: 1}, location: home, signedIn: 31, registered: 2},
		{name: "registration policy is respected", state: "s", subject: "naver-2", email: "new@example.com",
			auth: naverAuthStub{noSignup: true}, location: home + "/auth/login?oauth=closed"},
		{name: "missing subject is rejected", state: "s", email: "new@example.com", location: home + "/auth/login?oauth=stopped"},
		{name: "member goes back to the post", state: "s", subject: "naver-1", oauth: naverOAuthStub{owner: 7},
			returnTo: "/board/free/12?page=2", location: home + "/board/free/12?page=2", signedIn: 7},
		{name: "never leaves the site", state: "s", subject: "naver-1", oauth: naverOAuthStub{owner: 7},
			returnTo: "//evil.example", location: home, signedIn: 7},
		{name: "a failed sign-in keeps the way back", state: "s", email: "new@example.com",
			returnTo: "/board/free/12", location: home + "/auth/login?oauth=stopped&redirect=%2Fboard%2Ffree%2F12"},
		{name: "state must match the browser", state: "s", cookie: "other", subject: "naver-1",
			oauth: naverOAuthStub{owner: 7}, location: home + "/auth/login?oauth=stopped"},
		{name: "member links own account", state: "link.7.x", subject: "naver-1",
			oauth: naverOAuthStub{linkOwner: 7}, location: home + "/user/7?naver=linked", linkedTo: 7},
		{name: "account linked elsewhere is refused", state: "link.7.x", subject: "naver-1",
			oauth: naverOAuthStub{linkOwner: 7, linkErr: repositories.ErrOAuthIdentityConflict}, location: home + "/user/7?naver=conflict"},
		{name: "forged link state is refused", state: "link.7.x", subject: "naver-1",
			oauth: naverOAuthStub{owner: 7}, location: home},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := &NuboOAuth2Handler{
				service: &services.Service{OAuth: &test.oauth, Auth: &test.auth},
				fetchNaver: func(context.Context, string, string) (models.NaverUser, error) {
					user := models.NaverUser{}
					user.Response.ID = test.subject
					user.Response.Email = test.email
					user.Response.Nickname = "nickname"
					return user, nil
				},
			}
			app := fiber.New()
			app.Get("/callback", handler.NaverOAuthCallbackHandler)
			request := httptest.NewRequest("GET", "/callback?code=c&state="+url.QueryEscape(test.state), nil)
			cookie := test.cookie
			if cookie == "" {
				cookie = test.state
			}
			request.AddCookie(&http.Cookie{Name: models.OAUTH_STATE, Value: cookie})
			if test.returnTo != "" {
				request.AddCookie(&http.Cookie{Name: models.OAUTH_RETURN, Value: url.QueryEscape(test.returnTo)})
			}
			response, err := app.Test(request)
			if err != nil {
				t.Fatal(err)
			}
			if got := response.Header.Get("Location"); got != test.location {
				t.Fatalf("location = %q, want %q", got, test.location)
			}
			if test.oauth.signedIn != test.signedIn || test.oauth.linkedTo != test.linkedTo || len(test.oauth.registered) != test.registered {
				t.Fatalf("signedIn=%d linkedTo=%d registered=%v", test.oauth.signedIn, test.oauth.linkedTo, test.oauth.registered)
			}
		})
	}
}

func TestOAuthRequestRemembersTheWayBack(t *testing.T) {
	previous := configs.Env
	configs.Env.OAuthNaverID, configs.Env.Domain = "naver-client", "https://example.com"
	t.Cleanup(func() { configs.Env = previous })
	handler := &NuboOAuth2Handler{}
	app := fiber.New()
	app.Get("/google", handler.GoogleOAuthRequestHandler)
	app.Get("/kakao", handler.KakaoOAuthRequestHandler)
	app.Get("/naver", handler.NaverOAuthRequestHandler)
	for _, provider := range []string{"google", "kakao", "naver"} {
		// 주소가 없거나 잘못되면 지난번 주소를 빈 값으로 덮어쓴다.
		for redirect, want := range map[string]string{"/board/free/12?page=2": "/board/free/12?page=2", "": "", "https://evil.example": ""} {
			response, err := app.Test(httptest.NewRequest("GET", "/"+provider+"?redirect="+url.QueryEscape(redirect), nil))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, cookie := range response.Cookies() {
				if cookie.Name == models.OAUTH_RETURN {
					found = true
					if got, _ := url.QueryUnescape(cookie.Value); got != want || !cookie.HttpOnly || cookie.Path != "/" {
						t.Errorf("%s %q: cookie = %+v", provider, redirect, cookie)
					}
				}
			}
			if !found {
				t.Errorf("%s %q: no return cookie", provider, redirect)
			}
		}
	}
}
