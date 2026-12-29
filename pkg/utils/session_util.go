package utils

import (
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/sirini/goapi/internal/configs"
)

// 로그인 하나(기기 하나)를 가리키는 이름. 토큰을 갱신해도 그대로이므로 어느 기기의 요청인지 알 수 있다.
func NewSessionId() string { return strings.ReplaceAll(uuid.NewString(), "-", "") }

// GenerateTokenPair는 같은 로그인에 속한 액세스 토큰과 리프레시 토큰을 만든다.
func GenerateTokenPair(userUid uint, session string, accessHours int, refreshDays int) (string, string, error) {
	sign := func(claims jwt.MapClaims) (string, error) {
		return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(configs.Env.JWTSecretKey))
	}
	now := time.Now()
	access, err := sign(jwt.MapClaims{"uid": userUid, "sid": session, "exp": now.Add(time.Hour * time.Duration(accessHours)).Unix()})
	if err != nil {
		return "", "", err
	}
	refresh, err := sign(jwt.MapClaims{"uid": userUid, "sid": session, "exp": now.AddDate(0, 0, refreshDays).Unix(), "jti": uuid.NewString()})
	return access, refresh, err
}

// ExtractSession은 토큰이 속한 로그인을 돌려준다. 이 값이 없던 때 만든 토큰이면 비어 있다. "Bearer "가 붙어 있어도 된다.
func ExtractSession(tokenString string) string {
	token, err := ValidateJWT(strings.TrimPrefix(tokenString, "Bearer "))
	if err != nil {
		return ""
	}
	claims, _ := token.Claims.(jwt.MapClaims)
	session, _ := claims["sid"].(string)
	return session
}

var endedSessions = struct {
	sync.RWMutex
	until map[string]time.Time
}{until: make(map[string]time.Time)}

// EndSessions는 이미 나간 액세스 토큰도 바로 쓰지 못하게 한다. 토큰이 저절로 끝나는 때까지만 기억한다.
func EndSessions(sessions ...string) {
	accessHours, _ := configs.GetJWTAccessRefresh()
	now := time.Now()
	endedSessions.Lock()
	defer endedSessions.Unlock()
	for session, until := range endedSessions.until {
		if until.Before(now) {
			delete(endedSessions.until, session)
		}
	}
	for _, session := range sessions {
		if session != "" {
			endedSessions.until[session] = now.Add(time.Hour * time.Duration(accessHours))
		}
	}
}

func sessionEnded(session string) bool {
	if session == "" {
		return false
	}
	endedSessions.RLock()
	defer endedSessions.RUnlock()
	_, ended := endedSessions.until[session]
	return ended
}

// DeviceName은 접속 프로그램 정보에서 회원이 알아볼 수 있는 기기 이름만 남긴다. 자세한 버전은 저장하지 않는다.
func DeviceName(userAgent string) string {
	find := func(names [][2]string) string {
		for _, name := range names {
			if strings.Contains(userAgent, name[0]) {
				return name[1]
			}
		}
		return ""
	}
	browser := find([][2]string{{"KAKAOTALK", "KakaoTalk"}, {"NAVER(", "NAVER"}, {"SamsungBrowser", "Samsung Internet"}, {"Whale/", "Whale"},
		{"Edg", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"}, {"CriOS/", "Chrome"}, {"Chrome/", "Chrome"},
		{"Safari/", "Safari"}, {"okhttp", "App"}, {"Dart/", "App"}, {"CFNetwork", "App"}})
	system := find([][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"okhttp", "Android"}, {"CFNetwork", "iPhone"},
		{"Windows", "Windows"}, {"Macintosh", "Mac"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"}})
	if browser == "" || system == "" {
		return browser + system
	}
	return browser + " · " + system
}
