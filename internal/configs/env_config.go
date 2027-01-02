package configs

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type CustomHeader struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type Config struct {
	TrustedProxyCIDRs   string
	SecurityLogDir      string
	SecurityLogDays     string
	SecurityLogMaskedIP string

	GoPort                   string
	GoHost                   string
	GoapiBase                string
	Domain                   string
	Title                    string
	Version                  string
	ProfileSize              string
	ContentInsertSize        string
	ThumbnailSize            string
	FullSize                 string
	FileSizeLimit            string
	UploadDir                string
	DBHost                   string
	DBUser                   string
	DBPass                   string
	DBName                   string
	Prefix                   string
	DBPort                   string
	DBSocket                 string
	DBMaxIdle                string
	DBMaxOpen                string
	AdminID                  string
	AdminPW                  string
	JWTSecretKey             string
	JWTAccessHours           string
	JWTRefreshDays           string
	ResendKey                string
	ResendFromEmail          string
	ResendFromName           string
	ResendReplyToEmail       string
	SignupMode               string
	OAuthGoogleID            string
	OAuthGoogleSecret        string
	OAuthGoogleAndroidID     string
	OAuthAppleClientIDs      string
	OAuthAppleTeamID         string
	OAuthAppleKeyID          string
	OAuthApplePrivateKey     string
	OAuthApplePrivateKeyFile string
	OAuthNaverID             string
	OAuthNaverSecret         string
	OAuthKakaoID             string
	OAuthKakaoSecret         string
	OpenaiKey                string
	OpenaiBaseURL            string
	OpenaiProvider           string
	OpenaiCustomHeaders      string
	OpenaiInsecureSkipVerify string
	FirebaseProjectID        string
	FirebaseCredentialsFile  string
	ImageDescription         ImageDescriptionEnv
	AiWriting                AiWritingEnv
}

type ImageDescriptionEnv struct {
	Enabled     string
	Model       string
	MaxPerPost  string
	Concurrency string
}

type AiWritingEnv struct {
	Enabled             string
	Model               string
	ReasoningEffort     string
	MonthlyBudgetUSD    string
	InputCostPer1MUSD   string
	OutputCostPer1MUSD  string
	DailyLimitPerUser   string
	PointCostOutline    string
	PointCostReview     string
	PointCostPolish     string
	PointCostDeal       string
	ReactionRewardPoint string
	ReactionDailyLimit  string
}

type AiWritingConfig struct {
	Enabled             bool
	Provider            string
	BaseURL             string
	Model               string
	ReasoningEffort     string
	CustomHeaders       []CustomHeader
	InsecureSkipVerify  bool
	MonthlyBudgetUSD    float64
	InputCostPer1MUSD   float64
	OutputCostPer1MUSD  float64
	DailyLimitPerUser   int
	PointCostOutline    int
	PointCostReview     int
	PointCostPolish     int
	PointCostDeal       int
	ReactionRewardPoint int
	ReactionDailyLimit  int
}

type ImageDescriptionConfig struct {
	Enabled       bool
	Model         string
	MaxPerPost    int
	MaxConcurrent int
}

const EnvironmentFileVariable = "NUBO_ENV_FILE"

// EnvironmentFilePath는 명시적인 런타임 설정 경로를 반환하며,
// 별도 지정이 없으면 기존 방식대로 작업 디렉터리의 .env를 사용한다.
func EnvironmentFilePath() string {
	if path := strings.TrimSpace(os.Getenv(EnvironmentFileVariable)); path != "" {
		return path
	}
	return ".env"
}

func GetImageDescriptionConfig() ImageDescriptionConfig {
	enabled, err := strconv.ParseBool(strings.TrimSpace(Env.ImageDescription.Enabled))
	if err != nil {
		enabled = false
	}

	model := strings.TrimSpace(Env.ImageDescription.Model)
	if model == "" {
		model = "gpt-6-luna"
	}

	return ImageDescriptionConfig{
		Enabled:       enabled && HasOpenAIProviderConfigured(Env.OpenaiBaseURL),
		Model:         model,
		MaxPerPost:    parseBoundedInt(Env.ImageDescription.MaxPerPost, 3, 0, 100),
		MaxConcurrent: parseBoundedInt(Env.ImageDescription.Concurrency, 1, 1, 10),
	}
}

// HasOpenAIProviderConfigured는 OpenAI API 키 또는 사내 OpenAI 호환 엔드포인트가 설정됐는지 확인한다.
func HasOpenAIProviderConfigured(baseURLOverride string) bool {
	if strings.TrimSpace(Env.OpenaiKey) != "" {
		return true
	}
	if strings.TrimSpace(baseURLOverride) != "" {
		return true
	}
	return strings.TrimSpace(Env.OpenaiBaseURL) != ""
}

// ParseOpenAICustomHeaders는 JSON 배열/객체 또는 "Key: Value" 형식 문자열을 헤더 목록으로 파싱한다.
func ParseOpenAICustomHeaders(raw string) []CustomHeader {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []CustomHeader{}
	}
	var list []CustomHeader
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &list); err == nil {
			return normalizeCustomHeaders(list)
		}
	}
	if strings.HasPrefix(trimmed, "{") {
		var mapped map[string]string
		if err := json.Unmarshal([]byte(trimmed), &mapped); err == nil {
			out := make([]CustomHeader, 0, len(mapped))
			for k, v := range mapped {
				out = append(out, CustomHeader{Key: k, Value: v})
			}
			return normalizeCustomHeaders(out)
		}
	}
	parts := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ';'
	})
	out := make([]CustomHeader, 0, len(parts))
	for _, part := range parts {
		idx := strings.Index(part, ":")
		if idx <= 0 {
			continue
		}
		out = append(out, CustomHeader{
			Key:   strings.TrimSpace(part[:idx]),
			Value: strings.TrimSpace(part[idx+1:]),
		})
	}
	return normalizeCustomHeaders(out)
}

func normalizeCustomHeaders(in []CustomHeader) []CustomHeader {
	out := make([]CustomHeader, 0, len(in))
	for _, h := range in {
		k := strings.TrimSpace(h.Key)
		v := strings.TrimSpace(h.Value)
		if k == "" {
			continue
		}
		out = append(out, CustomHeader{Key: k, Value: v})
	}
	return out
}

func GetOpenAIInsecureSkipVerify() bool {
	parsed, err := strconv.ParseBool(strings.TrimSpace(Env.OpenaiInsecureSkipVerify))
	if err != nil {
		return false
	}
	return parsed
}

// GetAiWritingDefaultConfig는 환경 변수 기준 AI 글쓰기 어시스턴트 기본 정책을 반환한다.
func GetAiWritingDefaultConfig() AiWritingConfig {
	enabled, err := strconv.ParseBool(strings.TrimSpace(Env.AiWriting.Enabled))
	if err != nil {
		enabled = false
	}
	model := strings.TrimSpace(Env.AiWriting.Model)
	if model == "" {
		model = "gpt-6-luna"
	}
	provider := strings.ToLower(strings.TrimSpace(Env.OpenaiProvider))
	if provider == "" {
		if strings.TrimSpace(Env.OpenaiBaseURL) != "" {
			provider = "custom"
		} else {
			provider = "openai"
		}
	}
	return AiWritingConfig{
		Enabled:             enabled,
		Provider:            provider,
		BaseURL:             strings.TrimSpace(Env.OpenaiBaseURL),
		Model:               model,
		ReasoningEffort:     strings.ToLower(strings.TrimSpace(Env.AiWriting.ReasoningEffort)),
		CustomHeaders:       ParseOpenAICustomHeaders(Env.OpenaiCustomHeaders),
		InsecureSkipVerify:  GetOpenAIInsecureSkipVerify(),
		MonthlyBudgetUSD:    parseNonNegativeFloat(Env.AiWriting.MonthlyBudgetUSD, 0),
		InputCostPer1MUSD:   parseNonNegativeFloat(Env.AiWriting.InputCostPer1MUSD, 0.10),
		OutputCostPer1MUSD:  parseNonNegativeFloat(Env.AiWriting.OutputCostPer1MUSD, 0.50),
		DailyLimitPerUser:   parseBoundedInt(Env.AiWriting.DailyLimitPerUser, 20, 0, 1000),
		PointCostOutline:    parseBoundedInt(Env.AiWriting.PointCostOutline, 10, 0, 10000),
		PointCostReview:     parseBoundedInt(Env.AiWriting.PointCostReview, 15, 0, 10000),
		PointCostPolish:     parseBoundedInt(Env.AiWriting.PointCostPolish, 10, 0, 10000),
		PointCostDeal:       parseBoundedInt(Env.AiWriting.PointCostDeal, 15, 0, 10000),
		ReactionRewardPoint: parseBoundedInt(Env.AiWriting.ReactionRewardPoint, 2, 0, 1000),
		ReactionDailyLimit:  parseBoundedInt(Env.AiWriting.ReactionDailyLimit, 10, 0, 1000),
	}
}

func parseNonNegativeFloat(value string, fallback float64) float64 {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func parseBoundedInt(value string, fallback, minimum, maximum int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || parsed < minimum || parsed > maximum {
		return fallback
	}
	return parsed
}

func GetSignupMode() string {
	mode := strings.ToLower(strings.TrimSpace(Env.SignupMode))
	switch mode {
	case "invite_only", "disabled":
		return mode
	default:
		return "verified_email"
	}
}

// 환경변수, 설정 파일, 기본값 순서로 설정값을 반환한다.
func getConfigValue(fileValues map[string]string, key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	if value, exists := fileValues[key]; exists {
		return value
	}
	return defaultValue
}

// 설정 저장한 변수
var Env Config

// 명시한 환경 파일 또는 기본 .env 파일에서 설정 내용을 불러온다.
func LoadConfig() error {
	path := EnvironmentFilePath()
	fileValues, err := godotenv.Read(path)
	if err != nil {
		return fmt.Errorf("load environment file %q: %w", path, err)
	}
	getEnv := func(key, defaultValue string) string {
		return getConfigValue(fileValues, key, defaultValue)
	}
	// 클라이언트 ID와 짝을 맞춰 OAUTH_*_CLIENT_SECRET으로 적는 일이 잦아, 그 이름도 받아들인다.
	oauthSecret := func(provider string) string {
		if value := strings.TrimSpace(getEnv("OAUTH_"+provider+"_SECRET", "")); value != "" {
			return value
		}
		return strings.TrimSpace(getEnv("OAUTH_"+provider+"_CLIENT_SECRET", ""))
	}

	Env = Config{
		TrustedProxyCIDRs:        getEnv("NUBO_TRUSTED_PROXY_CIDRS", ""),
		SecurityLogDir:           getEnv("NUBO_SECURITY_LOG_DIR", "./security-logs"),
		SecurityLogDays:          getEnv("NUBO_SECURITY_LOG_DAYS", "7"),
		SecurityLogMaskedIP:      getEnv("NUBO_SECURITY_LOG_MASKED_IP", "true"),
		Version:                  getEnv("GOAPI_VERSION", "2.11.0"),
		GoapiBase:                getEnv("GOAPI_BASE", "goapi"),
		GoHost:                   getEnv("GOAPI_HOST", "0.0.0.0"),
		GoPort:                   getEnv("GOAPI_PORT", "3006"),
		Domain:                   getEnv("GOAPI_DOMAIN", "http://localhost"),
		Title:                    getEnv("GOAPI_TITLE", "NUBO"),
		ProfileSize:              getEnv("GOAPI_PROFILE_SIZE", "256"),
		ContentInsertSize:        getEnv("GOAPI_CONTENT_INSERT_SIZE", "2048"),
		ThumbnailSize:            getEnv("GOAPI_THUMBNAIL_SIZE", "512"),
		FullSize:                 getEnv("GOAPI_FULL_SIZE", "2400"),
		FileSizeLimit:            getEnv("GOAPI_FILE_SIZE_LIMIT", "104857600"),
		UploadDir:                getEnv("NUBO_UPLOAD_DIR", "./upload"),
		DBHost:                   getEnv("DB_HOST", "localhost"),
		DBUser:                   getEnv("DB_USER", ""),
		DBPass:                   getEnv("DB_PASS", ""),
		DBName:                   getEnv("DB_NAME", "nubo"),
		Prefix:                   getEnv("DB_TABLE_PREFIX", "nubo_"),
		DBPort:                   getEnv("DB_PORT", "3306"),
		DBSocket:                 getEnv("DB_UNIX_SOCKET", ""),
		DBMaxIdle:                getEnv("DB_MAX_IDLE", "25"),
		DBMaxOpen:                getEnv("DB_MAX_OPEN", "50"),
		AdminID:                  getEnv("ADMIN_ID", ""),
		AdminPW:                  getEnv("ADMIN_PW", ""),
		JWTSecretKey:             getEnv("JWT_SECRET_KEY", ""),
		JWTAccessHours:           getEnv("JWT_ACCESS_HOURS", "2"),
		JWTRefreshDays:           getEnv("JWT_REFRESH_DAYS", "30"),
		ResendKey:                getEnv("RESEND_API_KEY", ""),
		ResendFromEmail:          getEnv("RESEND_FROM_EMAIL", ""),
		ResendFromName:           getEnv("RESEND_FROM_NAME", ""),
		ResendReplyToEmail:       getEnv("RESEND_REPLY_TO_EMAIL", ""),
		SignupMode:               getEnv("SIGNUP_MODE", "verified_email"),
		OAuthGoogleID:            getEnv("OAUTH_GOOGLE_CLIENT_ID", ""),
		OAuthGoogleSecret:        oauthSecret("GOOGLE"),
		OAuthGoogleAndroidID:     getEnv("OAUTH_GOOGLE_ANDROID_CLIENT_ID", ""),
		OAuthAppleClientIDs:      getEnv("OAUTH_APPLE_CLIENT_IDS", ""),
		OAuthAppleTeamID:         getEnv("OAUTH_APPLE_TEAM_ID", ""),
		OAuthAppleKeyID:          getEnv("OAUTH_APPLE_KEY_ID", ""),
		OAuthApplePrivateKey:     getEnv("OAUTH_APPLE_PRIVATE_KEY", ""),
		OAuthApplePrivateKeyFile: getEnv("OAUTH_APPLE_PRIVATE_KEY_FILE", ""),
		OAuthNaverID:             getEnv("OAUTH_NAVER_CLIENT_ID", ""),
		OAuthNaverSecret:         oauthSecret("NAVER"),
		OAuthKakaoID:             getEnv("OAUTH_KAKAO_CLIENT_ID", ""),
		OAuthKakaoSecret:         oauthSecret("KAKAO"),
		OpenaiKey:                getEnv("OPENAI_API_KEY", ""),
		OpenaiBaseURL:            getEnv("OPENAI_BASE_URL", ""),
		OpenaiProvider:           getEnv("OPENAI_PROVIDER", ""),
		OpenaiCustomHeaders:      getEnv("OPENAI_CUSTOM_HEADERS", ""),
		OpenaiInsecureSkipVerify: getEnv("OPENAI_INSECURE_SKIP_VERIFY", "false"),
		FirebaseProjectID:        getEnv("FIREBASE_PROJECT_ID", ""),
		FirebaseCredentialsFile:  getEnv("FIREBASE_CREDENTIALS_FILE", ""),
		ImageDescription: ImageDescriptionEnv{
			Enabled:     getEnv("OPENAI_IMAGE_DESCRIPTION_ENABLED", "false"),
			Model:       getEnv("OPENAI_IMAGE_DESCRIPTION_MODEL", "gpt-6-luna"),
			MaxPerPost:  getEnv("OPENAI_IMAGE_DESCRIPTION_MAX_PER_POST", "3"),
			Concurrency: getEnv("OPENAI_IMAGE_DESCRIPTION_CONCURRENCY", "1"),
		},
		AiWriting: AiWritingEnv{
			Enabled:             getEnv("AI_WRITING_ENABLED", "false"),
			Model:               getEnv("AI_WRITING_MODEL", "gpt-6-luna"),
			ReasoningEffort:     getEnv("AI_REASONING_EFFORT", ""),
			MonthlyBudgetUSD:    getEnv("AI_MONTHLY_BUDGET_USD", "0"),
			InputCostPer1MUSD:   getEnv("AI_INPUT_COST_PER_1M_USD", "0.10"),
			OutputCostPer1MUSD:  getEnv("AI_OUTPUT_COST_PER_1M_USD", "0.50"),
			DailyLimitPerUser:   getEnv("AI_DAILY_LIMIT_PER_USER", "20"),
			PointCostOutline:    getEnv("AI_POINT_COST_OUTLINE", "10"),
			PointCostReview:     getEnv("AI_POINT_COST_REVIEW", "15"),
			PointCostPolish:     getEnv("AI_POINT_COST_POLISH", "10"),
			PointCostDeal:       getEnv("AI_POINT_COST_DEAL", "15"),
			ReactionRewardPoint: getEnv("AI_REACTION_REWARD_POINT", "2"),
			ReactionDailyLimit:  getEnv("AI_REACTION_DAILY_LIMIT", "10"),
		},
	}
	for _, missing := range MissingOAuthSecrets() {
		log.Printf("⚠️ %s login is turned on but its secret is empty: set %s", missing[0], missing[1])
	}
	return nil
}

// 클라이언트 ID만 있고 비밀 값이 빈 소셜 로그인. 단추는 보이지만 로그인은 끝나지 않는다.
func MissingOAuthSecrets() [][2]string {
	missing := [][2]string{}
	for _, item := range [][3]string{
		{"google", Env.OAuthGoogleID, Env.OAuthGoogleSecret},
		{"naver", Env.OAuthNaverID, Env.OAuthNaverSecret},
		{"kakao", Env.OAuthKakaoID, Env.OAuthKakaoSecret},
	} {
		if strings.TrimSpace(item[1]) != "" && strings.TrimSpace(item[2]) == "" {
			missing = append(missing, [2]string{item[0], "OAUTH_" + strings.ToUpper(item[0]) + "_SECRET"})
		}
	}
	return missing
}

// GetGoogleAndroidClientID는 기존 환경 변수 이름을 유지하며 모바일 ID 토큰의 audience를 반환한다.
// 전용 설정이 없는 기존 배포에서는 웹 OAuth client ID를 그대로 사용한다.
func GetGoogleAndroidClientID() string {
	if clientID := strings.TrimSpace(Env.OAuthGoogleAndroidID); clientID != "" {
		return clientID
	}
	return strings.TrimSpace(Env.OAuthGoogleID)
}

// GetAppleClientIDs는 쉼표로 구분한 iOS bundle ID를 중복 없이 반환한다.
func GetAppleClientIDs() []string {
	seen := make(map[string]struct{})
	result := make([]string, 0)
	for _, value := range strings.Split(Env.OAuthAppleClientIDs, ",") {
		clientID := strings.TrimSpace(value)
		if clientID == "" {
			continue
		}
		if _, exists := seen[clientID]; exists {
			continue
		}
		seen[clientID] = struct{}{}
		result = append(result, clientID)
	}
	return result
}

// 숫자 형태로 반환이 필요한 항목 정의
type ImageSize uint8

const (
	SIZE_PROFILE ImageSize = iota
	SIZE_CONTENT_INSERT
	SIZE_THUMBNAIL
	SIZE_FULL
	SIZE_FILE
)

// 사이즈 반환하기
func (s ImageSize) Number() uint {
	var target string
	var defaultValue uint

	switch s {
	case SIZE_CONTENT_INSERT:
		target = Env.ContentInsertSize
		defaultValue = 2048
	case SIZE_THUMBNAIL:
		target = Env.ThumbnailSize
		defaultValue = 512
	case SIZE_FULL:
		target = Env.FullSize
		defaultValue = 2400
	case SIZE_FILE:
		target = Env.FileSizeLimit
		defaultValue = 104857600
	default:
		target = Env.ProfileSize
		defaultValue = 256
	}

	size, err := strconv.ParseUint(target, 10, 32)
	if err != nil {
		return defaultValue
	}
	return uint(size)
}

// HTTP 요청 크기 제한값 가져오기
func GetFileSizeLimit() int {
	size, err := strconv.ParseInt(Env.FileSizeLimit, 10, 32)
	if err != nil {
		return 10485760 /* 10MB */
	}
	return int(size)
}

// JWT 유효 기간 (access: hours, refresh: days) 반환
func GetJWTAccessRefresh() (int, int) {
	access := 2
	if accessHours, err := strconv.ParseInt(Env.JWTAccessHours, 10, 32); err == nil {
		access = int(accessHours)
	}
	refresh := 30
	if refreshDays, err := strconv.ParseInt(Env.JWTRefreshDays, 10, 32); err == nil {
		refresh = int(refreshDays)
	}
	return access, refresh
}
