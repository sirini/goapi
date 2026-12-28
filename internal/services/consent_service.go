package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/templates"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	settingNewsletterEnabled = "newsletter.enabled"
	settingNewsletterIntro   = "newsletter.intro"
	settingAppleRelayReady   = "mail.apple_relay_ready"
	settingLegalSchedule     = "legal.schedule"
	settingLegalInstalled    = "legal.installed"
	settingConsentSince      = "consent.since"

	defaultNewsletterIntro = "한 달에 한 번, 새 소식과 이야기를 메일로 받을게요"
	maxNewsletterIntro     = 100
	consentHistoryLimit    = 100

	contactCodeLifetime    = 10 * time.Minute
	contactCodeAttempts    = 5
	contactRequestsPerDay  = 5
	suppressionSyncPeriod  = 24 * time.Hour
	suppressionRetryPeriod = time.Hour
	suppressionReasonRelay = "relay"
	suppressionReasonNone  = "none"
)

var (
	ErrConsentInvalid       = errors.New("invalid consent")
	ErrNewsletterDisabled   = errors.New("the newsletter is not available")
	ErrContactInvalid       = errors.New("invalid contact email")
	ErrContactUndeliverable = errors.New("mail cannot be delivered to this address")
	ErrContactLimited       = errors.New("too many contact email requests")
	ErrContactCode          = errors.New("invalid or expired verification code")
	ErrNewsletterToken      = errors.New("invalid newsletter link")
	ErrLegalSchedule        = errors.New("invalid policy schedule")

	kst = time.FixedZone("KST", 9*60*60)
)

var consentSources = map[string]bool{"signup": true, "welcome": true, "notice": true, "card": true, "profile": true, "write": true, "mail": true}

type ConsentService interface {
	Record(userUid uint, param models.ConsentParam) error
	State(userUid uint) (models.ConsentState, error)
	RequestContact(userUid uint, email string) error
	VerifyContact(userUid uint, code string) error
	RemoveContact(userUid uint) error
	NewsletterByToken(token string) (models.NewsletterTokenState, error)
	SaveNewsletterByToken(token string, granted bool) error
	PublicSettings() map[string]string
	NoticeSettings() (models.NoticeSettings, error)
	SaveNoticeSettings(param models.NoticeSettingsParam) (models.NoticeSettings, error)
	SaveLegalSchedule(param models.LegalScheduleParam) (models.NoticeSettings, error)
	SyncSuppressions() error
}

type suppressionLister interface {
	ListSuppressions() ([]models.MailSuppression, error)
}

type NuboConsentService struct {
	repos        *repositories.Repository
	mailer       utils.Mailer
	suppressions suppressionLister
	attempts     *utils.AttemptLimiter
	requests     *utils.AttemptLimiter
	syncError    atomic.Pointer[string]
	now          func() time.Time
}

func newNuboConsentService(repos *repositories.Repository, mailer utils.Mailer, suppressions suppressionLister) *NuboConsentService {
	return &NuboConsentService{
		repos: repos, mailer: mailer, suppressions: suppressions, now: time.Now,
		attempts: utils.NewAttemptLimiter(contactCodeAttempts, contactCodeLifetime),
		requests: utils.NewAttemptLimiter(contactRequestsPerDay, 24*time.Hour),
	}
}

func (s *NuboConsentService) settings() map[string]string {
	values, err := s.repos.SiteSetting.GetAll()
	if err != nil {
		log.Printf("consent: failed to load settings: %v", err)
	}
	return values
}

func newsletterIntro(settings map[string]string) string {
	if intro := strings.TrimSpace(settings[settingNewsletterIntro]); intro != "" {
		return intro
	}
	return defaultNewsletterIntro
}

// Record는 동의와 거절을 있는 그대로 쌓는다. 소식 받기는 그때 보여 준 문구도 함께 남긴다.
func (s *NuboConsentService) Record(userUid uint, param models.ConsentParam) error {
	if userUid < 1 || len(param.Items) > 4 || !consentSources[param.Source] {
		return ErrConsentInvalid
	}
	settings := s.settings()
	now := uint64(s.now().UnixMilli())
	records := make([]models.ConsentRecord, 0, len(param.Items))
	for _, item := range param.Items {
		record := models.ConsentRecord{Kind: item.Kind, Granted: item.Granted, Source: param.Source, Created: now}
		switch item.Kind {
		case models.CONSENT_TERMS, models.CONSENT_TERMS_SEEN, models.CONSENT_PRIVACY:
			if !models.ValidDate(item.Version) {
				return ErrConsentInvalid
			}
			record.Version = item.Version
		case models.CONSENT_AGE:
		case models.CONSENT_NEWSLETTER:
			if item.Granted && settings[settingNewsletterEnabled] != "1" {
				return ErrNewsletterDisabled
			}
			record.Wording = newsletterIntro(settings)
		default:
			return ErrConsentInvalid
		}
		records = append(records, record)
	}
	return s.repos.Consent.AddConsents(userUid, records)
}

func (s *NuboConsentService) State(userUid uint) (models.ConsentState, error) {
	state := models.ConsentState{}
	me := s.repos.Auth.FindMyInfoByUid(userUid)
	if me.Uid < 1 {
		return state, fmt.Errorf("member not found")
	}
	var err error
	if state.Latest, err = s.repos.Consent.LatestConsents(userUid); err != nil {
		return state, err
	}
	if state.History, err = s.repos.Consent.ConsentHistory(userUid, consentHistoryLimit); err != nil {
		return state, err
	}
	contact, err := s.repos.Consent.Contact(userUid)
	if err != nil {
		return state, err
	}
	settings := s.settings()
	since, _ := strconv.ParseUint(settings[settingConsentSince], 10, 64)
	state.NewMember = since > 0 && me.Signup >= since
	state.LoginEmail, state.ContactEmail = me.Id, contact.Email
	address := contact.Email
	if address == "" {
		address = me.Id
	}
	state.Blocked, err = s.blockedReason(address, settings)
	return state, err
}

// 이 주소로 알림과 소식을 보내면 안 되는 까닭. 보내도 되면 빈 값이다.
func (s *NuboConsentService) blockedReason(address string, settings map[string]string) (string, error) {
	address = strings.ToLower(strings.TrimSpace(address))
	if address == "" || strings.HasSuffix(address, ".invalid") {
		return suppressionReasonNone, nil
	}
	if strings.HasSuffix(address, repositories.AppleRelaySuffix) && settings[settingAppleRelayReady] != "1" {
		return suppressionReasonRelay, nil
	}
	return s.repos.Consent.Suppression(address)
}

type mailInvite struct{ Label, URL string }

// CommentMail은 댓글 알림을 보낼 주소와, 아직 소식 받기를 고르지 않은 회원에게만 넣을 안내 한 줄을 정한다.
// 보내면 안 되는 주소이면 빈 주소를 돌려준다.
func (s *NuboConsentService) CommentMail(userUid uint, loginEmail string) (string, mailInvite) {
	invite := mailInvite{}
	if s == nil || s.repos.Consent == nil {
		return loginEmail, invite
	}
	address := loginEmail
	contact, err := s.repos.Consent.Contact(userUid)
	if err != nil {
		log.Printf("consent: failed to load contact email: %v", err)
	} else if contact.Email != "" {
		address = contact.Email
	}
	settings := s.settings()
	reason, err := s.blockedReason(address, settings)
	if err != nil {
		log.Printf("consent: failed to check mail suppression: %v", err)
	}
	if reason != "" {
		return "", invite
	}
	if settings[settingNewsletterEnabled] == "1" {
		latest, err := s.repos.Consent.LatestConsents(userUid)
		if _, decided := latest[models.CONSENT_NEWSLETTER]; err == nil && !decided {
			invite = mailInvite{Label: "소식 메일도 받아 보기", URL: siteURL() + "/newsletter?token=" + newsletterToken(userUid)}
		}
	}
	return address, invite
}

// RequestContact는 새 주소로 확인 코드를 보낸다. 확인하기 전에는 지금 주소를 그대로 쓴다.
func (s *NuboConsentService) RequestContact(userUid uint, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if userUid < 1 || len(email) > 100 || !utils.IsValidEmail(email) {
		return ErrContactInvalid
	}
	if !s.mailer.Configured() {
		return ErrMailNotConfigured
	}
	reason, err := s.blockedReason(email, s.settings())
	if err != nil {
		return err
	}
	if reason != "" {
		return ErrContactUndeliverable
	}
	if !s.requests.Reserve(strconv.FormatUint(uint64(userUid), 10), s.now()) {
		return ErrContactLimited
	}
	code, err := generateVerificationCode()
	if err != nil {
		return err
	}
	expires := s.now().Add(contactCodeLifetime)
	if err := s.repos.Consent.SavePendingContact(userUid, email, contactCodeHash(userUid, code), uint64(expires.UnixMilli())); err != nil {
		return err
	}
	html, text, err := templates.RenderTransactionalMail(templates.MailContent{
		SiteName:  configs.Env.Title,
		SiteURL:   siteURL(),
		Preheader: fmt.Sprintf("%s 연락받을 메일 확인 코드", configs.Env.Title),
		Label:     "Contact email",
		Heading:   "연락받을 메일을 확인해 주세요",
		Body:      fmt.Sprintf("아래 코드를 %s 프로필 화면에 입력하면 앞으로 이 주소로 알림을 보냅니다. 코드는 10분 동안 쓸 수 있습니다.", configs.Env.Title),
		Highlight: code,
		Notice:    "본인이 요청하지 않았다면 이 메일을 무시해 주세요. 아무것도 바뀌지 않습니다.",
	})
	if err != nil {
		return err
	}
	_, err = s.mailer.Send(models.MailMessage{
		To: email, Subject: fmt.Sprintf("[%s] 연락받을 메일을 확인해 주세요", configs.Env.Title), HTML: html, Text: text,
		IdempotencyKey: mailIdempotencyKey("contact-verification", userUid, code),
		Tags:           map[string]string{"type": "contact-verification"},
	})
	return err
}

func (s *NuboConsentService) VerifyContact(userUid uint, code string) error {
	contact, err := s.repos.Consent.Contact(userUid)
	if err != nil {
		return err
	}
	// 6자리 코드를 추측하지 못하도록 보낸 코드마다 시도 횟수를 제한한다.
	if contact.Pending == "" || !s.attempts.Reserve(fmt.Sprintf("%d:%d", userUid, contact.CodeExpires), s.now()) {
		return ErrContactCode
	}
	confirmed, err := s.repos.Consent.ConfirmContact(userUid, contactCodeHash(userUid, strings.TrimSpace(code)), uint64(s.now().UnixMilli()))
	if err != nil {
		return err
	}
	if !confirmed {
		return ErrContactCode
	}
	return nil
}

func (s *NuboConsentService) RemoveContact(userUid uint) error {
	return s.repos.Consent.RemoveContact(userUid)
}

func signConsent(purpose, value string) []byte {
	mac := hmac.New(sha256.New, []byte(configs.Env.JWTSecretKey))
	mac.Write([]byte("nubo:" + purpose + ":" + value))
	return mac.Sum(nil)
}

func contactCodeHash(userUid uint, code string) string {
	return hex.EncodeToString(signConsent("contact", fmt.Sprintf("%d:%s", userUid, code)))
}

// 소식 받기를 켜고 끄는 데에만 쓸 수 있는 값. 예전 메일의 수신 거부도 언제나 되어야 하므로 만료되지 않는다.
func newsletterToken(userUid uint) string {
	uid := strconv.FormatUint(uint64(userUid), 10)
	return uid + "." + base64.RawURLEncoding.EncodeToString(signConsent("newsletter", uid))
}

func parseNewsletterToken(token string) (uint, error) {
	uid, signature, found := strings.Cut(token, ".")
	given, err := base64.RawURLEncoding.DecodeString(signature)
	if !found || err != nil || configs.Env.JWTSecretKey == "" || !hmac.Equal(given, signConsent("newsletter", uid)) {
		return 0, ErrNewsletterToken
	}
	parsed, err := strconv.ParseUint(uid, 10, 32)
	if err != nil || parsed < 1 {
		return 0, ErrNewsletterToken
	}
	return uint(parsed), nil
}

func (s *NuboConsentService) NewsletterByToken(token string) (models.NewsletterTokenState, error) {
	state := models.NewsletterTokenState{Enabled: s.settings()[settingNewsletterEnabled] == "1"}
	userUid, err := parseNewsletterToken(token)
	if err != nil {
		return state, err
	}
	if s.repos.Auth.FindMyInfoByUid(userUid).Uid < 1 {
		return state, ErrNewsletterToken
	}
	latest, err := s.repos.Consent.LatestConsents(userUid)
	state.Granted = latest[models.CONSENT_NEWSLETTER].Granted
	return state, err
}

func (s *NuboConsentService) SaveNewsletterByToken(token string, granted bool) error {
	userUid, err := parseNewsletterToken(token)
	if err != nil {
		return err
	}
	if s.repos.Auth.FindMyInfoByUid(userUid).Uid < 1 {
		return ErrNewsletterToken
	}
	return s.Record(userUid, models.ConsentParam{
		Items: []models.ConsentItem{{Kind: models.CONSENT_NEWSLETTER, Granted: granted}}, Source: "mail",
	})
}

// PublicSettings는 모든 화면이 읽는 설정이다. 비밀 값을 넣지 않는다.
func (s *NuboConsentService) PublicSettings() map[string]string {
	settings := s.settings()
	result := map[string]string{
		"legalInstalled": settings[settingLegalInstalled],
		"legalSchedule":  settings[settingLegalSchedule],
	}
	if settings[settingNewsletterEnabled] == "1" {
		result["newsletterIntro"] = newsletterIntro(settings)
	}
	return result
}

func parseLegalSchedule(settings map[string]string) map[string]map[string]string {
	schedule := map[string]map[string]string{}
	if raw := settings[settingLegalSchedule]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &schedule); err != nil {
			log.Printf("consent: the saved policy schedule is broken: %v", err)
			return map[string]map[string]string{}
		}
	}
	return schedule
}

func (s *NuboConsentService) NoticeSettings() (models.NoticeSettings, error) {
	settings, err := s.repos.SiteSetting.GetAll()
	if err != nil {
		return models.NoticeSettings{}, err
	}
	result := models.NoticeSettings{
		NewsletterEnabled: settings[settingNewsletterEnabled] == "1",
		NewsletterIntro:   newsletterIntro(settings),
		AppleRelayReady:   settings[settingAppleRelayReady] == "1",
		Schedule:          parseLegalSchedule(settings),
		Installed:         settings[settingLegalInstalled],
	}
	if reason := s.syncError.Load(); reason != nil {
		result.SuppressionError = *reason
	}
	result.Subscribers, result.Blocked, err = s.repos.Consent.CountNewsletter(result.AppleRelayReady)
	return result, err
}

func (s *NuboConsentService) SaveNoticeSettings(param models.NoticeSettingsParam) (models.NoticeSettings, error) {
	intro := strings.TrimSpace(param.NewsletterIntro)
	if len([]rune(intro)) > maxNewsletterIntro || strings.ContainsAny(intro, "\r\n") {
		return models.NoticeSettings{}, fmt.Errorf("the newsletter introduction is too long")
	}
	flag := func(on bool) string {
		if on {
			return "1"
		}
		return "0"
	}
	if err := s.repos.SiteSetting.SetMany(map[string]string{
		settingNewsletterEnabled: flag(param.NewsletterEnabled),
		settingNewsletterIntro:   intro,
		settingAppleRelayReady:   flag(param.AppleRelayReady),
	}); err != nil {
		return models.NoticeSettings{}, err
	}
	return s.NoticeSettings()
}

// 이미 시행한 문서의 날짜는 바꾸지 않는다. 회원이 동의한 때와 어긋나기 때문이다.
func (s *NuboConsentService) SaveLegalSchedule(param models.LegalScheduleParam) (models.NoticeSettings, error) {
	if (param.Kind != models.CONSENT_TERMS && param.Kind != models.CONSENT_PRIVACY) || !models.ValidDate(param.Version) {
		return models.NoticeSettings{}, ErrLegalSchedule
	}
	settings, err := s.repos.SiteSetting.GetAll()
	if err != nil {
		return models.NoticeSettings{}, err
	}
	today := s.now().In(kst).Format(time.DateOnly)
	schedule := parseLegalSchedule(settings)
	if current := schedule[param.Kind][param.Version]; current != "" && current <= today {
		return models.NoticeSettings{}, ErrLegalSchedule
	}
	if param.Effective == "" {
		delete(schedule[param.Kind], param.Version)
	} else {
		if !models.ValidDate(param.Effective) || param.Effective < today {
			return models.NoticeSettings{}, ErrLegalSchedule
		}
		if schedule[param.Kind] == nil {
			schedule[param.Kind] = map[string]string{}
		}
		schedule[param.Kind][param.Version] = param.Effective
	}
	encoded, err := json.Marshal(schedule)
	if err != nil {
		return models.NoticeSettings{}, err
	}
	if err := s.repos.SiteSetting.SetMany(map[string]string{settingLegalSchedule: string(encoded)}); err != nil {
		return models.NoticeSettings{}, err
	}
	return s.NoticeSettings()
}

func (s *NuboConsentService) SyncSuppressions() error {
	items, err := s.suppressions.ListSuppressions()
	if err == nil {
		err = s.repos.Consent.ReplaceSuppressions(items)
	}
	message := ""
	if err != nil {
		message = truncateMailDeliveryError(err.Error())
	}
	s.syncError.Store(&message)
	return err
}

// RunSuppressionSync는 되돌아온 주소를 하루에 한 번 메일 회사에서 읽어 온다.
func RunSuppressionSync(consent ConsentService) {
	service, ok := consent.(*NuboConsentService)
	if !ok || !service.mailer.Configured() {
		return
	}
	failed := false
	for {
		err := service.SyncSuppressions()
		if err != nil && !failed {
			log.Printf("mail: bounced addresses could not be loaded (a send-only API key cannot read them): %v", err)
		}
		failed = err != nil
		if failed {
			time.Sleep(suppressionRetryPeriod)
		} else {
			time.Sleep(suppressionSyncPeriod)
		}
	}
}
