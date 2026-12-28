package services

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

type fakeSuppressions struct {
	items []models.MailSuppression
	err   error
}

func (f *fakeSuppressions) ListSuppressions() ([]models.MailSuppression, error) {
	return f.items, f.err
}

func TestConsentMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	withMailConfig(t)
	configs.Env.Prefix = prefix
	configs.Env.JWTSecretKey = "consent-test-secret"
	repos := repositories.NewRepository(db)
	mailer := &recordingMailer{configured: true}
	bounced := &fakeSuppressions{}
	service := newNuboConsentService(repos, mailer, bounced)
	auth := newNuboAuthService(repos, mailer)
	auth.consent = service

	newsletter := func(granted bool) []models.ConsentItem {
		return []models.ConsentItem{{Kind: models.CONSENT_NEWSLETTER, Granted: granted}}
	}
	recipients := func() []string {
		t.Helper()
		settings, _ := repos.SiteSetting.GetAll()
		items, err := repos.Consent.NewsletterRecipients(settings[settingAppleRelayReady] == "1")
		if err != nil {
			t.Fatal(err)
		}
		emails := make([]string, 0, len(items))
		for _, item := range items {
			emails = append(emails, item.Email)
		}
		return emails
	}

	old := testdb.User(t, db, prefix, "old", 1, 1)
	now := uint64(time.Now().Add(time.Minute).UnixMilli())
	recent := testdb.User(t, db, prefix, "recent", 1, now)
	relay := testdb.User(t, db, prefix, "relay", 1, 1)
	testdb.Exec(t, db, prefix, "UPDATE {p}user SET id = 'abc@privaterelay.appleid.com' WHERE uid = ?", relay)

	// 켜기 전에는 받을 수 없고, 아무것도 묻지 않는다.
	if err := service.Record(old, models.ConsentParam{Items: newsletter(true), Source: "profile"}); !errors.Is(err, ErrNewsletterDisabled) {
		t.Fatalf("newsletter was accepted while it is off: %v", err)
	}
	if _, invite := service.CommentMail(old, "old@example.test"); invite.URL != "" {
		t.Fatal("comment mail invited a member while the newsletter is off")
	}
	if public := service.PublicSettings(); public["newsletterIntro"] != "" || !models.ValidDate(public["legalInstalled"]) {
		t.Fatalf("public settings = %v", public)
	}
	settings, err := service.SaveNoticeSettings(models.NoticeSettingsParam{NewsletterEnabled: true, NewsletterIntro: "한 달에 한 번 사진 이야기"})
	if err != nil || !settings.NewsletterEnabled || settings.NewsletterIntro != "한 달에 한 번 사진 이야기" {
		t.Fatalf("settings = %+v, %v", settings, err)
	}

	for user, want := range map[uint]bool{old: false, recent: true} {
		if state, err := service.State(user); err != nil || state.NewMember != want || len(state.Latest) != 0 {
			t.Fatalf("state of %d = %+v, %v", user, state, err)
		}
	}

	// 동의하지 않은 회원에게는 보내지 않고, 마지막 선택만 따른다. 기록은 모두 남는다.
	if got := recipients(); len(got) != 0 {
		t.Fatalf("recipients before consent = %v", got)
	}
	for _, user := range []uint{old, recent, relay} {
		if err := service.Record(user, models.ConsentParam{Items: newsletter(true), Source: "notice"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := recipients(); !slices.Equal(got, []string{"old@example.test", "recent@example.test"}) {
		t.Fatalf("recipients = %v", got)
	}
	if err := service.Record(recent, models.ConsentParam{Items: newsletter(false), Source: "profile"}); err != nil {
		t.Fatal(err)
	}
	state, err := service.State(recent)
	if err != nil || state.Latest[models.CONSENT_NEWSLETTER].Granted || len(state.History) != 2 || !state.History[1].Granted ||
		state.History[1].Wording != "한 달에 한 번 사진 이야기" || state.History[1].Source != "notice" || state.History[1].Created == 0 {
		t.Fatalf("history = %+v, %v", state, err)
	}
	if got := recipients(); !slices.Equal(got, []string{"old@example.test"}) {
		t.Fatalf("recipients after withdrawal = %v", got)
	}

	// 애플 숨김 메일은 등록했다고 알려 주기 전까지 소식과 댓글 알림에서 뺀다.
	if address, _ := service.CommentMail(relay, "abc@privaterelay.appleid.com"); address != "" {
		t.Fatalf("a relay address was used: %s", address)
	}
	if settings, _ = service.NoticeSettings(); settings.Subscribers != 1 || settings.Blocked != 1 {
		t.Fatalf("counts = %+v", settings)
	}
	if _, err := service.SaveNoticeSettings(models.NoticeSettingsParam{NewsletterEnabled: true, AppleRelayReady: true}); err != nil {
		t.Fatal(err)
	}
	if got := recipients(); !slices.Contains(got, "abc@privaterelay.appleid.com") {
		t.Fatalf("recipients with relay = %v", got)
	}

	// 되돌아온 주소는 뺀다. 목록을 읽지 못하면 지난 목록을 그대로 쓴다.
	bounced.items = []models.MailSuppression{{Email: "old@example.test", Reason: "bounce"}}
	if err := service.SyncSuppressions(); err != nil {
		t.Fatal(err)
	}
	bounced.items, bounced.err = nil, errors.New("restricted_api_key")
	if err := service.SyncSuppressions(); err == nil {
		t.Fatal("a failed sync was reported as success")
	}
	if settings, _ = service.NoticeSettings(); settings.SuppressionError != "restricted_api_key" {
		t.Fatalf("sync error = %q", settings.SuppressionError)
	}
	if state, _ = service.State(old); state.Blocked != "bounce" || slices.Contains(recipients(), "old@example.test") {
		t.Fatalf("a bounced address is still used: %+v", state)
	}

	// 연락받을 메일은 코드로 확인한 뒤에만 바뀐다.
	if err := service.RequestContact(old, "old@example.test"); !errors.Is(err, ErrContactUndeliverable) {
		t.Fatalf("bounced contact = %v", err)
	}
	if err := service.RequestContact(old, " New@Example.test "); err != nil {
		t.Fatal(err)
	}
	code := ""
	for _, line := range strings.Split(mailer.message.Text, "\n") {
		if len(line) == 6 && strings.Trim(line, "0123456789") == "" {
			code = line
		}
	}
	if mailer.message.To != "new@example.test" || code == "" {
		t.Fatalf("contact mail = %+v", mailer.message)
	}
	if err := service.VerifyContact(recent, code); !errors.Is(err, ErrContactCode) {
		t.Fatalf("another member used the code: %v", err)
	}
	if err := service.VerifyContact(old, "x"+code[1:]); !errors.Is(err, ErrContactCode) {
		t.Fatalf("wrong code = %v", err)
	}
	if address, _ := service.CommentMail(old, "old@example.test"); address != "" {
		t.Fatal("an unconfirmed address replaced the login email")
	}
	if err := service.VerifyContact(old, code); err != nil {
		t.Fatal(err)
	}
	if err := service.VerifyContact(old, code); !errors.Is(err, ErrContactCode) {
		t.Fatalf("a code was used twice: %v", err)
	}
	if address, _ := service.CommentMail(old, "old@example.test"); address != "new@example.test" || !slices.Contains(recipients(), "new@example.test") {
		t.Fatalf("contact email is not used: %q, %v", address, recipients())
	}
	// 맞는 코드라도 여러 번 틀린 뒤에는 받지 않는다.
	if err := service.RequestContact(recent, "guess@example.test"); err != nil {
		t.Fatal(err)
	}
	for range contactCodeAttempts {
		_ = service.VerifyContact(recent, "wrong!")
	}
	if !strings.Contains(mailer.message.Text, "guess") {
		lines := strings.Fields(mailer.message.Text)
		for _, word := range lines {
			if len(word) == 6 && strings.Trim(word, "0123456789") == "" {
				if err := service.VerifyContact(recent, word); !errors.Is(err, ErrContactCode) {
					t.Fatalf("the code still works after %d failures: %v", contactCodeAttempts, err)
				}
			}
		}
	}
	for range contactRequestsPerDay {
		err = service.RequestContact(recent, "guess@example.test")
	}
	if !errors.Is(err, ErrContactLimited) {
		t.Fatalf("contact requests are not limited: %v", err)
	}
	if err := service.RemoveContact(old); err != nil {
		t.Fatal(err)
	}
	if state, _ = service.State(old); state.ContactEmail != "" {
		t.Fatalf("contact was not removed: %+v", state)
	}

	// 메일 속 링크는 그 회원의 소식 받기만 바꾼다.
	token := newsletterToken(recent)
	if err := service.SaveNewsletterByToken(token, true); err != nil {
		t.Fatal(err)
	}
	if state, err := service.NewsletterByToken(token); err != nil || !state.Granted || !state.Enabled {
		t.Fatalf("token state = %+v, %v", state, err)
	}
	uid, signature, _ := strings.Cut(token, ".")
	for name, broken := range map[string]string{"empty": "", "unsigned": uid + ".", "other member": "1." + signature, "changed": token[:len(token)-3] + "AAA"} {
		if err := service.SaveNewsletterByToken(broken, false); !errors.Is(err, ErrNewsletterToken) {
			t.Errorf("%s token = %v", name, err)
		}
	}
	// 소식 메일을 꺼도 거부는 언제나 된다.
	if _, err := service.SaveNoticeSettings(models.NoticeSettingsParam{}); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveNewsletterByToken(token, false); err != nil {
		t.Fatalf("unsubscribing failed while the newsletter is off: %v", err)
	}

	// 잘못된 기록은 하나도 남기지 않는다.
	before := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}user_consent")
	for name, param := range map[string]models.ConsentParam{
		"kind":    {Items: []models.ConsentItem{{Kind: models.CONSENT_AGE, Granted: true}, {Kind: "other", Granted: true}}, Source: "profile"},
		"version": {Items: []models.ConsentItem{{Kind: models.CONSENT_TERMS, Version: "latest", Granted: true}}, Source: "profile"},
		"source":  {Items: newsletter(false), Source: "somewhere"},
	} {
		if err := service.Record(old, param); !errors.Is(err, ErrConsentInvalid) {
			t.Errorf("%s = %v", name, err)
		}
	}
	if after := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}user_consent"); after != before {
		t.Fatalf("invalid consents left %d rows", after-before)
	}

	// 가입할 때 보낸 동의를 남긴다. 소식 메일이 꺼져 있어도 약관 동의는 남는다.
	yes := true
	auth.recordSignupConsent(relay, models.SignupConsent{Terms: "2026-12-28", Privacy: "2026-12-28", Age14: true, Newsletter: &yes})
	state, _ = service.State(relay)
	if state.Latest[models.CONSENT_TERMS].Version != "2026-12-28" || !state.Latest[models.CONSENT_AGE].Granted || state.Latest[models.CONSENT_TERMS].Source != "signup" {
		t.Fatalf("signup consent = %+v", state.Latest)
	}

	// 정책 시행일은 앞날로만 정하고, 시행한 뒤에는 바꾸지 않는다.
	today := time.Now().In(kst)
	day := func(offset int) string { return today.AddDate(0, 0, offset).Format(time.DateOnly) }
	schedule := func(effective string) error {
		_, err := service.SaveLegalSchedule(models.LegalScheduleParam{Kind: "privacy", Version: "2026-12-28", Effective: effective})
		return err
	}
	if err := schedule(day(-1)); !errors.Is(err, ErrLegalSchedule) {
		t.Fatalf("past date = %v", err)
	}
	if err := errors.Join(schedule(day(7)), schedule(""), schedule(day(8))); err != nil {
		t.Fatal(err)
	}
	if public := service.PublicSettings()["legalSchedule"]; public != `{"privacy":{"2026-12-28":"`+day(8)+`"}}` {
		t.Fatalf("schedule = %s", public)
	}
	service.now = func() time.Time { return time.Now().AddDate(0, 0, 9) }
	if err := schedule(""); !errors.Is(err, ErrLegalSchedule) {
		t.Fatalf("a policy in force was withdrawn: %v", err)
	}

	// 탈퇴하면 동의 기록은 보관 기록으로 옮기고 회원 자료에서는 지운다.
	if _, err := repos.User.DeleteAccount(relay); err != nil {
		t.Fatal(err)
	}
	if left := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}user_consent WHERE user_uid = ?", relay); left != 0 {
		t.Fatalf("%d consent rows remain", left)
	}
	if kept := testdb.Count(t, db, prefix, `SELECT JSON_LENGTH(records, '$.consents') FROM {p}withdrawn_member WHERE user_uid = ?`, relay); kept != 4 {
		t.Fatalf("archived consents = %d", kept)
	}
}
