package services

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sirini/goapi/pkg/models"
)

// 그룹 게시판의 글이 나올 수 있는 모든 곳을 열람자마다 확인한다. 새 모아 보기를 만들면 여기에도 더한다.
func TestGroupOnlyBoardIsInvisibleToOutsidersMySQL(t *testing.T) {
	p := newPostTools(t)
	groups, writer, member, outsider, manager := p.service.Groups, p.users["writer"], p.users["reader"], p.users["friend"], uint(0)
	p.exec("INSERT INTO {p}user (id, name, password, profile, level, point, signature, signup, signin, blocked) VALUES ('manager@example.test', 'manager', 'x', '', 1, 0, '', 1, 0, 0)")
	manager = uint(p.count("SELECT uid FROM {p}user WHERE name = 'manager'"))
	p.exec("UPDATE {p}board SET admin_uid = ? WHERE uid = ?", manager, p.board)
	// 레벨이 아무리 높아도 그룹이 아니면 들어오지 못한다.
	p.exec("UPDATE {p}user SET level = 255 WHERE uid = ?", outsider)

	form := p.form
	form.Title, form.Content, form.Tags = "모임 소식입니다", "<p>모임 본문입니다</p>", []string{"모임태그"}
	post := p.write(form)
	comment, err := p.service.Comment.Write(models.CommentWriteParam{BoardUid: p.board, PostUid: post, UserUid: writer, Content: "<p>모임 댓글입니다</p>"})
	p.must(err)
	for _, user := range []uint{member, outsider} {
		p.must(p.service.Scrap.Save(models.ScrapParam{UserUid: user, PostUid: post, On: true}))
		p.exec("INSERT INTO {p}post_reminder (user_uid, post_uid, remind_at) VALUES (?, ?, 99)", user, post)
	}
	p.exec("INSERT INTO {p}post_spotlight (post_uid, user_uid, created, ends) VALUES (?, ?, 1, 99999999999999)", post, manager)

	made, err := groups.SaveGroup(models.MemberGroup{Name: " 정회원  모임 ", Memo: "오래 함께한 분"})
	p.must(err)
	if len(made) != 1 || made[0].Name != "정회원 모임" {
		t.Fatalf("groups = %+v", made)
	}
	group := made[0].Uid
	p.must(groups.SetUsers(models.MemberGroupUserParam{GroupUid: group, Users: []uint{writer, member}, On: true}))

	search := func(option models.Search, keyword string) func(uint) bool {
		return func(user uint) bool {
			items, err := p.service.Home.GetLatestPosts(models.HomePostParam{UserUid: user, HomeLoadAllPostParam: models.HomeLoadAllPostParam{SinceUid: post + 1, Bunch: 10, Option: option, Keyword: keyword}})
			p.must(err)
			return slices.ContainsFunc(items, func(item models.BoardHomePostItem) bool { return item.Uid == post })
		}
	}
	feed := func(kind string, writerUid uint) func(uint) bool {
		return func(user uint) bool {
			list, err := p.service.Feed.GetFeed(user, models.FeedParam{Kind: kind, WriterUid: writerUid})
			p.must(err)
			return slices.ContainsFunc(list.Items, func(item models.FeedItem) bool { return item.PostUid == post })
		}
	}
	places := map[string]func(uint) bool{
		"첫 화면":  search(models.SEARCH_NONE, ""),
		"제목 검색": search(models.SEARCH_TITLE, "모임 소식"),
		"본문 검색": search(models.SEARCH_CONTENT, "모임 본문"),
		"댓글 검색": search(models.SEARCH_COMMENT, "모임 댓글"),
		"회원 검색": search(models.SEARCH_WRITER, "writer"),
		"태그 검색": search(models.SEARCH_TAG, "모임태그"),
		"새 글":   feed("posts", 0),
		"새 댓글":  feed("comments", 0),
		"회원의 글": feed("posts", writer),
		"글 보기":  func(user uint) bool { _, err := p.view(post, user); return err == nil },
		"목록": func(user uint) bool {
			_, err := p.service.Board.GetListItem(models.BoardListParam{BoardUid: p.board, UserUid: user, Page: 1, Limit: 10})
			return err == nil
		},
		"댓글 목록": func(user uint) bool {
			_, err := p.service.Comment.List(models.CommentListParam{BoardUid: p.board, PostUid: post, UserUid: user, Page: 1, Limit: 10})
			return err == nil
		},
		"프로필": func(user uint) bool {
			found := p.service.Board.GetLatestUserContents(writer, user, 5)
			if (len(found.Posts) > 0) != (len(found.Comments) > 0) {
				t.Errorf("profile shows only one kind to %d: %+v", user, found)
			}
			return len(found.Posts) > 0
		},
		"태그 목록": func(user uint) bool {
			tags, err := p.service.Board.GetRecentTags(p.board, user, 5)
			p.must(err)
			return len(tags) > 0
		},
		"비슷한 제목": func(user uint) bool {
			return len(p.service.Board.GetSuggestionTitles("모임", user, 5)) > 0
		},
		"다시 소개": func(user uint) bool {
			items, err := p.service.FollowUp.GetSpotlightPosts(user)
			p.must(err)
			return len(items) > 0
		},
		"글쓰기 설정": func(user uint) bool { return p.service.Board.GetEditorConfig(p.board, user).Config.Uid > 0 },
	}
	personal := map[string]func(uint) bool{
		"스크랩": func(user uint) bool {
			list, err := p.service.Scrap.GetList(user, -1, 1)
			p.must(err)
			return len(list.Items) > 0
		},
		"다시 보기": func(user uint) bool {
			items, err := p.service.FollowUp.GetReminders(user)
			p.must(err)
			return len(items) > 0
		},
	}
	expect := func(when string, seen map[uint]bool) {
		t.Helper()
		for name, visible := range places {
			for user, want := range seen {
				if got := visible(user); got != want {
					t.Errorf("%s: %s, user %d: got %v, want %v", when, name, user, got, want)
				}
			}
		}
	}
	everyone := map[uint]bool{0: true, outsider: true, member: true, manager: true, superAdminUid: true}
	expect("before", everyone)

	gate, err := groups.SaveGate(models.BoardGate{BoardUid: p.board, Scope: models.GATE_ENTER, Groups: []uint{group, group}})
	p.must(err)
	if !slices.Equal(gate.Groups, []uint{group}) {
		t.Fatalf("gate = %+v", gate)
	}
	expect("closed", map[uint]bool{0: false, outsider: false, member: true, manager: true, superAdminUid: true})
	for name, visible := range personal {
		if visible(outsider) || !visible(member) {
			t.Errorf("%s: outsider %v, member %v", name, visible(outsider), visible(member))
		}
	}
	if _, err := p.view(post, outsider); !errors.Is(err, ErrGroupOnly) {
		t.Fatalf("outsider: %v", err)
	}
	p.must(p.service.Site.SaveMenu(models.SiteMenu{Groups: []models.SiteMenuGroup{{Id: "boards", Boards: []models.SiteMenuBoard{{Id: "talk"}, {Id: "other"}}}}}))
	if menu := p.service.Site.PublicSettings()["siteMenu"]; strings.Contains(menu, "talk") || !strings.Contains(menu, "other") {
		t.Errorf("public menu = %s", menu)
	}
	links, err := p.service.Home.GetSidebarLinks()
	p.must(err)
	for _, link := range links {
		if slices.ContainsFunc(link.Boards, func(board models.HomeSidebarBoardResult) bool { return board.Id == "talk" }) {
			t.Error("a closed board is in the public menu")
		}
	}
	if boards := p.service.Auth.GetMyInfo(member).MemberBoards; len(boards) != 1 || boards[0].Id != "talk" || boards[0].Group == "" {
		t.Errorf("member's boards = %+v", boards)
	}
	if boards := p.service.Auth.GetMyInfo(outsider).MemberBoards; boards != nil {
		t.Errorf("outsider's boards = %+v", boards)
	}
	if sitemap, err := p.service.Home.GetSitemap(); err != nil || slices.ContainsFunc(sitemap.Boards, func(board models.SitemapBoard) bool { return board.Id == "talk" }) {
		t.Errorf("sitemap = %+v %v", sitemap, err)
	}
	form.UserUid = outsider
	if _, err := p.service.Board.WritePost(form); !errors.Is(err, ErrGroupOnly) {
		t.Errorf("outsider wrote: %v", err)
	}
	if _, err := p.service.Comment.Write(models.CommentWriteParam{BoardUid: p.board, PostUid: post, UserUid: outsider, Content: "<p>댓글입니다 열 글자</p>"}); !errors.Is(err, ErrGroupOnly) {
		t.Errorf("outsider commented: %v", err)
	}

	// 게시판 설정을 저장해도 닫힌 채로 있고, 새로 정한 레벨은 풀었을 때 쓰인다.
	config := p.service.Board.GetBoardConfig(p.board)
	p.must(groups.FillLevels(&config))
	if config.Level.List != 0 || config.Level.Write != 1 {
		t.Fatalf("original levels = %+v", config.Level)
	}
	modify := models.AdminBoardModifyParam{BoardUid: p.board}
	modify.Id, modify.Name, modify.GroupUid, modify.AdminUid, modify.Type, modify.RowCount, modify.Width = "talk", "talk", config.GroupUid, manager, config.Type, 20, 1000
	modify.LevelWrite, modify.LevelComment = 1, 1
	modify.LevelView = models.GROUP_ONLY_LEVEL
	if err := p.service.Admin.ModifyExistBoard(modify); !errors.Is(err, ErrBoardLevel) {
		t.Fatalf("level 254: %v", err)
	}
	modify.LevelView = 0
	p.must(p.service.Admin.ModifyExistBoard(modify))
	expect("after saving the board", map[uint]bool{0: false, outsider: false, member: true})
	if err := groups.CheckManager(outsider, p.board); !errors.Is(err, ErrGateManager) {
		t.Fatalf("an operator can change a closed board: %v", err)
	}
	if groups.CheckGroupManager(outsider, config.GroupUid) == nil || groups.CheckManager(outsider, p.other) != nil || groups.CheckManager(superAdminUid, p.board) != nil {
		t.Fatal("operators are not limited to open boards")
	}
	copied, err := p.service.Rule.CopyBoard(models.BoardCopyParam{BoardUid: p.board, Id: "copied", Name: "copied"})
	p.must(err)
	if gate, err := groups.GetGate(copied); err != nil || gate.Scope != models.GATE_ENTER || !slices.Equal(gate.Groups, []uint{group}) || groups.CanEnter(outsider, copied) {
		t.Fatalf("copied gate = %+v %v", gate, err)
	}

	// 그룹에서 빠지면 바로 닫히고, 전에 쓴 글도 고치지 못하며 새 소식도 받지 않는다.
	p.must(groups.SetUsers(models.MemberGroupUserParam{GroupUid: group, Users: []uint{writer}, On: false}))
	expect("after leaving", map[uint]bool{writer: false, member: true})
	change := models.EditorModifyParam{PostUid: post, EditorWriteParam: p.form}
	change.BoardUid, change.UserUid = p.board, writer
	if err := p.service.Board.ModifyPost(change); !errors.Is(err, ErrGroupOnly) {
		t.Errorf("modify after leaving: %v", err)
	}
	if _, err := p.service.Board.LoadPost(p.board, post, writer, ""); !errors.Is(err, ErrGroupOnly) {
		t.Errorf("load after leaving: %v", err)
	}
	if err := p.service.Comment.Modify(models.CommentModifyParam{ModifyTargetUid: comment, CommentWriteParam: models.CommentWriteParam{BoardUid: p.board, PostUid: post, UserUid: writer, Content: "<p>고친 댓글입니다</p>"}}); !errors.Is(err, ErrGroupOnly) {
		t.Errorf("modify a comment after leaving: %v", err)
	}
	before := p.count("SELECT COUNT(*) FROM {p}notification WHERE to_uid = ?", writer)
	_, err = p.service.Comment.Write(models.CommentWriteParam{BoardUid: p.board, PostUid: post, UserUid: member, Content: "<p>그룹 안의 댓글입니다</p>"})
	p.must(err)
	if after := p.count("SELECT COUNT(*) FROM {p}notification WHERE to_uid = ?", writer); after != before {
		t.Errorf("a former member was notified: %d -> %d", before, after)
	}

	// 쓰기만 맡기면 읽기는 누구나 한다.
	_, err = groups.SaveGate(models.BoardGate{BoardUid: p.board, Scope: models.GATE_WRITE, Groups: []uint{group}})
	p.must(err)
	expect("write only", everyone)
	if denied := p.service.Board.GetEditorConfig(p.board, outsider).WriteDenied; denied != ErrGroupOnly.Error() || p.service.Board.GetEditorConfig(p.board, member).WriteDenied != "" {
		t.Errorf("write denied = %q", denied)
	}
	if _, err := p.service.Board.WritePost(form); !errors.Is(err, ErrGroupOnly) {
		t.Errorf("outsider wrote: %v", err)
	}
	form.UserUid = member
	p.write(form)

	if _, err := groups.RemoveGroup(group); !errors.Is(err, ErrMemberGroupUsed) {
		t.Fatalf("a used group was removed: %v", err)
	}
	for _, board := range []uint{p.board, copied} {
		_, err = groups.SaveGate(models.BoardGate{BoardUid: board, Groups: []uint{group}})
		p.must(err)
	}
	if level := p.service.Board.GetBoardConfig(p.board).Level; level.List != 0 || level.Write != 1 || level.Comment != 1 {
		t.Fatalf("levels after opening = %+v", level)
	}
	expect("opened", everyone)
	if left, err := groups.RemoveGroup(group); err != nil || len(left) != 0 || p.count("SELECT COUNT(*) FROM {p}member_group_user") != 0 {
		t.Fatalf("left = %+v %v", left, err)
	}
}

func TestMemberGroupSettingsMySQL(t *testing.T) {
	p := newPostTools(t)
	groups, writer, reader := p.service.Groups, p.users["writer"], p.users["reader"]
	for _, bad := range []models.MemberGroup{{Name: " "}, {Name: strings.Repeat("가", 31)}, {Name: "a", Memo: strings.Repeat("가", 201)}, {Uid: 99, Name: "없는 그룹"}} {
		if _, err := groups.SaveGroup(bad); !errors.Is(err, ErrMemberGroup) {
			t.Errorf("%+v was accepted: %v", bad, err)
		}
	}
	_, err := groups.SaveGroup(models.MemberGroup{Name: "Alpha"})
	p.must(err)
	made, err := groups.SaveGroup(models.MemberGroup{Name: "<b>"})
	p.must(err)
	if len(made) != 2 || made[0].Name != "&lt;b&gt;" {
		t.Fatalf("groups = %+v", made)
	}
	if _, err := groups.SaveGroup(models.MemberGroup{Name: "alpha"}); !errors.Is(err, ErrMemberGroupName) {
		t.Fatalf("same name: %v", err)
	}
	first, second := made[0].Uid, made[1].Uid
	if mine, err := groups.SetUserGroups(models.UserMemberGroupParam{UserUid: writer, Groups: []uint{first, second, 999}}); err != nil || len(mine) != 2 {
		t.Fatalf("groups of a member = %v %v", mine, err)
	}
	p.exec("UPDATE {p}member_group_user SET added = 7")
	if mine, err := groups.SetUserGroups(models.UserMemberGroupParam{UserUid: writer, Groups: []uint{second}}); err != nil || !slices.Equal(mine, []uint{second}) {
		t.Fatalf("groups of a member = %v %v", mine, err)
	}
	if p.count("SELECT added FROM {p}member_group_user WHERE user_uid = ?", writer) != 7 {
		t.Error("the day of joining was lost")
	}
	p.must(groups.SetUsers(models.MemberGroupUserParam{GroupUid: second, Users: []uint{reader, 12345}, On: true}))
	if list, err := groups.GetUsers(second, "read", 1); err != nil || list.Total != 1 || list.Items[0].UserUid != reader {
		t.Fatalf("users = %+v %v", list, err)
	}
	for _, bad := range []models.BoardGate{{BoardUid: p.board, Scope: models.GATE_ENTER}, {BoardUid: p.board, Scope: 9, Groups: []uint{first}}, {BoardUid: p.board, Scope: models.GATE_WRITE, Groups: []uint{999}}, {BoardUid: 999, Scope: models.GATE_ENTER, Groups: []uint{first}}} {
		if _, err := groups.SaveGate(bad); !errors.Is(err, ErrBoardGate) {
			t.Errorf("%+v was accepted: %v", bad, err)
		}
	}
	_, err = p.repos.User.DeleteAccount(reader)
	p.must(err)
	if list, err := groups.GetUsers(second, "", 1); err != nil || list.Total != 1 {
		t.Fatalf("users after leaving the site = %+v %v", list, err)
	}
	// 게시판을 지우면 설정도 함께 지워진다.
	_, err = groups.SaveGate(models.BoardGate{BoardUid: p.other, Scope: models.GATE_ENTER, Groups: []uint{first}})
	p.must(err)
	p.must(p.service.Admin.RemoveBoard(p.other))
	if p.count("SELECT COUNT(*) FROM {p}board_gate")+p.count("SELECT COUNT(*) FROM {p}board_group") != 0 {
		t.Error("the gate of a removed board remains")
	}
}
