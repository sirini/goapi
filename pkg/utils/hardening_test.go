package utils

import (
	"testing"
	"time"

	"github.com/sirini/goapi/internal/configs"
)

func TestRefreshTokenCannotReplaceAccessToken(t *testing.T) {
	old := configs.Env.JWTSecretKey
	t.Cleanup(func() { configs.Env.JWTSecretKey = old })
	configs.Env.JWTSecretKey = "test-secret"

	access, _ := GenerateAccessToken(7, 1)
	refresh, _ := GenerateRefreshToken(7, 30)
	if got := ExtractUserUid("Bearer " + access); got != 7 {
		t.Fatalf("access token uid = %d", got)
	}
	if got := ExtractUserUid("Bearer " + refresh); got > 0 {
		t.Fatalf("refresh token was accepted as an access token for user %d", got)
	}
	if got := ExtractUserUidFrom(refresh); got != 7 {
		t.Fatalf("refresh endpoint uid = %d", got)
	}
}

func TestEmptyJWTSecretRejectsEveryToken(t *testing.T) {
	old := configs.Env.JWTSecretKey
	t.Cleanup(func() { configs.Env.JWTSecretKey = old })
	configs.Env.JWTSecretKey = ""
	forged, _ := GenerateAccessToken(1, 1)
	if got := ExtractUserUid("Bearer " + forged); got > 0 {
		t.Fatal("token signed with an empty key was accepted")
	}
}

func TestAttemptLimiter(t *testing.T) {
	limiter := NewAttemptLimiter(2, time.Minute)
	now := time.Now()
	if !limiter.Reserve("a", now) || !limiter.Reserve("a", now) || limiter.Reserve("a", now) {
		t.Fatal("limit was not enforced")
	}
	if !limiter.Reserve("b", now) {
		t.Fatal("another key was locked")
	}
	if !limiter.Reserve("a", now.Add(time.Minute)) {
		t.Fatal("limit did not expire")
	}
	limiter.Reserve("a", now.Add(time.Minute))
	limiter.Reset("a")
	if !limiter.Reserve("a", now.Add(time.Minute)) {
		t.Fatal("reset did not clear the record")
	}
}

func TestStoredExtensionNeutralizesActiveContent(t *testing.T) {
	cases := map[string]string{
		"photo.JPG": ".jpg", "report.hwp": ".hwp", "a.zip": ".zip",
		"x.html": ".bin", "x.SVG": ".bin", "x.php": ".bin", "x.xhtml": ".bin", "x.js": ".bin", "noext": ".bin",
	}
	for name, want := range cases {
		if got := storedExtension(name); got != want {
			t.Errorf("storedExtension(%q) = %q, want %q", name, got, want)
		}
	}
}
