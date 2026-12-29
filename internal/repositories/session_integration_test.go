package repositories

import (
	"fmt"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

func TestSessionsPerDeviceMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	previous := configs.Env.JWTSecretKey
	configs.Env.JWTSecretKey = "test-secret"
	t.Cleanup(func() { configs.Env.JWTSecretKey = previous })
	repo := NewNuboAuthRepository(db)
	user := testdb.User(t, db, prefix, "member", 1, 1)
	other := testdb.User(t, db, prefix, "other", 1, 1)

	signin := func(user uint, device string) (string, string, string) {
		t.Helper()
		session := utils.NewSessionId()
		access, refresh, err := utils.GenerateTokenPair(user, session, 2, 30)
		if err != nil {
			t.Fatal(err)
		}
		repo.SaveRefreshToken(user, refresh, device)
		return session, access, refresh
	}
	phone, phoneAccess, phoneRefresh := signin(user, "Chrome · Android")
	desk, deskAccess, deskRefresh := signin(user, "Edge · Windows")
	_, otherAccess, otherRefresh := signin(other, "Safari · Mac")
	// 두 번째 기기에서 로그인해도 첫 기기의 로그인이 이어진다.
	if !repo.CheckRefreshToken(user, phoneRefresh) || !repo.CheckRefreshToken(user, deskRefresh) {
		t.Fatal("a second sign-in ended the first one")
	}
	// 갱신해도 같은 로그인이고, 한 번 쓴 토큰은 다시 쓸 수 없다.
	_, next, _ := utils.GenerateTokenPair(user, phone, 2, 30)
	if !repo.RotateRefreshToken(user, phoneRefresh, next) || repo.RotateRefreshToken(user, phoneRefresh, next) {
		t.Fatal("rotation must work exactly once")
	}
	// 로그인 이름이 없던 때의 기록도 갱신하면 이름이 생긴다.
	testdb.Exec(t, db, prefix, "INSERT INTO {p}user_token (user_uid, refresh, timestamp) VALUES (?, ?, ?)", user, utils.GetHashedString("legacy"), time.Now().UnixMilli())
	old := utils.NewSessionId()
	_, renewed, _ := utils.GenerateTokenPair(user, old, 2, 30)
	if !repo.RotateRefreshToken(user, "legacy", renewed) {
		t.Fatal("a sign-in made before this version stopped working")
	}
	sessions, err := repo.FindSessions(user)
	if err != nil || len(sessions) != 3 {
		t.Fatalf("sessions = %+v, %v", sessions, err)
	}

	// 남의 로그인은 끝낼 수 없다.
	if err := repo.RemoveSession(other, desk); err != nil || utils.ExtractUserUid("Bearer "+deskAccess) != int(user) {
		t.Fatalf("another member ended a session: %v", err)
	}
	if err := repo.RemoveSession(user, desk); err != nil {
		t.Fatal(err)
	}
	if repo.CheckRefreshToken(user, deskRefresh) || utils.ExtractUserUid("Bearer "+deskAccess) > 0 {
		t.Fatal("the removed device still works")
	}
	if utils.ExtractUserUid("Bearer "+phoneAccess) != int(user) {
		t.Fatal("the other device was signed out too")
	}

	for i := range models.MaxUserSessions + 3 {
		signin(user, fmt.Sprint("device ", i))
		time.Sleep(2 * time.Millisecond)
	}
	if sessions, _ = repo.FindSessions(user); len(sessions) != models.MaxUserSessions || sessions[0].Device != "device 12" {
		t.Fatalf("kept %d sessions, latest %q", len(sessions), sessions[0].Device)
	}
	repo.ClearRefreshToken(user)
	if sessions, _ = repo.FindSessions(user); len(sessions) != 0 || utils.ExtractUserUid("Bearer "+phoneAccess) > 0 {
		t.Fatal("clearing did not end every session")
	}
	if !repo.CheckRefreshToken(other, otherRefresh) || utils.ExtractUserUid("Bearer "+otherAccess) != int(other) {
		t.Fatal("another member was signed out")
	}
}

func TestDeviceName(t *testing.T) {
	for agent, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 Edg/140.0": "Edge · Windows",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/604.1": "Safari · iPhone",
		"Mozilla/5.0 (Linux; Android 15; SM-S931N) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537.36":        "Chrome · Android",
		"okhttp/4.12.0": "App · Android",
		"curl/8":        "",
	} {
		if got := utils.DeviceName(agent); got != want {
			t.Errorf("DeviceName(%q) = %q, want %q", agent, got, want)
		}
	}
}
