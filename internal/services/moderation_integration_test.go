package services

import (
	"errors"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func TestContentReportMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	service := NewNuboModerationService(repos, NewNuboPolicyService(repos))
	boardUid, categoryUid := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	writer := testdb.User(t, db, prefix, "writer", 1, 1)
	reporter := testdb.User(t, db, prefix, "reporter", 1, 1)
	stranger := testdb.User(t, db, prefix, "stranger", 1, 1)
	post := func(title string, status models.Status) uint {
		return testdb.Exec(t, db, prefix, `INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, status)
			VALUES (?, ?, ?, ?, '<p>original body</p>', 1, ?)`, boardUid, writer, categoryUid, title, status)
	}
	report := func(user uint, kind models.ReportTarget, uid uint) error {
		return service.ReportContent(models.ContentReportParam{ActionUserUid: user, TargetType: kind, TargetUid: uid, Reason: models.REPORT_REASON_SPAM})
	}

	publicPost := post("public", models.CONTENT_NORMAL)
	if err := report(reporter, models.REPORT_TARGET_POST, publicPost); err != nil {
		t.Fatalf("report failed: %v", err)
	}
	if err := report(reporter, models.REPORT_TARGET_POST, publicPost); !errors.Is(err, repositories.ErrDuplicatedReport) {
		t.Fatalf("pending duplicate = %v", err)
	}
	if err := report(stranger, models.REPORT_TARGET_POST, publicPost); err != nil {
		t.Fatalf("another member could not report: %v", err)
	}
	if err := report(writer, models.REPORT_TARGET_POST, publicPost); !errors.Is(err, ErrReportTarget) {
		t.Fatalf("own post report = %v", err)
	}
	// 비밀글과 지운 글은 볼 수 없으므로 신고로도 내용을 확인할 수 없다.
	for _, hidden := range []uint{post("secret", models.CONTENT_SECRET), post("removed", models.CONTENT_REMOVED), 999999} {
		if err := report(reporter, models.REPORT_TARGET_POST, hidden); !errors.Is(err, ErrReportTarget) {
			t.Fatalf("hidden post %d report = %v", hidden, err)
		}
	}
	chatUid := testdb.Exec(t, db, prefix, "INSERT INTO {p}chat (to_uid, from_uid, message, timestamp) VALUES (?, ?, 'private words', 1)", reporter, writer)
	if err := report(stranger, models.REPORT_TARGET_CHAT, chatUid); !errors.Is(err, ErrReportTarget) {
		t.Fatalf("stranger reported a private message: %v", err)
	}
	if err := report(reporter, models.REPORT_TARGET_CHAT, chatUid); err != nil {
		t.Fatalf("receiver could not report: %v", err)
	}

	// 신고 뒤에 글을 고치거나 지워도 관리자는 신고 당시 내용을 볼 수 있다.
	testdb.Exec(t, db, prefix, "UPDATE {p}post SET title = 'edited', content = '', status = -1 WHERE uid = ?", publicPost)
	list := repos.Admin.GetReportList(models.AdminReportSearchParam{AdminLatestParam: models.AdminLatestParam{Page: 1, Limit: 10}})
	if list.Total != 3 || len(list.Item) != 3 {
		t.Fatalf("pending reports = %+v", list)
	}
	first := list.Item[2]
	if first.Snapshot != "public\noriginal body" || first.Target.Exists || first.Target.BoardId != "talk" || first.TargetCount != 2 || first.UserCount != 3 {
		t.Fatalf("unexpected report detail: %+v", first)
	}
	if err := repos.Admin.ResolveReport(models.AdminReportResolveParam{ReportUid: first.Uid, Response: "removed", Resolution: models.REPORT_RESOLUTION_REMOVED}); err != nil {
		t.Fatal(err)
	}
	testdb.Exec(t, db, prefix, "UPDATE {p}post SET status = 0 WHERE uid = ?", publicPost)
	if err := report(reporter, models.REPORT_TARGET_POST, publicPost); err != nil {
		t.Fatalf("a solved report blocked a new one: %v", err)
	}
	// 이전 앱과 웹이 쓰는 회원 신고는 콘텐츠 신고와 따로 접수된다.
	if repos.User.IsReported(reporter, writer) {
		t.Fatal("content reports were mistaken for a member report")
	}
	if err := repos.User.InsertReportUser(models.UserReportParam{ActionUserUid: reporter, TargetUserUid: writer, Content: "legacy"}); err != nil || !repos.User.IsReported(reporter, writer) {
		t.Fatalf("legacy member report was not stored: %v", err)
	}
}

func TestTimedSanctionMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	service := NewNuboModerationService(repos, NewNuboPolicyService(repos))
	member := testdb.User(t, db, prefix, "member", 1, 1)
	other := testdb.User(t, db, prefix, "other", 1, 1)
	can := func(user uint, action models.UserAction) bool {
		return repos.Auth.CheckPermissionForAction(user, action)
	}

	if err := service.CreateSanctions(models.SanctionCreateParam{AdminUid: 1, UserUid: member, Days: 7, Reason: "도배",
		Scopes: []models.SanctionScope{models.SANCTION_CHAT, models.SANCTION_TRADE, models.SANCTION_CHAT}}); err != nil {
		t.Fatal(err)
	}
	if can(member, models.USER_ACTION_SEND_CHAT) || !can(member, models.USER_ACTION_WRITE_POST) || !can(other, models.USER_ACTION_SEND_CHAT) {
		t.Fatal("the restriction did not apply only to the selected scope and member")
	}
	if checkTradeRestriction(repos, member) == nil || checkTradeRestriction(repos, other) != nil {
		t.Fatal("trade restriction was not separated from other actions")
	}
	mine, err := service.GetMyRestrictions(member)
	if err != nil || len(mine.Items) != 2 || mine.Items[0].Reason != "도배" || mine.Items[0].Ends <= uint64(time.Now().UnixMilli()) {
		t.Fatalf("restriction shown to the member = %+v, %v", mine, err)
	}
	if n := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}chat WHERE to_uid = ? AND from_uid = 1", member); n != 1 {
		t.Fatal("the member was not informed")
	}

	testdb.Exec(t, db, prefix, "UPDATE {p}user_sanction SET ends = 5 WHERE user_uid = ? AND scope = ?", member, models.SANCTION_CHAT)
	if !can(member, models.USER_ACTION_SEND_CHAT) {
		t.Fatal("an expired restriction still applied")
	}
	history, err := service.GetUserModeration(member)
	if err != nil || len(history.Sanctions) != 2 || history.Sanctions[0].AdminName != "Admin" {
		t.Fatalf("history = %+v, %v", history, err)
	}
	active := history.Sanctions[0]
	if active.Scope != models.SANCTION_TRADE {
		active = history.Sanctions[1]
	}
	if !active.Active {
		t.Fatalf("active restriction was reported as finished: %+v", active)
	}
	if err := service.RevokeSanction(active.Uid, 1); err != nil {
		t.Fatal(err)
	}
	if checkTradeRestriction(repos, member) != nil {
		t.Fatal("a revoked restriction still applied")
	}
	if err := service.RevokeSanction(active.Uid, 1); !errors.Is(err, repositories.ErrSanctionNotFound) {
		t.Fatalf("second revoke = %v", err)
	}
	for _, target := range []uint{0, 1, 99999} {
		if err := service.CreateSanctions(models.SanctionCreateParam{AdminUid: 1, UserUid: target, Reason: "x x", Scopes: []models.SanctionScope{0}}); err == nil {
			t.Fatalf("restriction on user %d was accepted", target)
		}
	}
}

func TestNewMemberLimitsMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	policy := NewNuboPolicyService(repos)
	boardUid, categoryUid := testdb.Board(t, db, prefix, "market", int(models.BOARD_TRADE))
	now := uint64(time.Now().UnixMilli())
	fresh := testdb.User(t, db, prefix, "fresh", 1, now)
	veteran := testdb.User(t, db, prefix, "veteran", 1, now-10*oneDayMillis)
	links := `<p><a href="https://a.example/x">https://a.example/x</a> www.b.example //c.example/1</p>`

	if err := policy.CheckPostSubmission(fresh, 1, "t", links); err != nil {
		t.Fatalf("limits must be off by default: %v", err)
	}
	days, one := 7, 1
	base := models.CommunityPolicyParam{LevelThresholds: "0,10"}
	base.NewMemberDays, base.NewMemberMaxLinks, base.NewMemberChatPartners, base.NewMemberTradePosts = &days, &one, &one, &one
	if _, err := policy.UpdatePolicy(base); err != nil {
		t.Fatal(err)
	}
	// 새 항목을 모르는 이전 관리 화면이 저장해도 설정이 유지된다.
	saved, err := policy.UpdatePolicy(models.CommunityPolicyParam{LevelThresholds: "0,10"})
	if err != nil || saved.NewMemberDays != 7 || saved.NewMemberTradePosts != 1 {
		t.Fatalf("older clients reset the limits: %+v, %v", saved, err)
	}

	if err := policy.CheckPostSubmission(fresh, 1, "t", links); !errors.Is(err, ErrNewMemberLinks) {
		t.Fatalf("link limit = %v", err)
	}
	if err := policy.CheckPostSubmission(veteran, 1, "t", links); err != nil {
		t.Fatalf("existing member was limited: %v", err)
	}
	if err := policy.CheckPostModification(fresh, 1, "t", links); !errors.Is(err, ErrNewMemberLinks) {
		t.Fatalf("links added by an edit = %v", err)
	}

	testdb.Exec(t, db, prefix, "INSERT INTO {p}chat (to_uid, from_uid, message, timestamp) VALUES (?, ?, 'hi', ?)", veteran, fresh, now)
	if err := policy.CheckChatSubmission(fresh, veteran, 1, "again"); err != nil {
		t.Fatalf("an existing conversation was limited: %v", err)
	}
	if err := policy.CheckChatSubmission(fresh, 1, 1, "new"); !errors.Is(err, ErrNewMemberChat) {
		t.Fatalf("new partner limit = %v", err)
	}
	testdb.Exec(t, db, prefix, "INSERT INTO {p}chat (to_uid, from_uid, message, timestamp) VALUES (?, 1, 'admin asks first', ?)", fresh, now)
	if err := policy.CheckChatSubmission(fresh, 1, 1, "reply"); err != nil {
		t.Fatalf("a reply was limited: %v", err)
	}

	if err := policy.CheckTradeSubmission(fresh, 1); err != nil {
		t.Fatal(err)
	}
	postUid := testdb.Exec(t, db, prefix, "INSERT INTO {p}post (board_uid, user_uid, category_uid, title, submitted, status) VALUES (?, ?, ?, 'x', ?, -1)", boardUid, fresh, categoryUid, now)
	testdb.Exec(t, db, prefix, "INSERT INTO {p}trade (post_uid) VALUES (?)", postUid)
	if err := policy.CheckTradeSubmission(fresh, 1); !errors.Is(err, ErrNewMemberTrade) {
		t.Fatalf("a deleted listing reset the limit: %v", err)
	}
}

func TestChatFloodLimit(t *testing.T) {
	policy := NewNuboPolicyService(&repositories.Repository{SiteSetting: &fakeSiteSettingRepo{}})
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	policy.nowFn = func() time.Time { return now }
	for i := range chatFloodMax {
		if err := policy.CheckChatSubmission(7, 9, 1, "hello"); err != nil {
			t.Fatalf("message %d: %v", i, err)
		}
	}
	if err := policy.CheckChatSubmission(7, 9, 1, "hello"); !errors.Is(err, ErrChatFlood) {
		t.Fatalf("flood = %v", err)
	}
	if err := policy.CheckChatSubmission(8, 9, 1, "hello"); err != nil {
		t.Fatalf("another member was limited: %v", err)
	}
	now = now.Add(chatFloodWindow)
	if err := policy.CheckChatSubmission(7, 9, 1, "hello"); err != nil {
		t.Fatalf("limit did not expire: %v", err)
	}
}
