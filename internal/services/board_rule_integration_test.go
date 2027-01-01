package services

import (
	"errors"
	"mime/multipart"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

// 게시판 설정은 잠시 저장되므로 시험에서는 바꾼 뒤에 다시 읽게 한다.
func (p *postTools) rule(rule models.BoardRule) {
	p.Helper()
	p.ruleOf(p.board, rule)
}

func (p *postTools) ruleOf(board uint, rule models.BoardRule) {
	p.Helper()
	_, err := p.service.Rule.SaveRule(models.BoardRuleParam{BoardUid: board, Rule: rule})
	p.must(err)
	if got := p.service.Board.GetBoardConfig(board).Rule; got != rule {
		p.Fatalf("rule = %+v, want %+v", got, rule)
	}
}

func (p *postTools) list(user uint, change func(*models.BoardListParam)) models.BoardListResult {
	p.Helper()
	param := models.BoardListParam{BoardUid: p.board, UserUid: user, Page: 1, Limit: 20}
	if change != nil {
		change(&param)
	}
	list, err := p.service.Board.GetListItem(param)
	p.must(err)
	return list
}

func TestBoardLocksMySQL(t *testing.T) {
	p := newPostTools(t)
	writer, reader := p.users["writer"], p.users["reader"]
	post := p.write(p.form)
	edit := func(user uint) error {
		form := p.form
		form.UserUid = user
		return p.service.Board.ModifyPost(models.EditorModifyParam{EditorWriteParam: form, PostUid: post})
	}
	comment := func(user uint) uint {
		uid, err := p.service.Comment.Write(models.CommentWriteParam{BoardUid: p.board, PostUid: post, UserUid: user, Content: "<p>열 글자가 넘는 댓글입니다</p>"})
		p.must(err)
		return uid
	}
	p.rule(models.BoardRule{LockCommented: true})
	comment(writer)
	p.must(edit(writer)) // 자기 댓글만 있으면 고칠 수 있다.
	theirs := comment(reader)
	if err := edit(writer); !errors.Is(err, ErrPostCommented) {
		t.Fatalf("edit = %v", err)
	}
	if err := p.service.Board.RemovePost(p.board, post, writer, ""); !errors.Is(err, ErrPostCommented) {
		t.Fatalf("remove = %v", err)
	}
	if _, err := p.service.Board.LoadPost(p.board, post, writer, ""); !errors.Is(err, ErrPostCommented) {
		t.Fatalf("load = %v", err)
	}
	p.must(edit(1)) // 관리자는 고칠 수 있다.

	p.rule(models.BoardRule{LockDays: 7})
	p.must(edit(writer))
	p.exec("UPDATE {p}post SET submitted = ? WHERE uid = ?", time.Now().AddDate(0, 0, -8).UnixMilli(), post)
	if err := edit(writer); !errors.Is(err, ErrPostTooOld) {
		t.Fatalf("old edit = %v", err)
	}
	remove := models.CommentRemoveParam{BoardUid: p.board, RemoveTargetUid: theirs, UserUid: reader}
	p.exec("UPDATE {p}comment SET submitted = ? WHERE uid = ?", time.Now().AddDate(0, 0, -8).UnixMilli(), theirs)
	if err := p.service.Comment.Remove(remove); !errors.Is(err, ErrPostTooOld) {
		t.Fatalf("old comment = %v", err)
	}
	p.exec("UPDATE {p}comment SET submitted = ? WHERE uid = ?", time.Now().AddDate(0, 0, -6).UnixMilli(), theirs)
	p.must(p.service.Comment.Remove(remove))
}

func TestOwnPostsOnlyMySQL(t *testing.T) {
	p := newPostTools(t)
	writer, reader := p.users["writer"], p.users["reader"]
	before, trashed := p.write(p.form), p.write(p.form)
	p.must(p.service.Manage.TrashPost(trashed, 1))
	notice := p.form
	notice.UserUid, notice.IsNotice = 1, true
	guide := p.write(notice)
	p.rule(models.BoardRule{OwnOnly: true})
	theirs := p.form
	theirs.UserUid, theirs.Title = reader, "다른 회원의 문의"
	after := p.write(theirs)

	sort := func(param *models.BoardListParam) { param.Sort = models.BOARD_SORT_VIEWS }
	search := func(param *models.BoardListParam) { param.Keyword, param.Option = "문의", models.SEARCH_TITLE }
	for name, want := range map[string]struct {
		user  uint
		posts []uint
		found int
	}{"writer": {writer, []uint{before}, 0}, "reader": {reader, []uint{after}, 1}, "visitor": {0, nil, 0}, "admin": {1, []uint{after, before}, 1}} {
		for _, change := range []func(*models.BoardListParam){nil, sort} {
			list := p.list(want.user, change)
			if len(list.Posts) != len(want.posts) || list.TotalPostCount != uint(len(want.posts)) {
				t.Fatalf("%s sees %d of %d posts", name, len(list.Posts), list.TotalPostCount)
			}
			if change == nil && (len(list.Notices) != 1 || list.Notices[0].Uid != guide) {
				t.Fatalf("%s notices = %+v", name, list.Notices)
			}
		}
		if list := p.list(want.user, search); len(list.Posts) != want.found || list.TotalPostCount != uint(want.found) {
			t.Fatalf("%s found %d of %d", name, len(list.Posts), list.TotalPostCount)
		}
	}
	for _, user := range []uint{writer, 0} {
		if _, err := p.view(after, user); !errors.Is(err, ErrOwnPostsOnly) {
			t.Fatalf("another member's post: %v", err)
		}
	}
	if view, err := p.view(after, reader); err != nil || view.PrevPostUid+view.NextPostUid != 0 || view.Post.Status != models.CONTENT_SECRET {
		t.Fatalf("own post = %+v, %v", view.Post, err)
	}
	if _, err := p.view(guide, 0); err != nil {
		t.Fatalf("notice: %v", err)
	}
	// 휴지통에서 되살린 글도 남에게 드러나지 않는다.
	if _, err := p.repos.Manage.Restore(trashed); err != nil || p.count("SELECT COUNT(*) FROM {p}post WHERE board_uid = ? AND status = ?", p.board, models.CONTENT_NORMAL) != 0 {
		t.Fatal("a normal post is left on the board")
	}
}

func TestBoardSubmissionRulesMySQL(t *testing.T) {
	p := newPostTools(t)
	p.rule(models.BoardRule{AlwaysSecret: true, MinLength: 3, MaxLength: 5, MaxFiles: 1, MaxFileMb: 1})
	for content, want := range map[string]string{"<p>두자</p>": "content is shorter than 3 characters", "<p>여섯글자다요</p>": "content is longer than 5 characters"} {
		form := p.form
		form.Content = content
		if _, err := p.service.Board.WritePost(form); err == nil || err.Error() != want {
			t.Fatalf("%s: %v", content, err)
		}
		form.UserUid = 1
		p.write(form) // 관리자는 제한을 받지 않는다.
	}
	form := p.form
	form.Content = "<p>세글자</p>"
	for want, files := range map[string][]*multipart.FileHeader{
		"attached files must be 1MB or smaller": {{Size: 2 << 20}}, "only 1 files can be attached": {{Size: 1}, {Size: 1}},
	} {
		form.Files = files
		if _, err := p.service.Board.WritePost(form); err == nil || err.Error() != want {
			t.Fatalf("files: %v, want %s", err, want)
		}
	}
	form.Files = nil
	post := p.write(form)
	p.exec("INSERT INTO {p}file (board_uid, post_uid, name, path, timestamp) VALUES (?, ?, 'a', 'a', 1)", p.board, post)
	form.Files = []*multipart.FileHeader{{Size: 1}}
	if err := p.service.Board.ModifyPost(models.EditorModifyParam{EditorWriteParam: form, PostUid: post}); err == nil || err.Error() != "only 1 files can be attached" {
		t.Fatalf("one more file: %v", err)
	}
	if p.count("SELECT COUNT(*) FROM {p}post WHERE board_uid = ? AND status <> ?", p.board, models.CONTENT_SECRET) != 0 {
		t.Fatal("a post is not secret")
	}
	if _, err := p.service.Rule.SaveRule(models.BoardRuleParam{BoardUid: p.board, Rule: models.BoardRule{MinLength: 9, MaxLength: 5}}); !errors.Is(err, ErrRuleInvalid) {
		t.Fatalf("impossible lengths: %v", err)
	}

	// 비밀글만 두는 게시판으로 옮기거나 복사하면 비밀글이 된다.
	outside := p.form
	outside.BoardUid, outside.CategoryUid = p.other, uint(p.count("SELECT MIN(uid) FROM {p}board_category WHERE board_uid = ?", p.other))
	moved := p.write(outside)
	for _, action := range []string{models.MANAGE_COPY, models.MANAGE_MOVE} {
		result, err := p.service.Manage.Manage(models.ManagePostsParam{UserUid: 1, BoardUid: p.other, PostUids: []uint{moved}, Action: action, TargetBoardUid: p.board})
		if err != nil || len(result.Done) != 1 || p.count("SELECT COUNT(*) FROM {p}post WHERE board_uid = ? AND status <> ?", p.board, models.CONTENT_SECRET) != 0 {
			t.Fatalf("%s = %+v, %v", action, result, err)
		}
	}
}

func TestCopyBoardAndSortPostsMySQL(t *testing.T) {
	p := newPostTools(t)
	p.exec("INSERT INTO {p}board_category (board_uid, name, sort) VALUES (?, '질문', 9)", p.board)
	_, err := p.service.Draft.SaveTemplate(models.BoardTemplateParam{BoardUid: p.board, Content: "<p>기종:</p>"})
	p.must(err)
	saved, err := p.service.Rule.SaveRule(models.BoardRuleParam{BoardUid: p.board, Rule: models.BoardRule{LockDays: 3}, Header: "<p>안내</p><script>alert(1)</script>", Footer: "<p></p>"})
	p.must(err)
	if saved.Header != "<p>안내</p>" || saved.Footer != "" {
		t.Fatalf("notes = %q, %q", saved.Header, saved.Footer)
	}
	post := p.write(p.form)
	uid, err := p.service.Rule.CopyBoard(models.BoardCopyParam{BoardUid: p.board, Id: "talk_2", Name: "두 번째"})
	p.must(err)
	source, copied := p.service.Board.GetBoardConfig(p.board), p.service.Board.GetBoardConfig(uid)
	template, err := p.service.Draft.GetTemplate(uid)
	if err != nil || copied.Id != "talk_2" || copied.Name != "두 번째" || copied.Rule != source.Rule || copied.Header != source.Header || copied.Level != source.Level ||
		len(copied.Category) != 2 || copied.Category[1].Name != "질문" || template != "<p>기종:</p>" {
		t.Fatalf("copied = %+v, %q, %v", copied, template, err)
	}
	if p.count("SELECT COUNT(*) FROM {p}post WHERE board_uid = ?", uid) != 0 {
		t.Fatal("posts were copied")
	}
	for id, want := range map[string]error{"talk": ErrBoardTaken, "a b": ErrBoardCopy, "": ErrBoardCopy} {
		if _, err := p.service.Rule.CopyBoard(models.BoardCopyParam{BoardUid: p.board, Id: id, Name: "이름"}); !errors.Is(err, want) {
			t.Fatalf("id %q: %v", id, err)
		}
	}

	sort := models.ManagePostsParam{UserUid: 1, BoardUid: p.board, PostUids: []uint{post}, Action: models.MANAGE_SORT, CategoryUid: source.Category[1].Uid}
	result, err := p.service.Manage.Manage(sort)
	if err != nil || len(result.Done) != 1 || p.count("SELECT category_uid FROM {p}post WHERE uid = ?", post) != int(sort.CategoryUid) {
		t.Fatalf("sorted = %+v, %v", result, err)
	}
	sort.CategoryUid = copied.Category[0].Uid
	if _, err := p.service.Manage.Manage(sort); !errors.Is(err, repositories.ErrNoCategory) {
		t.Fatalf("category of another board: %v", err)
	}
	sort.UserUid = p.users["writer"]
	if _, err := p.service.Manage.Manage(sort); !errors.Is(err, ErrManageDenied) {
		t.Fatalf("by a member: %v", err)
	}
}
