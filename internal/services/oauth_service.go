package services

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type OAuthService interface {
	SaveProfileImage(userUid uint, profile string)
	RegisterOAuthUser(id string, name string, profile string) uint
	GenerateTokens(userUid uint) (string, string)
	SaveRefreshToken(userUid uint, token string, device string)
	GetUserUid(id string) uint
	GetUserInfo(userUid uint) models.MyInfoResult
	IssueAppleNonce(purpose string, userUid uint) (string, error)
	ConsumeAppleNonce(purpose string, userUid uint, nonce string) (bool, error)
	FindAppleUser(subject string) (uint, bool, error)
	AppleLinked(userUid uint) (bool, error)
	TouchAppleIdentity(subject string) error
	LinkAppleIdentity(userUid uint, identity models.AppleIdentity) error
	RegisterAppleUser(identity models.AppleIdentity, name string) (uint, error)
	FindNaverUser(subject string) (uint, bool, error)
	NaverLinked(userUid uint) (bool, error)
	IssueNaverLinkState(userUid uint) (string, error)
	ConsumeNaverLinkState(state string) (uint, bool, error)
	LinkNaverIdentity(userUid uint, subject string, email string) error
	UnlinkNaver(userUid uint) error
	RegisterNaverUser(subject string, email string, name string, profile string) (uint, error)
}

type NuboOAuthService struct {
	repos *repositories.Repository
}

// 리포지토리 묶음 주입받기
func NewNuboOAuthService(repos *repositories.Repository) *NuboOAuthService {
	return &NuboOAuthService{repos: repos}
}

// OAuth 계정에 프로필 이미지가 있다면 가져와 저장하기
func (s *NuboOAuthService) SaveProfileImage(userUid uint, profile string) {
	dirPath, err := utils.MakeSavePath(models.UPLOAD_PROFILE)
	if err != nil {
		return
	}
	newSavePath := fmt.Sprintf("%s/%s.webp", dirPath, uuid.New().String())
	if err := utils.DownloadImage(profile, newSavePath, configs.SIZE_PROFILE.Number()); err != nil {
		return
	}
	publicPath, err := utils.PublicUploadPath(newSavePath)
	if err != nil {
		_ = os.Remove(newSavePath)
		return
	}
	if err := s.repos.User.UpdateUserProfile(userUid, publicPath); err != nil {
		_ = os.Remove(newSavePath)
	}
}

// OAuth 로그인 시 미가입 상태이면 바로 등록해주기 (프로필도 있으면 함께)
func (s *NuboOAuthService) RegisterOAuthUser(id string, name string, profile string) uint {
	pw := uuid.NewString()
	pw = utils.GetHashedString(pw)
	userUid := s.repos.User.InsertNewUser(id, pw, name)
	if userUid > 0 && profile != "" {
		s.SaveProfileImage(userUid, profile)
	}
	return userUid
}

// OAuth 로그인 후 액세스, 리프레시 토큰 생성해주기
func (s *NuboOAuthService) GenerateTokens(userUid uint) (string, string) {
	accessHours, err := strconv.ParseInt(configs.Env.JWTAccessHours, 10, 32)
	if err != nil {
		accessHours = 24
	}
	refreshDays, err := strconv.ParseInt(configs.Env.JWTRefreshDays, 10, 32)
	if err != nil {
		refreshDays = 30
	}

	auth, refresh, _ := utils.GenerateTokenPair(userUid, utils.NewSessionId(), int(accessHours), int(refreshDays))
	return auth, refresh
}

// 리프레시 토큰을 DB에 저장해주기
func (s *NuboOAuthService) SaveRefreshToken(userUid uint, token string, device string) {
	s.repos.Auth.SaveRefreshToken(userUid, token, device)
	s.repos.Auth.UpdateUserSignin(userUid)
}

// 회원 아이디(이메일)에 해당하는 고유 번호 반환
func (s *NuboOAuthService) GetUserUid(id string) uint {
	return s.repos.Auth.FindUserUidById(id)
}

// 회원 정보 가져오기
func (s *NuboOAuthService) GetUserInfo(userUid uint) models.MyInfoResult {
	return s.repos.Auth.FindMyInfoByUid(userUid)
}

const appleOAuthProvider = "apple"
const appleNonceLifetime = 5 * time.Minute

func (s *NuboOAuthService) IssueAppleNonce(purpose string, userUid uint) (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	nonce := base64.RawURLEncoding.EncodeToString(random)
	expires := time.Now().Add(appleNonceLifetime).UnixMilli()
	if err := s.repos.OAuthIdentity.SaveNonce(appleOAuthProvider, purpose, userUid, utils.GetHashedString(nonce), expires); err != nil {
		return "", err
	}
	return nonce, nil
}

func (s *NuboOAuthService) ConsumeAppleNonce(purpose string, userUid uint, nonce string) (bool, error) {
	return s.repos.OAuthIdentity.ConsumeNonce(
		appleOAuthProvider, purpose, userUid, utils.GetHashedString(nonce), time.Now().UnixMilli(),
	)
}

func (s *NuboOAuthService) FindAppleUser(subject string) (uint, bool, error) {
	userUid, err := s.repos.OAuthIdentity.FindUser(appleOAuthProvider, subject)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	return userUid, err == nil, err
}

func (s *NuboOAuthService) AppleLinked(userUid uint) (bool, error) {
	return s.repos.OAuthIdentity.HasProvider(userUid, appleOAuthProvider)
}

func (s *NuboOAuthService) TouchAppleIdentity(subject string) error {
	return s.repos.OAuthIdentity.Touch(appleOAuthProvider, subject, time.Now().UnixMilli())
}

func (s *NuboOAuthService) LinkAppleIdentity(userUid uint, identity models.AppleIdentity) error {
	return s.repos.OAuthIdentity.Link(
		userUid, appleOAuthProvider, identity.Subject, identity.Email, time.Now().UnixMilli(),
	)
}

func (s *NuboOAuthService) RegisterAppleUser(identity models.AppleIdentity, name string) (uint, error) {
	return s.repos.OAuthIdentity.CreateUserAndLink(
		appleOAuthProvider, identity.Subject, identity.Email, uuid.NewString(), name, time.Now().UnixMilli(),
	)
}
