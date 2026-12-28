package models

import "time"

const (
	CONSENT_TERMS = "terms"
	// 약관이 바뀐다는 안내를 확인한 기록. 동의가 아니다.
	CONSENT_TERMS_SEEN = "terms_seen"
	CONSENT_PRIVACY    = "privacy"
	CONSENT_AGE        = "age14"
	CONSENT_NEWSLETTER = "newsletter"
)

// ConsentRecord는 동의·확인·거절·철회 한 번을 뜻한다. 고치지 않고 쌓기만 한다.
type ConsentRecord struct {
	Kind string `json:"kind"`
	// 약관과 개인정보처리방침은 그때 본 문서의 날짜(YYYY-MM-DD)
	Version string `json:"version"`
	Granted bool   `json:"granted"`
	Source  string `json:"source"`
	// 소식 받기는 그때 보여 준 안내 문구
	Wording string `json:"wording"`
	Created uint64 `json:"created"`
}

// ConsentParam은 화면에서 한 번에 보내는 동의 묶음이다. 개인정보처리방침의 granted는 동의가 아니라 확인을 뜻한다.
type ConsentParam struct {
	Items  []ConsentItem `json:"items"`
	Source string        `json:"source"`
}

type ConsentItem struct {
	Kind    string `json:"kind"`
	Version string `json:"version"`
	Granted bool   `json:"granted"`
}

// SignupConsent는 가입할 때 함께 받는 동의다. 이 값을 보내지 않는 예전 앱의 가입도 막지 않는다.
type SignupConsent struct {
	Terms   string `json:"termsVersion"`
	Privacy string `json:"privacyVersion"`
	Age14   bool   `json:"age14"`
	// 묻지 않았으면 비워 둔다. 묻고 고르지 않은 것은 거절로 남긴다.
	Newsletter *bool `json:"newsletter"`
}

func (c SignupConsent) Items() []ConsentItem {
	items := make([]ConsentItem, 0, 4)
	if c.Terms != "" {
		items = append(items, ConsentItem{Kind: CONSENT_TERMS, Version: c.Terms, Granted: true})
	}
	if c.Privacy != "" {
		items = append(items, ConsentItem{Kind: CONSENT_PRIVACY, Version: c.Privacy, Granted: true})
	}
	if c.Age14 {
		items = append(items, ConsentItem{Kind: CONSENT_AGE, Granted: true})
	}
	if c.Newsletter != nil {
		items = append(items, ConsentItem{Kind: CONSENT_NEWSLETTER, Granted: *c.Newsletter})
	}
	return items
}

// ConsentState는 내 동의 상태와 메일을 받을 주소
type ConsentState struct {
	// 종류별로 마지막에 남긴 기록
	Latest map[string]ConsentRecord `json:"latest"`
	// 동의 기록 기능이 생긴 뒤에 가입한 회원이면 참. 소셜 로그인으로 가입하면 첫 화면에서 약관 동의를 받는다.
	NewMember    bool   `json:"newMember"`
	LoginEmail   string `json:"loginEmail"`
	ContactEmail string `json:"contactEmail"`
	// 이 주소로는 메일을 보내지 않는 까닭: relay(애플 숨김 메일), bounced(되돌아옴), complained(스팸 신고), none(실제 주소 없음)
	Blocked string          `json:"blocked"`
	History []ConsentRecord `json:"history"`
}

type ContactEmailParam struct {
	Email string `json:"email"`
}

type ContactVerifyParam struct {
	Code string `json:"code"`
}

// NewsletterTokenParam은 메일 속 링크로 들어와 로그인 없이 소식 받기를 바꿀 때 쓴다.
type NewsletterTokenParam struct {
	Token   string `json:"token"`
	Granted bool   `json:"granted"`
}

// NewsletterTokenState는 링크로 들어온 사람에게 보여 줄 지금 상태
type NewsletterTokenState struct {
	Granted bool `json:"granted"`
	Enabled bool `json:"enabled"`
}

// NoticeSettings는 관리자가 정하는 소식 메일과 정책 시행일
type NoticeSettings struct {
	NewsletterEnabled bool   `json:"newsletterEnabled"`
	NewsletterIntro   string `json:"newsletterIntro"`
	// 애플 개발자 계정에 발신 도메인을 등록했으면 참. 거짓이면 애플 숨김 메일로 보내지 않는다.
	AppleRelayReady bool `json:"appleRelayReady"`
	// 문서 종류 → 문서 날짜 → 이 사이트의 시행일
	Schedule map[string]map[string]string `json:"schedule"`
	// 이 사이트를 설치한 날. 그 전에 나온 문서는 처음부터 시행 중이다.
	Installed string `json:"installed"`
	// 관리 화면에 보여 줄 숫자
	Subscribers uint `json:"subscribers"`
	Blocked     uint `json:"blocked"`
	// 되돌아온 주소를 Resend에서 읽지 못한 까닭
	SuppressionError string `json:"suppressionError"`
}

type NoticeSettingsParam struct {
	NewsletterEnabled bool   `json:"newsletterEnabled"`
	NewsletterIntro   string `json:"newsletterIntro"`
	AppleRelayReady   bool   `json:"appleRelayReady"`
}

// LegalScheduleParam의 Effective가 비어 있으면 아직 시행하지 않은 예약을 지운다.
type LegalScheduleParam struct {
	Kind      string `json:"kind"`
	Version   string `json:"version"`
	Effective string `json:"effective"`
}

type MailSuppression struct {
	Email  string
	Reason string
}

// ValidDate는 YYYY-MM-DD 형식의 실제 날짜인지 확인한다.
func ValidDate(value string) bool {
	_, err := time.Parse(time.DateOnly, value)
	return err == nil
}

// ContactEmail은 로그인 메일과 따로 정한 연락받을 메일
type ContactEmail struct {
	Email       string
	Verified    uint64
	Pending     string
	CodeExpires uint64
}
