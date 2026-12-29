package utils

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
	"golang.org/x/oauth2"
)

// 구조체를 JSON 형식의 문자열로 변환
func ConvJsonString(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	encoded := base64.URLEncoding.EncodeToString(data)
	return encoded, nil
}

// 주어진 문자열을 sha256 알고리즘으로 변환
func GetHashedString(input string) string {
	hash := sha256.New()
	hash.Write([]byte(input))
	hashBytes := hash.Sum(nil)
	return hex.EncodeToString(hashBytes)
}

// 액세스 토큰 생성하기 (유효시간 기입 필요)
func GenerateAccessToken(userUid uint, hours int) (string, error) {
	auth := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"uid": userUid,
		"exp": time.Now().Add(time.Hour * time.Duration(hours)).Unix(),
	})
	return auth.SignedString([]byte(configs.Env.JWTSecretKey))
}

// 리프레시 토큰 생성하기 (유효일자 기입 필요)
func GenerateRefreshToken(userUid uint, days int) (string, error) {
	refresh := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"uid": userUid,
		"exp": time.Now().AddDate(0, 0, days).Unix(),
		"jti": uuid.NewString(),
	})
	return refresh.SignedString([]byte(configs.Env.JWTSecretKey))
}

// 헤더로 넘어온 Authorization 문자열 추출해서 사용자 고유 번호 반환
func ExtractUserUid(tokenString string) int {
	if tokenString == "" {
		return models.JWT_EMPTY_TOKEN
	}
	parts := strings.Split(tokenString, " ")
	if len(parts) != 2 || parts[0] != "Bearer" {
		return models.JWT_NOT_BEARER
	}
	token, err := ValidateJWT(parts[1])
	if err != nil {
		return models.JWT_INVALID_TOKEN
	}
	// 리프레시 토큰은 갱신 API에서만 쓸 수 있고 액세스 토큰을 대신할 수 없다.
	if claims, ok := token.Claims.(jwt.MapClaims); ok {
		if _, isRefresh := claims["jti"]; isRefresh {
			return models.JWT_INVALID_TOKEN
		}
		if session, _ := claims["sid"].(string); sessionEnded(session) {
			return models.JWT_INVALID_TOKEN
		}
	}
	return userUidFromToken(token)
}

// 쿠키로 넘겨받은 (리프레시) 토큰에서 User Uid 추출하기
func ExtractUserUidFrom(tokenString string) int {
	token, err := ValidateJWT(tokenString)
	if err != nil {
		return models.JWT_INVALID_TOKEN
	}
	return userUidFromToken(token)
}

func userUidFromToken(token *jwt.Token) int {
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return models.JWT_NO_CLAIMS
	}
	uidFloat, ok := claims["uid"].(float64)
	if !ok {
		return models.JWT_NO_UID
	}
	return int(uidFloat)
}

var emailValidationPattern = regexp.MustCompile(`^(?i)[a-z0-9._%+\-]+@[a-z0-9\-]+(\.[a-z0-9\-]+)*\.[a-z]{2,}$`)

// 아이디가 이메일 형식에 부합하는지 확인
func IsValidEmail(email string) bool {
	return emailValidationPattern.MatchString(email)
}

func IsValidSignupPassword(password string) bool {
	if utf8.RuneCountInString(password) < 8 {
		return false
	}
	var letter, digit, special bool
	for _, value := range password {
		if unicode.IsSpace(value) {
			return false
		}
		switch {
		case unicode.IsLetter(value):
			letter = true
		case unicode.IsDigit(value):
			digit = true
		default:
			special = true
		}
	}
	return letter && digit && special
}

// 쿠키에 저장
func SaveCookie(c fiber.Ctx, name string, value string, hours int) {
	isSecure := false
	if strings.HasPrefix(configs.Env.Domain, "https://") {
		isSecure = true
	}

	c.Cookie(&fiber.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   hours * 60 * 60,
		HTTPOnly: true,
		SameSite: fiber.CookieSameSiteLaxMode,
		Secure:   isSecure,
	})
}

// JWT 토큰 검증
func ValidateJWT(tokenStr string) (*jwt.Token, error) {
	// 비밀키가 비어 있으면 누구나 관리자 토큰을 만들 수 있으므로 모두 거부한다.
	if configs.Env.JWTSecretKey == "" {
		return nil, fmt.Errorf("jwt secret is not configured")
	}
	token, err := jwt.Parse(tokenStr, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(configs.Env.JWTSecretKey), nil
	})
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}
	return token, nil
}

// 상태 검사 및 토큰 교환 후 토큰 반환
func OAuth2ExchangeToken(c fiber.Ctx, cfg oauth2.Config) (*oauth2.Token, error) {
	cookie := c.Cookies(models.OAUTH_STATE)
	if !OAuthStateMatches(cookie, c.FormValue("state")) {
		c.Redirect().To(configs.Env.Domain)
		return nil, fmt.Errorf("empty oauth state from cookie")
	}
	c.ClearCookie(models.OAUTH_STATE)

	code := c.FormValue("code")
	token, err := cfg.Exchange(context.Background(), code)
	if err != nil {
		c.Redirect().To(configs.Env.Domain)
		return nil, err
	}
	return token, nil
}

func OAuthStateMatches(cookie string, state string) bool {
	return cookie != "" && state != "" && cookie == state
}
