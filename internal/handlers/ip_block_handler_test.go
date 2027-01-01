package handlers

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type blockEverything struct{ services.IpBlockService }

func (blockEverything) IsBlocked(string) bool { return true }

func TestGuardBlocksWritingButNotReading(t *testing.T) {
	previous := configs.Env
	t.Cleanup(func() { configs.Env = previous })
	configs.Env.GoapiBase, configs.Env.Domain, configs.Env.JWTSecretKey = "goapi", "https://example.test", strings.Repeat("k", 40)

	app := fiber.New()
	api := app.Group("/goapi")
	api.Use(NewNuboIpBlockHandler(&services.Service{IpBlock: blockEverything{}}).Guard)
	api.All("/*", func(c fiber.Ctx) error { return c.SendString("open") })
	token := func(uid uint) string {
		auth, _, err := utils.GenerateTokenPair(uid, utils.NewSessionId(), 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + auth
	}
	for _, test := range []struct {
		method, path string
		user         uint
		open         bool
	}{
		{"GET", "/board/view", 0, true},
		{"GET", "/auth/google/request", 0, false},
		{"GET", "/auth/naver/callback", 0, false},
		{"POST", "/auth/signup", 0, false},
		{"POST", "/auth/android/google", 0, false},
		{"POST", "/editor/write", 7, false},
		{"POST", "/Editor/Write/", 7, false},
		{"POST", "/comment/write", 7, false},
		{"POST", "/editor/write/auth/signin", 7, false},
		{"PATCH", "/auth/update", 7, false},
		{"POST", "/auth/signin", 0, true},
		{"POST", "/auth/refresh", 0, true},
		{"DELETE", "/auth/account", 7, true},
		{"POST", "/auth/newsletter", 0, true},
		{"PATCH", "/home/noti/checked/3", 7, true},
		{"POST", "/editor/write", 1, true},
		{"DELETE", "/admin/system/ip-block", 1, true},
	} {
		request := httptest.NewRequest(test.method, "/goapi"+test.path, nil)
		if test.user > 0 {
			request.Header.Set(models.AUTH_KEY, token(test.user))
		}
		response, err := app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if open := string(body) == "open"; open != test.open {
			t.Errorf("%s %s by %d: open = %v, %s", test.method, test.path, test.user, open, body)
		}
	}
}
