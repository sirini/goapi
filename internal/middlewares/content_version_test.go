package middlewares

import (
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
)

func TestContentVersionChangesOnlyAfterPublicMutations(t *testing.T) {
	app := fiber.New()
	app.Use(CountContentChanges)
	app.Get("/goapi/home/content-version", ContentVersionHandler)
	app.All("/*", func(c fiber.Ctx) error {
		if c.Query("fail") != "" {
			return fiber.ErrInternalServerError
		}
		return c.SendString("ok")
	})
	version := func() string {
		t.Helper()
		response, err := app.Test(httptest.NewRequest("GET", "/goapi/home/content-version", nil))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		return string(body)
	}
	for _, test := range []struct {
		method, path string
		changes      bool
	}{
		{"GET", "/goapi/board/list", false},
		{"POST", "/goapi/home/page-visit", false},
		{"POST", "/goapi/auth/signin", false},
		{"POST", "/goapi/chat/save", false},
		{"PATCH", "/goapi/home/noti/checked", false},
		{"POST", "/goapi/editor/write", true},
		{"PATCH", "/goapi/board/reaction", true},
		{"DELETE", "/goapi/auth/account", true},
		{"POST", "/goapi/admin/board/create", true},
		{"POST", "/goapi/editor/write?fail=1", true},
	} {
		before := version()
		if _, err := app.Test(httptest.NewRequest(test.method, test.path, nil)); err != nil {
			t.Fatal(err)
		}
		if changed := version() != before; changed != test.changes {
			t.Errorf("%s %s: changed = %v, want %v", test.method, test.path, changed, test.changes)
		}
	}
}
