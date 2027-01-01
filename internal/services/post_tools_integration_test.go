package services

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

type postTools struct {
	*testing.T
	service *Service
	repos   *repositories.Repository
	board   uint
	other   uint
	form    models.EditorWriteParam
	users   map[string]uint
	exec    func(query string, args ...any)
	count   func(query string, args ...any) int
}

// uid 1은 시험 DB의 사이트 관리자다.
func newPostTools(t *testing.T) *postTools {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	tools := &postTools{T: t, service: NewService(repos), repos: repos, users: map[string]uint{}}
	var category uint
	tools.board, category = testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	tools.other, _ = testdb.Board(t, db, prefix, "archive", int(models.BOARD_BOARD))
	for _, name := range []string{"writer", "reader", "friend"} {
		tools.users[name] = testdb.User(t, db, prefix, name, 1, 1)
	}
	tools.form = models.EditorWriteParam{Context: t.Context(), BoardUid: tools.board, CategoryUid: category, UserUid: tools.users["writer"], Title: "title", Content: "<p>본문</p>"}
	tools.exec = func(query string, args ...any) { testdb.Exec(t, db, prefix, query, args...) }
	tools.count = func(query string, args ...any) int { return testdb.Count(t, db, prefix, query, args...) }
	return tools
}

func (p *postTools) must(err error) {
	p.Helper()
	if err != nil {
		p.Fatal(err)
	}
}

func (p *postTools) write(form models.EditorWriteParam) uint {
	p.Helper()
	uid, err := p.service.Board.WritePost(form)
	p.must(err)
	return uid
}

func (p *postTools) view(post uint, user uint) (models.BoardViewResult, error) {
	return p.service.Board.GetViewItem(models.BoardViewParam{BoardUid: p.board, PostUid: post, UserUid: user, LatestLimit: 5, Comments: 20})
}

func TestScrapFoldersMySQL(t *testing.T) {
	p := newPostTools(t)
	reader, scrap := p.users["reader"], p.service.Scrap
	first, second := p.write(p.form), p.write(p.form)
	folders, err := scrap.SaveFolder(models.ScrapFolderParam{UserUid: reader, Name: " 여행  사진 "})
	p.must(err)
	if len(folders) != 1 || folders[0].Name != "여행 사진" {
		t.Fatalf("folders = %+v", folders)
	}
	if _, err := scrap.SaveFolder(models.ScrapFolderParam{UserUid: reader, Name: "여행 사진"}); !errors.Is(err, ErrScrapFolderTaken) {
		t.Fatalf("same name: %v", err)
	}
	p.must(scrap.Save(models.ScrapParam{UserUid: reader, PostUid: first, FolderUid: folders[0].Uid, On: true}))
	p.must(scrap.Save(models.ScrapParam{UserUid: reader, PostUid: second, On: true}))
	if err := scrap.Save(models.ScrapParam{UserUid: p.users["friend"], PostUid: first, FolderUid: folders[0].Uid, On: true}); !errors.Is(err, repositories.ErrScrapFolder) {
		t.Fatalf("another member's folder: %v", err)
	}
	sizes := func(folder int) int {
		t.Helper()
		list, err := scrap.GetList(reader, folder, 1)
		p.must(err)
		return len(list.Items)
	}
	if sizes(-1) != 2 || sizes(0) != 1 || sizes(int(folders[0].Uid)) != 1 {
		t.Fatal("scraps are not in the right folders")
	}
	if view, err := p.view(first, reader); err != nil || !view.Scrapped {
		t.Fatalf("scrapped = %v, %v", view.Scrapped, err)
	}
	if view, err := p.view(first, p.users["friend"]); err != nil || view.Scrapped {
		t.Fatalf("someone else's scrap shows: %v, %v", view.Scrapped, err)
	}
	// 볼 수 없게 된 글은 목록에서 빠지고, 묶음을 없애도 스크랩은 남는다.
	p.exec("UPDATE {p}post SET status = ? WHERE uid = ?", models.CONTENT_SECRET, second)
	if sizes(-1) != 1 {
		t.Fatal("a post that became secret is still listed")
	}
	p.must(scrap.RemoveFolder(reader, folders[0].Uid))
	if sizes(0) != 1 {
		t.Fatal("removing a folder lost its scraps")
	}
	p.must(scrap.Save(models.ScrapParam{UserUid: reader, PostUid: first}))
	if sizes(-1) != 0 {
		t.Fatal("the scrap was not removed")
	}
}

func TestTrashAndBulkManageMySQL(t *testing.T) {
	p := newPostTools(t)
	const admin = 1
	reader := p.users["reader"]
	post := p.write(p.form)
	_, err := p.service.Comment.Write(models.CommentWriteParam{BoardUid: p.board, PostUid: post, UserUid: reader, Content: "<p>비밀 이야기</p>", IsSecret: ptr(true)})
	p.must(err)
	manage := func(user uint, action string, posts ...uint) (models.ManagePostsResult, error) {
		return p.service.Manage.Manage(models.ManagePostsParam{UserUid: user, BoardUid: p.board, PostUids: posts, Action: action, TargetBoardUid: p.other, Reason: "광고"})
	}
	if _, err := manage(reader, models.MANAGE_TRASH, post); !errors.Is(err, ErrManageDenied) {
		t.Fatalf("a member managed posts: %v", err)
	}
	if _, err := p.service.Manage.GetTrash(p.board, reader, 1); !errors.Is(err, ErrManageDenied) {
		t.Fatalf("a member saw the trash: %v", err)
	}
	result, err := manage(admin, models.MANAGE_TRASH, post, 999)
	p.must(err)
	if !slices.Equal(result.Done, []uint{post}) || result.Failed != 1 {
		t.Fatalf("result = %+v", result)
	}
	if _, err := p.view(post, reader); err == nil {
		t.Fatal("a post in the trash can still be read")
	}
	if p.count("SELECT COUNT(*) FROM {p}comment WHERE post_uid = ? AND status <> -1", post) != 0 {
		t.Fatal("comments of a post in the trash still show")
	}
	modify := models.EditorModifyParam{EditorWriteParam: p.form, PostUid: post}
	if err := p.service.Board.ModifyPost(modify); err == nil {
		t.Fatal("the author brought the post back by editing it")
	}
	trash, err := p.service.Manage.GetTrash(p.board, admin, 1)
	p.must(err)
	if trash.Total != 1 || trash.Items[0].Reason != "광고" || trash.Items[0].Writer != "writer" {
		t.Fatalf("trash = %+v", trash)
	}
	_, err = manage(admin, models.MANAGE_RESTORE, post)
	p.must(err)
	view, err := p.view(post, p.users["writer"])
	p.must(err)
	if view.Comments == nil || len(view.Comments.Comments) != 1 || view.Comments.Comments[0].Status != models.CONTENT_SECRET {
		t.Fatalf("restored comments = %+v", view.Comments)
	}

	// 기한이 지난 것만 아주 지운다.
	_, err = manage(admin, models.MANAGE_TRASH, post)
	p.must(err)
	p.must(p.service.Manage.PurgeExpired())
	if !p.repos.Manage.IsTrashed(post) {
		t.Fatal("removed before its time")
	}
	p.exec("UPDATE {p}post_trash SET removed = 1")
	p.must(p.service.Manage.PurgeExpired())
	if p.repos.Manage.IsTrashed(post) || p.count("SELECT COUNT(*) FROM {p}comment_trash") != 0 {
		t.Fatal("an expired post is still in the trash")
	}
	if result, err := manage(admin, models.MANAGE_RESTORE, post); err != nil || len(result.Done) != 0 {
		t.Fatalf("restored a post that is gone: %+v, %v", result, err)
	}

	moved, own := p.write(p.form), p.write(p.form)
	result, err = manage(admin, models.MANAGE_MOVE, moved)
	p.must(err)
	if len(result.Done) != 1 || !p.repos.BoardView.IsPostInBoard(moved, p.other) {
		t.Fatal("the post was not moved")
	}
	p.must(p.service.Board.RemovePost(p.board, own, p.users["writer"], ""))
	if p.repos.Manage.IsTrashed(own) {
		t.Fatal("a post removed by its author went to the trash")
	}
}

func TestPollMySQL(t *testing.T) {
	p := newPostTools(t)
	form := p.form
	form.Poll = &models.PollParam{Question: "점심 & 저녁", Choices: []string{"국수", "밥", " "}, Max: 1}
	post := p.write(form)
	poll := func(user uint) *models.Poll {
		t.Helper()
		view, err := p.view(post, user)
		p.must(err)
		return view.Poll
	}
	start := poll(0)
	if start == nil || start.Question != "점심 &amp; 저녁" || len(start.Choices) != 2 || len(start.Mine) != 0 {
		t.Fatalf("poll = %+v", start)
	}
	noodle, rice := start.Choices[0].Uid, start.Choices[1].Uid
	vote := func(user string, choices ...uint) error {
		_, _, err := p.service.PostExtra.Vote(models.PollVoteParam{UserUid: p.users[user], PostUid: post, Choices: choices})
		return err
	}
	if err := vote("reader", noodle, rice); !errors.Is(err, repositories.ErrPollChoices) {
		t.Fatalf("two choices: %v", err)
	}
	if err := vote("reader", 9999); !errors.Is(err, repositories.ErrPollChoices) {
		t.Fatalf("unknown choice: %v", err)
	}
	p.must(vote("reader", noodle))
	p.must(vote("friend", noodle))
	p.must(vote("reader", rice))
	now := poll(p.users["reader"])
	if now.Voters != 2 || now.Choices[0].Votes != 1 || now.Choices[1].Votes != 1 || !slices.Equal(now.Mine, []uint{rice}) {
		t.Fatalf("after votes = %+v", now)
	}

	// 표가 들어오면 보기는 그대로 두고 끝나는 때만 바꿀 수 있다.
	modify := models.EditorModifyParam{EditorWriteParam: form, PostUid: post}
	modify.Poll = &models.PollParam{Question: "점심 & 저녁", Choices: []string{"국수", "빵"}, Max: 1}
	if err := p.service.Board.ModifyPost(modify); !errors.Is(err, repositories.ErrPollStarted) {
		t.Fatalf("changed choices after votes: %v", err)
	}
	modify.Poll = &models.PollParam{Question: "점심 & 저녁", Choices: []string{"국수", "밥"}, Max: 1, Ends: uint64(time.Now().Add(-time.Minute).UnixMilli())}
	p.must(p.service.Board.ModifyPost(modify))
	if err := vote("friend", rice); !errors.Is(err, repositories.ErrPollClosed) {
		t.Fatalf("voted after the end: %v", err)
	}
	if closed := poll(0); !closed.Closed || closed.Voters != 2 {
		t.Fatalf("closed = %+v", closed)
	}
	modify.Poll = nil
	p.must(p.service.Board.ModifyPost(modify))
	if poll(0) == nil {
		t.Fatal("an app that does not know polls removed the poll")
	}
	modify.Poll = &models.PollParam{Remove: true}
	p.must(p.service.Board.ModifyPost(modify))
	if poll(0) != nil || p.count("SELECT COUNT(*) FROM {p}poll_vote") != 0 {
		t.Fatal("the poll was not removed")
	}
}

func TestBoardFieldsMySQL(t *testing.T) {
	p := newPostTools(t)
	save := func(fields ...models.BoardField) ([]models.BoardField, error) {
		return p.service.PostExtra.SaveBoardFields(models.BoardFieldsParam{BoardUid: p.board, Fields: fields})
	}
	fields, err := save(
		models.BoardField{Name: "지역", Kind: models.FIELD_SELECT, Options: []string{"서울", "부산 & 경남", "서울"}, Required: true},
		models.BoardField{Name: "누리집", Kind: models.FIELD_URL},
		models.BoardField{Name: "종류", Kind: models.FIELD_CHECKBOX, Options: []string{"가", "나", "다"}})
	p.must(err)
	if len(fields) != 3 || len(fields[0].Options) != 2 {
		t.Fatalf("fields = %+v", fields)
	}
	if _, err := save(models.BoardField{Name: "빈 목록", Kind: models.FIELD_SELECT}); !errors.Is(err, ErrBoardFields) {
		t.Fatalf("select without options: %v", err)
	}
	area, site, kinds := fields[0].Uid, fields[1].Uid, fields[2].Uid
	for name, wrong := range map[string]struct {
		values map[uint]string
		want   error
	}{
		"required": {map[uint]string{site: "https://example.com"}, ErrFieldRequired},
		"option":   {map[uint]string{area: "제주"}, ErrFieldValue},
		"link":     {map[uint]string{area: "서울", site: "javascript:alert(1)"}, ErrFieldValue},
	} {
		form := p.form
		form.Fields = &wrong.values
		if _, err := p.service.Board.WritePost(form); !errors.Is(err, wrong.want) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	form := p.form
	form.Fields = &map[uint]string{area: "부산 & 경남", kinds: "가\n다", 9999: "없는 항목"}
	post := p.write(form)
	read := func() map[string]string {
		t.Helper()
		view, err := p.view(post, 0)
		p.must(err)
		values := map[string]string{}
		for _, field := range view.Fields {
			values[field.Name] = field.Value
		}
		return values
	}
	if got := read(); len(got) != 2 || got["지역"] != "부산 &amp; 경남" || got["종류"] != "가\n다" {
		t.Fatalf("values = %+v", got)
	}
	// 이 항목을 모르는 앱은 필수 항목이 있어도 글을 쓸 수 있고, 고쳐도 적어 둔 값이 남는다.
	p.write(p.form)
	p.must(p.service.Board.ModifyPost(models.EditorModifyParam{EditorWriteParam: p.form, PostUid: post}))
	if len(read()) != 2 {
		t.Fatal("an app that does not know fields erased them")
	}
	form.Fields = &map[uint]string{area: "서울"}
	p.must(p.service.Board.ModifyPost(models.EditorModifyParam{EditorWriteParam: form, PostUid: post}))
	if got := read(); len(got) != 1 || got["지역"] != "서울" {
		t.Fatalf("after edit = %+v", got)
	}
	_, err = save(fields[1])
	p.must(err)
	if len(read()) != 0 {
		t.Fatal("values of a removed field are still shown")
	}
}

func TestMutedNotificationsMySQL(t *testing.T) {
	p := newPostTools(t)
	post := p.write(p.form)
	like := func(user string) {
		p.service.Noti.SaveNewNoti(models.InsertNotificationParam{ActionUserUid: p.users[user], TargetUserUid: p.users["writer"], NotiType: models.NOTI_LIKE_POST, PostUid: post})
	}
	saved := func() int {
		return p.count("SELECT COUNT(*) FROM {p}notification WHERE to_uid = ? AND type = ?", p.users["writer"], models.NOTI_LIKE_POST)
	}
	like("reader")
	if saved() != 1 {
		t.Fatal("the first notification is missing")
	}
	p.must(p.service.Noti.SaveSetting(p.users["writer"], models.NotiSetting{Muted: []uint{uint(models.NOTI_LIKE_POST)}}))
	like("friend")
	if saved() != 1 {
		t.Fatal("a muted notification arrived")
	}
	if err := p.service.Noti.SaveSetting(p.users["writer"], models.NotiSetting{Muted: []uint{uint(models.NOTI_KINDS)}}); err == nil {
		t.Fatal("an unknown type was saved")
	}
	p.must(p.service.Noti.SaveSetting(p.users["writer"], models.NotiSetting{}))
	like("friend")
	if saved() != 2 {
		t.Fatal("the notification did not come back")
	}
}
