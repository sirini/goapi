package services

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func TestItemReviewMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	service := NewService(repos)
	one := testdb.User(t, db, prefix, "one", 1, 1)
	two := testdb.User(t, db, prefix, "two", 1, 1)
	three := testdb.User(t, db, prefix, "three", 1, 1)
	questions := []models.ItemQuestion{{Name: "쓰는 곳", Options: []string{"집", "회사 & 학교", "집"}}, {Name: "느낌", Options: []string{"부드러움", "단단함"}}}
	if err := service.Item.SaveKind(models.ItemKind{Name: "Camera", Attributes: []string{"Mount"}, Questions: questions}); err != nil {
		t.Fatal(err)
	}
	kinds, _ := service.Item.GetKinds()
	kind := kinds[len(kinds)-1]
	if len(kind.Questions) != 2 || !reflect.DeepEqual(kind.Questions[0].Options, []string{"집", "회사 &amp; 학교"}) {
		t.Fatalf("questions = %+v", kind.Questions)
	}
	// 질문을 모르는 이전 화면이 저장해도 질문은 남고, 빈 목록을 보내면 지운다.
	if err := service.Item.SaveKind(models.ItemKind{Uid: kind.Uid, Name: "Camera", Attributes: []string{"Mount"}}); err != nil {
		t.Fatal(err)
	}
	if kinds, _ = service.Item.GetKinds(); len(kinds[len(kinds)-1].Questions) != 2 {
		t.Fatal("an older admin screen removed the questions")
	}
	for name, bad := range map[string][]models.ItemQuestion{
		"no options": {{Name: "a"}}, "no name": {{Options: []string{"a"}}}, "same name": {{Name: "a", Options: []string{"1"}}, {Name: "a", Options: []string{"2"}}},
	} {
		if err := service.Item.SaveKind(models.ItemKind{Uid: kind.Uid, Name: "Camera", Questions: bad}); !errors.Is(err, ErrItemReviewInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	add := func(name string) models.Item {
		t.Helper()
		item, err := service.Item.SaveItem(models.ItemSaveParam{KindUid: kind.Uid, Brand: "Acme", Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	first, second := add("One"), add("Two")

	param := models.ItemReviewParam{ItemUid: first.Uid, UserUid: one, Satisfaction: 5, Bought: "2025-03", Detail: "  35mm\n렌즈 ", Reason: "작고 <가벼워서>", Good: "조용하다\r\n빠르다",
		Answers: []models.ItemQuestion{{Name: "느낌", Options: []string{"없는 답", "부드러움"}}, {Name: "쓰는 곳", Options: []string{"회사 & 학교"}}, {Name: "없는 질문", Options: []string{"집"}}}}
	saved, err := service.Item.SaveReview(param)
	wantAnswers := []models.ItemQuestion{{Name: "쓰는 곳", Options: []string{"회사 &amp; 학교"}}, {Name: "느낌", Options: []string{"부드러움"}}}
	if err != nil || saved.Detail != "35mm 렌즈" || saved.Reason != "작고 &lt;가벼워서&gt;" || saved.Good != "조용하다\n빠르다" || saved.Item.Slug != first.Slug ||
		saved.Pending || saved.Writer.UserUid != one || !reflect.DeepEqual(saved.Answers, wantAnswers) {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
	// 다시 저장하면 고친다.
	param.Status, param.Satisfaction, param.Answers = models.ITEM_REVIEW_PAST, 4, nil
	again, err := service.Item.SaveReview(param)
	if err != nil || again.Uid != saved.Uid || again.Status != models.ITEM_REVIEW_PAST || again.Satisfaction != 4 || len(again.Answers) != 0 || again.Created != saved.Created {
		t.Fatalf("edited = %+v, %v", again, err)
	}

	for name, change := range map[string]func(*models.ItemReviewParam){
		"guest":          func(p *models.ItemReviewParam) { p.UserUid = 0 },
		"missing item":   func(p *models.ItemReviewParam) { p.ItemUid = 999999 },
		"satisfaction":   func(p *models.ItemReviewParam) { p.Satisfaction = 6 },
		"status":         func(p *models.ItemReviewParam) { p.Status = 2 },
		"month":          func(p *models.ItemReviewParam) { p.Bought = "2025-13" },
		"future":         func(p *models.ItemReviewParam) { p.Bought = time.Now().AddDate(0, 3, 0).Format("2006-01") },
		"long detail":    func(p *models.ItemReviewParam) { p.Detail = strings.Repeat("가", 101) },
		"long reason":    func(p *models.ItemReviewParam) { p.Reason = strings.Repeat("가", 501) },
		"forbidden word": func(p *models.ItemReviewParam) { p.Bad = "<나쁜말>" },
	} {
		if name == "forbidden word" {
			if err := repos.SiteSetting.SetMany(map[string]string{settingForbiddenWords: "나쁜말"}); err != nil {
				t.Fatal(err)
			}
		}
		bad := param
		change(&bad)
		if _, err := service.Item.SaveReview(bad); err == nil {
			t.Errorf("%s was saved", name)
		}
	}
	// 특수문자가 가장 길게 바뀌는 후기도 저장된다.
	long := strings.Repeat("\"", models.MaxItemReviewText)
	if _, err := service.Item.SaveReview(models.ItemReviewParam{ItemUid: first.Uid, UserUid: two, Satisfaction: 2, Bought: "2024", Detail: strings.Repeat("'", 100), Reason: long, Good: long, Bad: long,
		Answers: []models.ItemQuestion{{Name: "쓰는 곳", Options: []string{"집", "회사 & 학교"}}}}); err != nil {
		t.Fatalf("longest escaped review: %v", err)
	}
	if _, err := service.Item.SaveReview(models.ItemReviewParam{ItemUid: second.Uid, UserUid: two}); err != nil {
		t.Fatal(err)
	}

	list := func(viewer uint, p models.ItemReviewListParam) models.ItemReviewListResult {
		t.Helper()
		result, err := service.Item.GetReviews(p, viewer)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	all := list(0, models.ItemReviewListParam{ItemUid: first.Uid})
	if all.Summary.Count != 2 || all.Summary.Using != 1 || all.Summary.Rated != 2 || all.Summary.Average != 3 || len(all.Items) != 2 || all.Items[0].Writer.UserUid != two ||
		len(all.Items[0].Answers[0].Options) != 2 || len(all.Summary.Answers) != 2 {
		t.Fatalf("item reviews = %+v", all)
	}
	if next := list(0, models.ItemReviewListParam{ItemUid: first.Uid, SinceUid: all.Items[0].Uid}); next.Summary.Count != 2 || len(next.Items) != 1 || next.Items[0].Uid != saved.Uid {
		t.Fatalf("next page = %+v", next)
	}
	if shelf := list(0, models.ItemReviewListParam{UserUid: two}); shelf.Summary.Count != 2 || shelf.Items[0].Item.Uid != second.Uid {
		t.Fatalf("shelf = %+v", shelf)
	}
	if same := list(0, models.ItemReviewListParam{KindUid: kind.Uid, Question: "쓰는 곳", Answer: "회사 & 학교"}); same.Summary.Count != 1 || same.Items[0].Writer.UserUid != two {
		t.Fatalf("same answer = %+v", same)
	}
	for _, p := range []models.ItemReviewListParam{{}, {KindUid: kind.Uid, Answer: "집"}} {
		if _, err := service.Item.GetReviews(p, 0); !errors.Is(err, ErrItemReviewInvalid) {
			t.Errorf("unbounded list %+v = %v", p, err)
		}
	}
	briefs, err := service.Item.GetReviewBriefs([]string{first.Slug, second.Slug, "missing", ""}, 0)
	if err != nil || len(briefs) != 2 {
		t.Fatalf("briefs = %+v, %v", briefs, err)
	}
	for _, brief := range briefs {
		if (brief.Slug == first.Slug) != (brief.Latest != nil) || brief.Slug == first.Slug && (brief.Count != 2 || brief.Average != 3 || brief.Latest.Writer.UserUid != two) {
			t.Fatalf("brief = %+v", brief)
		}
	}
	if own, err := service.Item.GetOwnReview(second.Uid, one); err != nil || own != nil {
		t.Fatalf("missing own review = %+v, %v", own, err)
	}

	// 차단한 회원의 후기는 목록과 개수에서 모두 빠진다.
	testdb.Exec(t, db, prefix, "INSERT INTO {p}user_black_list (user_uid, black_uid) VALUES (?, ?)", three, two)
	if seen := list(three, models.ItemReviewListParam{ItemUid: first.Uid}); seen.Summary.Count != 1 || len(seen.Items) != 1 || seen.Items[0].Uid != saved.Uid {
		t.Fatalf("blocked member's review was shown: %+v", seen)
	}

	// 승인 전 아이템은 요청한 회원만 후기를 쓰고 본다.
	requested, err := service.Item.RequestItem(models.ItemSaveParam{KindUid: kind.Uid, Name: "Mine", RequestedBy: three})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Item.SaveReview(models.ItemReviewParam{ItemUid: requested.Uid, UserUid: one}); !errors.Is(err, repositories.ErrItemNotFound) {
		t.Fatalf("someone else's requested item = %v", err)
	}
	if mine, err := service.Item.SaveReview(models.ItemReviewParam{ItemUid: requested.Uid, UserUid: three, Good: "좋다"}); err != nil || !mine.Pending {
		t.Fatalf("own requested item = %+v, %v", mine, err)
	}
	if list(three, models.ItemReviewListParam{UserUid: three}).Summary.Count != 1 || list(one, models.ItemReviewListParam{UserUid: three}).Summary.Count != 0 {
		t.Fatal("a requested item was shown to the wrong member")
	}

	// 신고는 다른 회원의 후기에만 할 수 있다.
	report := models.ContentReportParam{ActionUserUid: three, TargetType: models.REPORT_TARGET_ITEM_REVIEW, TargetUid: saved.Uid, Reason: models.REPORT_REASON_SPAM}
	if err := service.Moderation.ReportContent(report); err != nil {
		t.Fatal(err)
	}
	report.ActionUserUid = one
	if err := service.Moderation.ReportContent(report); !errors.Is(err, ErrReportTarget) {
		t.Fatalf("own review report = %v", err)
	}
	if n := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}report WHERE target_type = 5 AND to_uid = ? AND snapshot LIKE '%조용하다%'", one); n != 1 {
		t.Fatalf("report snapshot count = %d", n)
	}

	// 합치면 후기가 옮겨 가고, 둘 다 써 둔 회원은 남는 쪽을 쓴다.
	if err := service.Item.MergeItem(models.ItemMergeParam{FromUid: first.Uid, ToUid: second.Uid}); err != nil {
		t.Fatal(err)
	}
	if merged := list(0, models.ItemReviewListParam{ItemUid: second.Uid}); merged.Summary.Count != 2 {
		t.Fatalf("merged = %+v", merged)
	}
	if n := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}item_review_answer"); n != 0 {
		t.Fatalf("answers of a dropped review remain: %d", n)
	}

	if err := service.Item.RemoveReview(saved.Uid, two); !errors.Is(err, repositories.ErrItemReviewNotFound) {
		t.Fatalf("someone else removed a review: %v", err)
	}
	if err := service.Item.RemoveReview(saved.Uid, superAdminUid); err != nil {
		t.Fatal(err)
	}
	if _, err := repos.User.DeleteAccount(two); err != nil {
		t.Fatal(err)
	}
	if n := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}item_review WHERE user_uid <> ?", three); n != 0 {
		t.Fatalf("reviews remain after withdrawal: %d", n)
	}
}
