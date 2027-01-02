package services

import (
	"slices"
	"testing"

	"github.com/sirini/goapi/internal/configs"
)

func TestOAuthProvidersListsOnlyConfiguredOnes(t *testing.T) {
	previous := configs.Env
	t.Cleanup(func() { configs.Env = previous })
	configs.Env.OAuthGoogleID, configs.Env.OAuthGoogleSecret = "id", "secret"
	configs.Env.OAuthNaverID, configs.Env.OAuthNaverSecret = "id", ""
	configs.Env.OAuthKakaoID, configs.Env.OAuthKakaoSecret = "", ""
	if got := oauthProviders(); !slices.Equal(got, []string{"google"}) {
		t.Fatalf("providers = %v", got)
	}
}
