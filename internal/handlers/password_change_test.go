package handlers

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
	"golang.org/x/crypto/bcrypt"
)

type passwordChangeAuthRepo struct {
	repositories.AuthRepository
	hash    string
	changed string
	refresh string
	cleared bool
}

func (r *passwordChangeAuthRepo) FindUserPasswordByUid(uint) string { return r.hash }
func (r *passwordChangeAuthRepo) UpdateUserPasswordHash(_ uint, hash string) error {
	r.changed = hash
	return nil
}
func (r *passwordChangeAuthRepo) ClearRefreshToken(uint)                          { r.cleared = r.refresh == "" }
func (r *passwordChangeAuthRepo) SaveRefreshToken(_ uint, token string, _ string) { r.refresh = token }
func (r *passwordChangeAuthRepo) FindUserInfoByUid(uid uint) (models.UserInfoResult, error) {
	return models.UserInfoResult{Uid: uid}, nil
}

type passwordChangeUserStub struct {
	services.UserService
	updated bool
}

func (*passwordChangeUserStub) GetUserInfo(uid uint) (models.UserInfoResult, error) {
	return models.UserInfoResult{Uid: uid}, nil
}
func (*passwordChangeUserStub) CheckRename(uint, string) error { return nil }
func (s *passwordChangeUserStub) ChangeUserInfo(models.UpdateUserInfoParam) error {
	s.updated = true
	return nil
}

type passwordChangeNameRepo struct{ repositories.UserRepository }

func (passwordChangeNameRepo) IsNameDuplicated(string, uint) bool { return false }

func TestUpdateMyInfoRequiresCurrentPassword(t *testing.T) {
	previous := configs.Env
	configs.Env.JWTSecretKey = "test-secret"
	previousLimiter := passwordChangeAttempts
	t.Cleanup(func() { configs.Env = previous; passwordChangeAttempts = previousLimiter })
	stored, err := bcrypt.GenerateFromPassword([]byte("Current!1"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	token, err := utils.GenerateAccessToken(7, 1)
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name, current, next       string
		updated, changed, limited bool
	}{
		{name: "missing current password", next: "NewPass!1"},
		{name: "wrong current password", current: "Wrong!111", next: "NewPass!1"},
		{name: "short new password", current: "Current!1", next: "short"},
		{name: "rate limited", current: "Current!1", next: "NewPass!1", limited: true},
		{name: "correct current password", current: "Current!1", next: "NewPass!1", updated: true, changed: true},
		{name: "profile only", updated: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			passwordChangeAttempts = utils.NewAttemptLimiter(1, time.Minute)
			if test.limited {
				passwordChangeAttempts.Reserve("7", time.Now())
			}
			repo := &passwordChangeAuthRepo{hash: string(stored)}
			user := &passwordChangeUserStub{}
			handler := NewNuboAuthHandler(&services.Service{
				Auth: services.NewNuboAuthService(&repositories.Repository{Auth: repo, User: passwordChangeNameRepo{}}),
				User: user,
			})
			app := fiber.New()
			app.Patch("/update", handler.UpdateMyInfoHandler)
			form := url.Values{"name": {"member"}, "password": {test.next}, "currentPassword": {test.current}}
			request := httptest.NewRequest("PATCH", "/update", strings.NewReader(form.Encode()))
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			request.Header.Set(models.AUTH_KEY, "Bearer "+token)
			response, err := app.Test(request)
			if err != nil {
				t.Fatal(err)
			}
			if user.updated != test.updated || (repo.changed != "") != test.changed {
				t.Fatalf("updated=%v changed=%v", user.updated, repo.changed != "")
			}
			// 변경에 성공하면 이전 세션을 끊고 현재 브라우저에 새 토큰을 준다.
			if (repo.refresh != "") != test.changed || repo.cleared != test.changed || (len(response.Cookies()) == 2) != test.changed {
				t.Fatalf("session rotation mismatch: cookies=%d", len(response.Cookies()))
			}
			if test.changed && bcrypt.CompareHashAndPassword([]byte(repo.changed), []byte(test.next)) != nil {
				t.Fatal("stored hash does not match the new password")
			}
		})
	}
}
