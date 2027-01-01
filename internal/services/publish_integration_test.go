package services

import (
	"errors"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

func TestScheduledPublishingMySQL(t *testing.T) {
	p := newPostTools(t)
	writer, reader := p.users["writer"], p.users["reader"]
	publish := p.service.Publish.(*NuboPublishService)
	now := publish.now()
	publish.now = func() uint64 { return now }
	save := func(user uint, data string) uint {
		t.Helper()
		draft, err := p.service.Draft.SaveDraft(models.PostDraftParam{UserUid: user, BoardUid: p.board, Title: "예약", Data: data})
		p.must(err)
		return draft.Uid
	}
	good := `{"title":"예약한 글 <b>","content":"<p>본문</p><p></p><script>x</script>","tags":["바다","산"],"summary":"  짧은   소개 <i> ","cover":"/upload/images/2027/01/01/0000000a-w1024.webp","categoryUid":0,"items":[],"fields":{}}`
	first := save(writer, good)

	for name, param := range map[string]models.PublishDraftParam{
		"past time":      {Uid: first, UserUid: writer, PublishAt: now - 1},
		"too far":        {Uid: first, UserUid: writer, PublishAt: now + 400*oneDayMillis},
		"another member": {Uid: first, UserUid: reader, PublishAt: now + 1000},
	} {
		if err := publish.Schedule(param); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := publish.Schedule(models.PublishDraftParam{Uid: save(writer, `{"title":"","content":""}`), UserUid: writer, PublishAt: now + 1000}); err == nil {
		t.Error("an empty draft was scheduled")
	}
	p.must(publish.Schedule(models.PublishDraftParam{Uid: first, UserUid: writer, PublishAt: now + 1000}))

	p.must(publish.PublishDue())
	if _, err := p.service.Draft.GetDraft(writer, first); err != nil {
		t.Fatalf("published too early: %v", err)
	}
	now += 2000
	p.must(publish.PublishDue())
	p.must(publish.PublishDue())
	if _, err := p.service.Draft.GetDraft(writer, first); !errors.Is(err, repositories.ErrDraftGone) {
		t.Fatalf("the published draft remains: %v", err)
	}
	var count int
	var uid uint
	count = p.count("SELECT COUNT(*) FROM {p}post WHERE title LIKE ?", "예약한 글%")
	uid = uint(p.count("SELECT MAX(uid) FROM {p}post"))
	post, err := p.repos.BoardView.GetPostItem(uid, writer)
	p.must(err)
	if count != 1 || post.Title != "예약한 글 &lt;b&gt;" || post.Content != "<p>본문</p><p>\u00a0</p>" || post.Writer.UserUid != writer ||
		post.Summary != "짧은 소개 &lt;i&gt;" || post.Cover != "/upload/images/2027/01/01/0000000a-w1024.webp" {
		t.Fatalf("published %d posts, last = %+v", count, post)
	}
	if tags := p.repos.BoardView.GetTags(uid); len(tags) != 2 {
		t.Fatalf("tags = %+v", tags)
	}

	// 예약한 뒤에 글을 비우면 올리지 않고 까닭을 남긴다.
	second := save(writer, good)
	p.must(publish.Schedule(models.PublishDraftParam{Uid: second, UserUid: writer, PublishAt: now + 1000}))
	_, err = p.service.Draft.SaveDraft(models.PostDraftParam{Uid: second, UserUid: writer, BoardUid: p.board, Data: `{"title":"제목만","content":""}`})
	p.must(err)
	now += 2000
	p.must(publish.PublishDue())
	if draft, err := p.service.Draft.GetDraft(writer, second); err != nil || draft.PublishAt != 0 || draft.PublishError == "" || draft.PublishError == publishInterrupted {
		t.Fatalf("failed draft = %+v, %v", draft, err)
	}

	// 요약과 표지를 모르는 앱이 고치면 그대로 두고, 비워서 보내면 지운다.
	modify := models.EditorModifyParam{PostUid: uid, EditorWriteParam: models.EditorWriteParam{BoardUid: p.board, UserUid: writer, Title: "고친 글", Content: "<p>고침</p>", Tags: []string{"바다"}}}
	p.must(p.service.Board.ModifyPost(modify))
	if post, _ := p.repos.BoardView.GetPostItem(uid, writer); post.Summary == "" || post.Cover == "" {
		t.Fatalf("meta was lost: %+v", post)
	}
	covers, err := p.repos.Home.(repositories.HomeBatchEnricher).GetCoverImagesBatch([]uint{uid})
	if err != nil || covers[uid] == "" {
		t.Fatalf("covers = %v, %v", covers, err)
	}
	similar, err := p.repos.BoardView.FindSimilarPosts(p.board, 0, []uint{p.repos.BoardView.GetTags(uid)[0].Uid}, 3)
	if err != nil || len(similar) != 1 || similar[0].Uid != uid || similar[0].Cover == "" {
		t.Fatalf("similar = %+v, %v", similar, err)
	}
	modify.Meta = &models.PostMeta{}
	p.must(p.service.Board.ModifyPost(modify))
	if post, _ := p.repos.BoardView.GetPostItem(uid, writer); post.Summary != "" || post.Cover != "" {
		t.Fatalf("meta remains: %+v", post)
	}
}

// 요약은 본문에서 나온 글이므로 본문을 볼 수 없는 사람에게 보내지 않는다.
func TestSecretPostHidesSummaryMySQL(t *testing.T) {
	p := newPostTools(t)
	p.form.IsSecret = true
	p.form.Meta = &models.PostMeta{Summary: "비밀 요약", Cover: "/upload/images/2027/01/01/0000000a-w1024.webp"}
	uid := p.write(p.form)
	for name, user := range map[string]uint{"guest": 0, "reader": p.users["reader"]} {
		if result, err := p.view(uid, user); err == nil && (result.Post.Summary != "" || result.Post.Cover != "") {
			t.Errorf("%s can read the summary of a secret post: %+v", name, result.Post)
		}
	}
	if result, err := p.view(uid, p.users["writer"]); err != nil || result.Post.Summary != "비밀 요약" {
		t.Errorf("the writer lost the summary: %+v, %v", result.Post, err)
	}
	items := []models.BoardListItem{{}, {}}
	for i := range items {
		items[i].Content, items[i].Summary = "본문", "요약"
	}
	items[0].Status = models.CONTENT_SECRET
	protectListItems(items, 0, false, false)
	if items[0].Summary != "" || items[1].Summary != "" {
		t.Errorf("summaries remain: %+v", items)
	}
}

func TestScheduledPostsFollowPresentRulesMySQL(t *testing.T) {
	p := newPostTools(t)
	writer := p.users["writer"]
	publish := p.service.Publish.(*NuboPublishService)
	now := publish.now()
	publish.now = func() uint64 { return now }
	schedule := func() uint {
		t.Helper()
		draft, err := p.service.Draft.SaveDraft(models.PostDraftParam{UserUid: writer, BoardUid: p.board, Title: "예약", Data: `{"title":"예약한 글","content":"<p>본문</p>","tags":[],"items":[{"uid":0}]}`})
		p.must(err)
		p.must(publish.Schedule(models.PublishDraftParam{Uid: draft.Uid, UserUid: writer, PublishAt: now + 1000}))
		now += 2000
		return draft.Uid
	}
	refused := func(name string, uid uint) {
		t.Helper()
		p.must(publish.PublishDue())
		draft, err := p.service.Draft.GetDraft(writer, uid)
		if err != nil || draft.PublishAt != 0 || draft.PublishError == "" || draft.PublishError == publishInterrupted || p.count("SELECT COUNT(*) FROM {p}post") != 0 {
			t.Fatalf("%s: %+v, %v", name, draft, err)
		}
	}

	uid := schedule()
	// 이어 쓰면서 저장해도 예약은 남고, 화면이 그것을 안다.
	if saved, err := p.service.Draft.SaveDraft(models.PostDraftParam{Uid: uid, UserUid: writer, BoardUid: p.board, Data: `{"title":"예약한 글","content":"<p>고침</p>"}`}); err != nil || saved.PublishAt != now-1000 {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
	p.exec("UPDATE {p}user SET blocked = 1 WHERE uid = ?", writer)
	refused("a blocked member", uid)
	p.exec("UPDATE {p}user SET blocked = 0 WHERE uid = ?", writer)

	uid = schedule()
	_, err := p.service.PostExtra.SaveBoardFields(models.BoardFieldsParam{BoardUid: p.board, Fields: []models.BoardField{{Name: "기종", Kind: models.FIELD_TEXT, Required: true}}})
	p.must(err)
	refused("a new required field", uid)

	// 올리는 도중에 서버가 멈춘 글은 한 번만 알린다.
	p.exec("UPDATE {p}post_draft SET publish_error = ? WHERE uid = ?", publishInterrupted, uid)
	before := p.count("SELECT COUNT(*) FROM {p}notification WHERE to_uid = ?", writer)
	p.must(publish.ReportInterrupted())
	p.must(publish.ReportInterrupted())
	if after := p.count("SELECT COUNT(*) FROM {p}notification WHERE to_uid = ?", writer); after != before+1 {
		t.Fatalf("reported %d times", after-before)
	}
}
