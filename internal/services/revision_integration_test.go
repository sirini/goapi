package services

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sirini/goapi/pkg/models"
)

func TestPostRevisionsMySQL(t *testing.T) {
	p := newPostTools(t)
	writer, reader := p.users["writer"], p.users["reader"]
	post := p.write(p.form)
	edit := func(user uint, title, content string) {
		t.Helper()
		form := p.form
		form.UserUid, form.Title, form.Content = user, title, content
		p.must(p.service.Board.ModifyPost(models.EditorModifyParam{EditorWriteParam: form, PostUid: post}))
	}
	param := func(user, revision uint) models.PostRevisionParam {
		return models.PostRevisionParam{UserUid: user, BoardUid: p.board, PostUid: post, RevisionUid: revision}
	}
	list := func() []models.PostRevision {
		t.Helper()
		items, err := p.service.Revision.GetRevisions(param(writer, 0))
		p.must(err)
		return items
	}
	edit(writer, "title", "<p>본문</p>")
	if len(list()) != 0 {
		t.Fatal("an edit that changed nothing was kept")
	}
	edit(writer, "둘째", "<p>본문</p>")
	edit(1, "셋째", "<p>관리자가 고침</p>")
	items := list()
	if len(items) != 2 || items[0].Title != "둘째" || items[0].Editor.UserUid != 1 || items[1].Title != "title" || items[1].Editor.UserUid != writer || items[1].Content != "" {
		t.Fatalf("revisions = %+v", items)
	}
	first := items[1].Uid
	for _, user := range []uint{reader, 0} {
		if _, err := p.service.Revision.GetRevisions(param(user, 0)); !errors.Is(err, ErrRevisionDenied) {
			t.Fatalf("list by %d: %v", user, err)
		}
		if _, err := p.service.Revision.GetRevision(param(user, first)); !errors.Is(err, ErrRevisionDenied) {
			t.Fatalf("load by %d: %v", user, err)
		}
		if err := p.service.Revision.Restore(param(user, first)); !errors.Is(err, ErrRevisionDenied) {
			t.Fatalf("restore by %d: %v", user, err)
		}
		if err := p.service.Revision.Remove(param(user, first)); !errors.Is(err, ErrRevisionDenied) {
			t.Fatalf("remove by %d: %v", user, err)
		}
	}
	// 다른 글의 기록 번호로는 읽을 수 없다.
	other := p.write(p.form)
	wrong := param(writer, first)
	wrong.PostUid = other
	if _, err := p.service.Revision.GetRevision(wrong); !errors.Is(err, ErrRevisionGone) {
		t.Fatalf("another post's revision: %v", err)
	}

	if found, err := p.service.Revision.GetRevision(param(writer, first)); err != nil || found.Content != "<p>본문</p>" {
		t.Fatalf("revision = %+v, %v", found, err)
	}
	p.must(p.service.Revision.Restore(param(writer, first)))
	view, err := p.view(post, writer)
	p.must(err)
	if view.Post.Title != "title" || view.Post.Content != "<p>본문</p>" || view.Post.Modified == 0 {
		t.Fatalf("restored = %q %q", view.Post.Title, view.Post.Content)
	}
	if items = list(); len(items) != 3 || items[0].Title != "셋째" {
		t.Fatalf("the replaced text was not kept: %+v", items)
	}
	p.must(p.service.Revision.Remove(param(writer, items[0].Uid)))
	if len(list()) != 2 {
		t.Fatal("the revision was not removed")
	}

	// 잠긴 글은 글쓴이가 되돌리거나 기록을 지우지 못한다.
	p.rule(models.BoardRule{LockDays: 1})
	p.exec("UPDATE {p}post SET submitted = 1 WHERE uid = ?", post)
	if err := p.service.Revision.Restore(param(writer, first)); !errors.Is(err, ErrPostTooOld) {
		t.Fatalf("locked restore: %v", err)
	}
	if err := p.service.Revision.Remove(param(writer, first)); !errors.Is(err, ErrPostTooOld) {
		t.Fatalf("locked remove: %v", err)
	}
	p.rule(models.BoardRule{})

	// 나중에 정한 금지어가 든 글로는 되돌리지 못한다.
	p.must(p.repos.SiteSetting.SetMany(map[string]string{settingForbiddenWords: "둘째"}))
	if err := p.service.Revision.Restore(param(writer, list()[0].Uid)); !errors.Is(err, ErrForbiddenWordDetected) {
		t.Fatalf("forbidden restore: %v", err)
	}
	p.must(p.repos.SiteSetting.SetMany(map[string]string{settingForbiddenWords: ""}))

	for i := range models.MaxPostRevisions + 5 {
		edit(writer, fmt.Sprintf("고침 %d", i), "<p>본문</p>")
	}
	if items = list(); len(items) != models.MaxPostRevisions || items[len(items)-1].Uid != first {
		t.Fatalf("kept %d revisions, oldest %d", len(items), items[len(items)-1].Uid)
	}
	p.must(p.service.Board.RemovePost(p.board, post, writer, ""))
	if p.count("SELECT COUNT(*) FROM {p}post_revision WHERE post_uid = ?", post) != 0 {
		t.Fatal("the history of an erased post is still stored")
	}
	if _, err := p.service.Revision.GetRevisions(param(writer, 0)); !errors.Is(err, ErrRevisionGone) {
		t.Fatalf("erased post: %v", err)
	}
}

func TestIpBlocksMySQL(t *testing.T) {
	p := newPostTools(t)
	const mine = "198.51.100.9"
	block := p.service.IpBlock
	save := func(address string, days uint) error {
		return block.Save(models.IpBlockParam{Address: address, Memo: " 광고 <b> ", Days: days}, 1, mine)
	}
	for address, want := range map[string]error{
		"": ErrIpBlockInvalid, "abc": ErrIpBlockInvalid, "1.2.3": ErrIpBlockInvalid, "1.*.3.4": ErrIpBlockInvalid, "127.0.0.1": ErrIpBlockInvalid, "::1": ErrIpBlockInvalid, "fe80::1%eth0": ErrIpBlockInvalid,
		"0.0.0.0/0": ErrIpBlockWide, "203.0.0.0/8": ErrIpBlockWide, "203.*.*.*": ErrIpBlockWide, "::/0": ErrIpBlockWide, "2001::/16": ErrIpBlockWide,
		mine: ErrIpBlockSelf, "198.51.100.*": ErrIpBlockSelf,
	} {
		if err := save(address, 7); !errors.Is(err, want) {
			t.Errorf("save %q = %v, want %v", address, err, want)
		}
	}
	p.must(save("203.0.113.7", 7))
	p.must(save("192.0.2.*", 0))
	p.must(save("2001:db8:1:2:3:4:5:6", 7))
	p.must(save("203.0.113.7", 30)) // 이미 막은 주소는 기한만 바꾼다.
	list, err := block.GetBlocks(mine)
	p.must(err)
	if len(list.Items) != 3 || list.Unknown || list.Current != mine {
		t.Fatalf("list = %+v", list)
	}
	addresses := map[string]models.IpBlock{}
	for _, item := range list.Items {
		addresses[item.Address] = item
	}
	if item := addresses["203.0.113.7/32"]; item.Memo != "광고 &lt;b&gt;" || item.Expires < item.Created+29*oneDayMillis {
		t.Fatalf("block = %+v", item)
	}
	if _, ok := addresses["2001:db8:1:2::/64"]; !ok {
		t.Fatalf("an IPv6 home was not blocked as a whole: %v", addresses)
	}
	for peer, want := range map[string]bool{
		"203.0.113.7": true, "::ffff:203.0.113.7": true, "203.0.113.8": false, "192.0.2.200": true, "2001:db8:1:2:ffff::9": true, "2001:db8:1:3::1": false, mine: false, "": false,
	} {
		if got := block.IsBlocked(peer); got != want {
			t.Errorf("IsBlocked(%q) = %v", peer, got)
		}
	}
	p.exec("UPDATE {p}ip_block SET expires = 1 WHERE address = '203.0.113.7/32'")
	p.must(block.Remove(addresses["192.0.2.0/24"].Uid))
	if err := block.Remove(99999); !errors.Is(err, ErrIpBlockGone) {
		t.Fatalf("remove a missing block: %v", err)
	}
	if block.IsBlocked("203.0.113.7") || block.IsBlocked("192.0.2.200") {
		t.Fatal("an expired or removed block still works")
	}
	if list, err = block.GetBlocks("127.0.0.1"); err != nil || !list.Unknown {
		t.Fatalf("a server that cannot tell visitors apart was not noticed: %+v, %v", list, err)
	}
}

func TestNameRulesMySQL(t *testing.T) {
	p := newPostTools(t)
	writer := p.users["writer"]
	rename := func(user uint, name string) error {
		t.Helper()
		if err := p.service.User.CheckRename(user, name); err != nil {
			return err
		}
		return p.service.User.ChangeUserInfo(models.UpdateUserInfoParam{UserUid: user, Name: name})
	}
	setting := func(names, days string) {
		t.Helper()
		p.must(p.repos.SiteSetting.SetMany(map[string]string{settingForbiddenNames: names, settingNameChangeDays: days}))
	}
	p.must(rename(writer, "첫째 이름"))
	setting("운영자, Admin\n관리자", "30")
	for _, name := range []string{"운영자", "운.영 자", "나는운영자다", "ADMIN7", "관리자"} {
		if err := p.service.Auth.CheckNameAllowed(name); !errors.Is(err, ErrForbiddenName) {
			t.Errorf("%q = %v", name, err)
		}
	}
	p.must(p.service.Auth.CheckNameAllowed("운영 좋아"))
	if err := rename(writer, "둘째"); err == nil || !strings.Contains(err.Error(), "changed again in 30 days") {
		t.Fatalf("second rename = %v", err)
	}
	p.must(rename(writer, "첫째 이름")) // 그대로면 서명 같은 다른 정보는 고칠 수 있다.
	if err := rename(p.users["reader"], "관리자"); !errors.Is(err, ErrForbiddenName) {
		t.Fatalf("forbidden rename = %v", err)
	}
	p.must(rename(p.users["reader"], "처음 바꿈")) // 가입한 뒤 처음 바꾸는 것은 기다리지 않는다.
	p.exec("UPDATE {p}user SET renamed = renamed - ? WHERE uid = ?", 30*oneDayMillis, writer)
	p.must(rename(writer, "둘째"))
	p.exec("UPDATE {p}user SET name = '운영자모임' WHERE uid = ?", writer)
	p.must(rename(writer, "운영자모임")) // 규칙보다 먼저 쓰던 이름은 그대로 둘 수 있다.
	p.must(rename(1, "운영자"))

	// 이 값을 모르는 이전 관리 화면이 저장해도 그대로 남는다.
	policy, err := p.service.Policy.UpdatePolicy(models.CommunityPolicyParam{LevelThresholds: defaultLevelThresholdString()})
	p.must(err)
	if policy.NameChangeDays != 30 || !strings.Contains(policy.ForbiddenNames, "운영자") {
		t.Fatalf("policy = %+v", policy.NamePolicy)
	}
}
