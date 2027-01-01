package services

import (
	"errors"
	"strings"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

func TestSuggestionsMySQL(t *testing.T) {
	p := newPostTools(t)
	suggestions, reader, friend := p.service.Suggestion, p.users["reader"], p.users["friend"]
	form := models.SuggestionParam{UserUid: reader, Target: "/switches/목새축/", Title: " 목새축 ", Kind: models.SUGGESTION_NOTE,
		Content: "  <b>조용</b>합니다\r\n사무실에서 씁니다 ", Source: "https://example.com/a?b=1&c=2"}
	if _, err := suggestions.Save(form); !errors.Is(err, ErrSuggestionsOff) {
		t.Fatalf("suggestions must be off until the operator turns them on: %v", err)
	}
	p.must(suggestions.SetEnabled(true))
	sent, err := suggestions.Save(form)
	p.must(err)
	if sent.Target != "/switches/목새축" || sent.Title != "목새축" || sent.Content != "&lt;b&gt;조용&lt;/b&gt;합니다\n사무실에서 씁니다" ||
		sent.Status != models.SUGGESTION_PENDING || sent.User.Name != "reader" {
		t.Fatalf("saved = %+v", sent)
	}
	if got := p.count("SELECT COUNT(*) FROM {p}notification WHERE to_uid = ? AND type = ?", siteAdminUid, models.NOTI_SUGGESTION_NEW); got != 1 {
		t.Fatalf("the administrator got %d notices", got)
	}

	shown := func() models.SuggestionBoard {
		board, err := suggestions.GetBoard("/switches/목새축")
		p.must(err)
		return board
	}
	if board := shown(); !board.Enabled || len(board.Items) != 0 || len(board.Helpers) != 0 {
		t.Fatalf("a waiting suggestion was shown: %+v", board)
	}
	review := func(status models.SuggestionStatus, answer string) error {
		return suggestions.Review(models.SuggestionReviewParam{AdminUid: siteAdminUid, Uid: sent.Uid, Status: status, Answer: answer})
	}
	if err := review(models.SUGGESTION_DECLINED, " "); !errors.Is(err, ErrSuggestionAnswer) {
		t.Fatalf("declined without a reason: %v", err)
	}
	p.must(review(models.SUGGESTION_ACCEPTED, "고맙습니다"))
	if board := shown(); len(board.Items) != 1 || board.Items[0].User.UserUid != reader || board.Items[0].Answer != "" {
		t.Fatalf("accepted = %+v", board)
	}
	mine, err := suggestions.GetMine(reader)
	p.must(err)
	if len(mine) != 1 || mine[0].Answer != "고맙습니다" {
		t.Fatalf("mine = %+v", mine)
	}
	if others, err := suggestions.GetMine(friend); err != nil || len(others) != 0 {
		t.Fatalf("another member saw them: %+v %v", others, err)
	}
	p.must(review(models.SUGGESTION_APPLIED, ""))
	if board := shown(); len(board.Items) != 0 || len(board.Helpers) != 1 || board.Helpers[0].Name != "reader" {
		t.Fatalf("applied = %+v", board)
	}
	if got := p.count("SELECT COUNT(*) FROM {p}notification WHERE to_uid = ? AND type = ?", reader, models.NOTI_SUGGESTION_REVIEWED); got != 2 {
		t.Fatalf("the member got %d notices", got)
	}
	list, err := suggestions.GetList(models.SUGGESTION_APPLIED, 1)
	p.must(err)
	if list.Total != 1 || len(list.Items) != 1 {
		t.Fatalf("list = %+v", list)
	}

	// 꺼도 지우지 않고 감추기만 한다.
	p.must(suggestions.SetEnabled(false))
	if board := shown(); board.Enabled || len(board.Helpers) != 0 {
		t.Fatalf("shown while off: %+v", board)
	}
	p.must(suggestions.SetEnabled(true))

	for name, change := range map[string]func(*models.SuggestionParam){
		"다른 사이트 주소":   func(f *models.SuggestionParam) { f.Target = "//evil.example/a" },
		"역슬래시":        func(f *models.SuggestionParam) { f.Target = `/\evil.example` },
		"빗금 없는 주소":    func(f *models.SuggestionParam) { f.Target = "switches" },
		"빈 주소":        func(f *models.SuggestionParam) { f.Target = "/" },
		"제목 없음":       func(f *models.SuggestionParam) { f.Title = " " },
		"없는 종류":       func(f *models.SuggestionParam) { f.Kind = models.SUGGESTION_KINDS },
		"짧은 글":        func(f *models.SuggestionParam) { f.Content = " 네 " },
		"긴 글":         func(f *models.SuggestionParam) { f.Content = strings.Repeat("가", 1001) },
		"스크립트 출처":     func(f *models.SuggestionParam) { f.Source = "javascript:alert(1)" },
		"비밀번호가 든 출처":  func(f *models.SuggestionParam) { f.Source = "https://a:b@example.com" },
		"로그인하지 않은 사람": func(f *models.SuggestionParam) { f.UserUid = 0 },
	} {
		bad := form
		change(&bad)
		if _, err := suggestions.Save(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// 가장 길게 이스케이프되는 글자로 채워도 저장된다.
	long := form
	long.UserUid, long.Content, long.Title = friend, strings.Repeat("'", suggestionContentLimit), strings.Repeat("가", suggestionTitleLimit)
	if _, err := suggestions.Save(long); err != nil {
		t.Fatalf("longest suggestion: %v", err)
	}
	for i := 1; i < suggestionsPerDay; i++ {
		if _, err := suggestions.Save(form); err != nil {
			t.Fatalf("suggestion %d: %v", i+1, err)
		}
	}
	if _, err := suggestions.Save(form); !errors.Is(err, ErrSuggestionLimit) {
		t.Fatalf("over the daily limit: %v", err)
	}

	if err := suggestions.Remove(sent.Uid, friend); !errors.Is(err, repositories.ErrSuggestionNotFound) {
		t.Fatalf("removed someone else's suggestion: %v", err)
	}
	p.must(suggestions.Remove(sent.Uid, reader))
	if _, err := p.repos.User.DeleteAccount(reader); err != nil {
		t.Fatal(err)
	}
	if got := p.count("SELECT COUNT(*) FROM {p}suggestion WHERE user_uid = ?", reader); got != 0 {
		t.Fatalf("%d suggestions stayed after leaving", got)
	}
}

func TestStaffCanReviewSuggestionsOnlyWithTheMenuMySQL(t *testing.T) {
	p := newPostTools(t)
	staff, reader := p.service.Staff, p.users["reader"]
	if staff.CanOpen(reader, "/goapi/admin/suggestion/review") {
		t.Fatal("open to everyone")
	}
	p.must(staff.SaveStaff(models.StaffParam{UserUid: reader, Menus: []string{"Suggestion"}}))
	if !staff.CanOpen(reader, "/goapi/admin/suggestion/review") || staff.CanOpen(reader, "/goapi/admin/site/menu") {
		t.Fatal("the menu opens the wrong requests")
	}
}
