package middlewares

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/pkg/utils"
)

func TestContentVersionChangesOnlyAfterPublicMutations(t *testing.T) {
	app := fiber.New()
	app.Use(CountContentChanges)
	app.Get("/goapi/home/content-version", ContentVersionHandler)
	app.All("/*", func(c fiber.Ctx) error {
		if c.Query("post") != "" {
			utils.ChangedPost(c, "free", 7)
		}
		if c.Query("fail") != "" {
			return fiber.ErrInternalServerError
		}
		return c.SendString("ok")
	})
	last := changes.Since("", 0)
	version := func() changes.Snapshot {
		t.Helper()
		url := fmt.Sprintf("/goapi/home/content-version?boot=%s&since=%d", last.Boot, last.Seq)
		response, err := app.Test(httptest.NewRequest("GET", url, nil))
		if err != nil {
			t.Fatal(err)
		}
		last = changes.Snapshot{}
		if err := json.NewDecoder(response.Body).Decode(&last); err != nil {
			t.Fatal(err)
		}
		return last
	}
	all := []changes.Change{{}}
	for _, test := range []struct {
		method, path string
		want         []changes.Change
	}{
		{"GET", "/goapi/board/list", nil},
		{"POST", "/goapi/home/page-visit", nil},
		{"POST", "/goapi/auth/signin", nil},
		{"POST", "/goapi/chat/save", nil},
		{"PATCH", "/goapi/home/noti/checked", nil},
		{"POST", "/goapi/editor/write", all},
		{"PATCH", "/goapi/board/reaction", all},
		{"DELETE", "/goapi/auth/account", all},
		{"POST", "/goapi/admin/board/create", all},
		{"POST", "/goapi/editor/write?fail=1", all},
		{"POST", "/goapi/editor/write?post=1", []changes.Change{{Board: "free", Post: 7}}},
		{"POST", "/goapi/comment/write", all},
		{"POST", "/goapi/editor/upload/images", nil},
	} {
		if _, err := app.Test(httptest.NewRequest(test.method, test.path, nil)); err != nil {
			t.Fatal(err)
		}
		got := version().Changes
		for i := range got {
			got[i].Seq = 0
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s %s: got %+v, want %+v", test.method, test.path, got, test.want)
		}
	}
}

// 임시 저장은 글을 쓰는 동안 계속 일어난다. 그때마다 다른 사람의 화면 저장본을 비우면 안 된다.
func TestDraftsDoNotCountAsContentChanges(t *testing.T) {
	for path, want := range map[string]bool{"/goapi/editor/draft": false, "/goapi/editor/write": true, "/goapi/admin/board/template": true} {
		if got := changesContent("PUT", path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
}
