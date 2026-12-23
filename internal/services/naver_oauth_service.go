package services

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirini/goapi/pkg/utils"
)

const naverOAuthProvider = "naver"
const naverLinkPurpose = "link"
const naverLinkStatePrefix = "link."
const naverLinkLifetime = 10 * time.Minute

// IsNaverLinkState는 로그인용 state와 계정 연결용 state를 구분한다.
func IsNaverLinkState(state string) bool {
	return strings.HasPrefix(state, naverLinkStatePrefix)
}

// FindNaverUser는 네이버 고유 ID에 연결된 회원을 찾는다. 이메일은 바뀔 수 있어 쓰지 않는다.
func (s *NuboOAuthService) FindNaverUser(subject string) (uint, bool, error) {
	userUid, err := s.repos.OAuthIdentity.FindUser(naverOAuthProvider, subject)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return userUid, true, s.repos.OAuthIdentity.Touch(naverOAuthProvider, subject, time.Now().UnixMilli())
}

func (s *NuboOAuthService) NaverLinked(userUid uint) (bool, error) {
	return s.repos.OAuthIdentity.HasProvider(userUid, naverOAuthProvider)
}

// IssueNaverLinkState는 로그인한 회원에게 묶인 일회용 state를 발급한다.
func (s *NuboOAuthService) IssueNaverLinkState(userUid uint) (string, error) {
	if userUid < 1 {
		return "", fmt.Errorf("invalid user")
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	state := fmt.Sprintf("%s%d.%s", naverLinkStatePrefix, userUid, base64.RawURLEncoding.EncodeToString(random))
	expires := time.Now().Add(naverLinkLifetime).UnixMilli()
	if err := s.repos.OAuthIdentity.SaveNonce(naverOAuthProvider, naverLinkPurpose, userUid, utils.GetHashedString(state), expires); err != nil {
		return "", err
	}
	return state, nil
}

// ConsumeNaverLinkState는 state를 한 번만 받아들이고, 발급받은 회원 번호를 돌려준다.
func (s *NuboOAuthService) ConsumeNaverLinkState(state string) (uint, bool, error) {
	owner, _, found := strings.Cut(strings.TrimPrefix(state, naverLinkStatePrefix), ".")
	parsed, err := strconv.ParseUint(owner, 10, 32)
	if !IsNaverLinkState(state) || !found || err != nil || parsed < 1 {
		return 0, false, nil
	}
	userUid := uint(parsed)
	ok, err := s.repos.OAuthIdentity.ConsumeNonce(
		naverOAuthProvider, naverLinkPurpose, userUid, utils.GetHashedString(state), time.Now().UnixMilli(),
	)
	if err != nil || !ok {
		return 0, false, err
	}
	return userUid, true, nil
}

func (s *NuboOAuthService) LinkNaverIdentity(userUid uint, subject string, email string) error {
	return s.repos.OAuthIdentity.Link(userUid, naverOAuthProvider, subject, email, time.Now().UnixMilli())
}

func (s *NuboOAuthService) UnlinkNaver(userUid uint) error {
	return s.repos.OAuthIdentity.Unlink(userUid, naverOAuthProvider)
}

// RegisterNaverUser는 새 회원과 네이버 고유 ID를 함께 저장한다. 같은 이메일의 회원이 있으면 거부한다.
func (s *NuboOAuthService) RegisterNaverUser(subject string, email string, name string, profile string) (uint, error) {
	userUid, err := s.repos.OAuthIdentity.CreateUserAndLink(
		naverOAuthProvider, subject, email, uuid.NewString(), name, time.Now().UnixMilli(),
	)
	if err == nil && profile != "" {
		s.SaveProfileImage(userUid, profile)
	}
	return userUid, err
}
