package services

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/sirini/goapi/pkg/models"
)

func TestSitePagesMenuAndPopupsMySQL(t *testing.T) {
	p := newPostTools(t)
	site := p.service.Site
	page, err := site.SavePage(models.SitePage{Slug: "about", Title: "소개 & 안내", Content: `<h2>우리는</h2><script>alert(1)</script><p>본문</p>`, Hidden: true})
	p.must(err)
	if strings.Contains(page.Content, "script") || page.Title != "소개 &amp; 안내" {
		t.Fatalf("page = %+v", page)
	}
	if _, err := site.GetPage("about", false); !errors.Is(err, ErrSitePageGone) {
		t.Fatalf("a hidden page was shown: %v", err)
	}
	if _, err := site.GetPage("about", true); err != nil {
		t.Fatal(err)
	}
	if map1, err := p.service.Home.GetSitemap(); err != nil || len(map1.Pages) != 0 {
		t.Fatalf("hidden page in the sitemap: %+v %v", map1.Pages, err)
	}
	page.Hidden, page.Title = false, "소개"
	page, err = site.SavePage(page)
	p.must(err)
	if map1, err := p.service.Home.GetSitemap(); err != nil || len(map1.Pages) != 1 || map1.Pages[0].Slug != "about" {
		t.Fatalf("sitemap pages = %+v %v", map1.Pages, err)
	}
	if _, err := site.SavePage(models.SitePage{Slug: "about", Title: "또 소개"}); err == nil {
		t.Fatal("two pages share an address")
	}
	for _, bad := range []models.SitePage{{Slug: "../x", Title: "a"}, {Slug: "About", Title: "a"}, {Slug: "ok", Title: " "}, {Slug: "ok", Title: "a", Content: strings.Repeat("가", 70_000)}} {
		if _, err := site.SavePage(bad); !errors.Is(err, ErrSitePage) {
			t.Fatalf("%q was accepted: %v", bad.Slug, err)
		}
	}
	p.must(site.RemovePage(page.Uid))
	if err := site.RemovePage(page.Uid); !errors.Is(err, ErrSitePageGone) {
		t.Fatalf("removing twice: %v", err)
	}

	for url, want := range map[string]bool{"/page/about": true, "https://example.com/a?b=1": true, "//evil.example": false, "javascript:alert(1)": false,
		"https://user:pw@example.com": false, `/\evil.example`: false, "mailto:a@example.com": false, "": false} {
		err := site.SaveMenu(models.SiteMenu{Links: []models.SiteMenuLink{{Key: "link:1", Label: "바깥", Url: url}}})
		if (err == nil) != want {
			t.Errorf("menu link %q: %v", url, err)
		}
	}
	p.must(site.SaveMenu(models.SiteMenu{Groups: []models.SiteMenuGroup{{Id: "g", Label: "모임", Boards: []models.SiteMenuBoard{{Id: "talk", Hidden: true}}}}, Links: []models.SiteMenuLink{{Key: "items", Hidden: true, Url: "javascript:x"}}}))
	if menu := site.PublicSettings()["siteMenu"]; !strings.Contains(menu, `"talk","hidden":true`) || strings.Contains(menu, "javascript") {
		t.Fatalf("menu = %s", menu)
	}

	now := uint64(p.service.Site.(*NuboSiteService).now().UnixMilli())
	saved, err := site.SavePopups([]models.SitePopup{
		{Uid: 1, Title: "지금", Content: "<p>점검</p><script>x</script>", Enabled: true},
		{Uid: 1, Title: "끝남", Content: "<p>x</p>", Enabled: true, Starts: 1, Ends: now - 1},
		{Title: "앞으로", Content: "<p>x</p>", Enabled: true, Starts: now + 60_000},
		{Title: "꺼짐", Content: "<p>x</p>"},
	})
	p.must(err)
	if saved[0].Uid == saved[1].Uid || saved[2].Uid == saved[3].Uid || strings.Contains(saved[0].Content, "script") {
		t.Fatalf("popups = %+v", saved)
	}
	shown := site.PublicSettings()["sitePopups"]
	if !strings.Contains(shown, "지금") || strings.Contains(shown, "끝남") || strings.Contains(shown, "앞으로") || strings.Contains(shown, "꺼짐") {
		t.Fatalf("shown popups = %s", shown)
	}
	if _, err := site.SavePopups([]models.SitePopup{{Title: "a", Content: "<p>x</p>", Starts: 5, Ends: 4}}); !errors.Is(err, ErrSitePopup) {
		t.Fatalf("a window that ends before it starts: %v", err)
	}
}

func TestStaffMySQL(t *testing.T) {
	p := newPostTools(t)
	staff, writer, reader := p.service.Staff, p.users["writer"], p.users["reader"]
	allowed := func(path string) bool { return staff.CanOpen(writer, "/goapi/admin/"+path) }
	if allowed("user/list") {
		t.Fatal("an ordinary member opened the member list")
	}
	p.must(staff.SaveStaff(models.StaffParam{UserUid: writer, Menus: []string{"User", "Site", "User"}}))
	for path, want := range map[string]bool{"user/list": true, "USER/List/": true, "user/consent/3": true, "user/consent/3/x": false, "site/page": true, "report/sanction": true,
		"user/remove": false, "user/Remove": false, "user/export": false, "USER/EXPORT": false, "user/withdrawn": false, "user/withdrawn/3": false, "user/lists": false,
		"board/load": false, "report/resolve": false, "system/policy": false, "system/legal": false, "staff": false, "ai/settings": false, "mail/campaign": false, "skin/setting": false, "": false} {
		if allowed(path) != want {
			t.Errorf("%s: allowed = %v", path, !want)
		}
	}
	if menus := p.service.Auth.GetMyInfo(writer).AdminMenus; !slices.Equal(menus, []string{"User", "Site"}) {
		t.Fatalf("menus = %v", menus)
	}
	if p.service.Auth.GetMyInfo(reader).AdminMenus != nil {
		t.Fatal("an ordinary member has admin menus")
	}
	// 스스로나 다른 운영자, 최고 관리자는 건드리지 못한다.
	p.must(staff.SaveStaff(models.StaffParam{UserUid: p.users["friend"], Menus: []string{"Report"}}))
	for target, want := range map[uint]error{1: ErrStaffTarget, writer: ErrStaffTarget, p.users["friend"]: ErrStaffTarget, reader: nil} {
		if err := staff.CanManage(writer, target); !errors.Is(err, want) {
			t.Errorf("manage %d: %v", target, err)
		}
		if err := p.service.User.ChangeUserPermission(writer, models.UserPermissionManageParam{UserUid: target, UserPermissionResult: models.UserPermissionResult{WritePost: true}, Login: true}); !errors.Is(err, want) {
			t.Errorf("permission of %d: %v", target, err)
		}
	}
	if err := p.service.User.ChangeUserPermission(reader, models.UserPermissionManageParam{UserUid: writer}); err == nil {
		t.Fatal("an ordinary member changed permissions")
	}
	if err := p.service.User.ChangeUserPermission(p.users["friend"], models.UserPermissionManageParam{UserUid: reader}); err == nil {
		t.Fatal("a member without the member menu changed permissions")
	}
	for _, bad := range []models.StaffParam{{UserUid: reader, Menus: []string{"System"}}, {UserUid: 1, Menus: []string{"User"}}, {UserUid: 9999, Menus: []string{"User"}}} {
		if staff.SaveStaff(bad) == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
	p.exec("UPDATE {p}user SET blocked = 1 WHERE uid = ?", p.users["friend"])
	if list, err := staff.GetStaff(); err != nil || len(list) != 1 {
		t.Fatalf("staff = %+v %v", list, err)
	}
	p.must(staff.SaveStaff(models.StaffParam{UserUid: writer}))
	if allowed("user/list") {
		t.Fatal("menus stayed after they were taken back")
	}
}

func TestMemberWorkbookMySQL(t *testing.T) {
	p := newPostTools(t)
	p.exec("UPDATE {p}user SET name = '=1+1 &lt;b&gt;' WHERE uid = ?", p.users["writer"])
	p.exec("INSERT INTO {p}user_consent (user_uid, kind, granted, created) VALUES (?, 'newsletter', 1, 1), (?, 'newsletter', 0, 2)", p.users["writer"], p.users["writer"])
	file := bytes.Buffer{}
	p.must(p.service.ExportMembers(&file))
	archive, err := zip.NewReader(bytes.NewReader(file.Bytes()), int64(file.Len()))
	p.must(err)
	sheet, err := archive.Open("xl/worksheets/sheet1.xml")
	p.must(err)
	raw, err := io.ReadAll(sheet)
	p.must(err)
	text := string(raw)
	if strings.Count(text, "<row>") != p.count("SELECT COUNT(*) FROM {p}user WHERE id <> ''")+1 || !strings.Contains(text, `<t xml:space="preserve">=1+1 &lt;b&gt;</t>`) || strings.Contains(text, "<f>") {
		t.Fatalf("sheet = %s", text)
	}
	if strings.Contains(text, ">예<") {
		t.Fatal("a member who opted out is listed as subscribed")
	}
}

type mailBox struct{ sent []models.MailMessage }

func (*mailBox) Configured() bool          { return true }
func (*mailBox) Status() models.MailStatus { return models.MailStatus{} }
func (m *mailBox) Send(message models.MailMessage) (models.MailDelivery, error) {
	m.sent = append(m.sent, message)
	return models.MailDelivery{}, nil
}

func TestManagerMailMySQL(t *testing.T) {
	p := newPostTools(t)
	box := &mailBox{}
	board := p.service.Board.(*NuboBoardService)
	board.managers.mailer, board.managers.run = box, func(send func()) { send() }
	p.exec("UPDATE {p}board SET admin_uid = ? WHERE uid = ?", p.users["friend"], p.board)
	p.exec("UPDATE {p}user SET id = 'friend@example.com' WHERE uid = ?", p.users["friend"])
	p.write(p.form)
	if len(box.sent) != 0 {
		t.Fatal("mail went out without being switched on")
	}
	_, err := p.service.Rule.SaveRule(models.BoardRuleParam{BoardUid: p.board, Rule: models.BoardRule{MailNewPost: true}})
	p.must(err)
	form := p.form
	form.Title = "새 질문"
	p.write(form)
	if len(box.sent) != 1 || box.sent[0].To != "friend@example.com" || !strings.Contains(box.sent[0].Text, "새 질문") {
		t.Fatalf("sent = %+v", box.sent)
	}
	form.IsSecret, form.Title = true, "숨긴 제목"
	p.write(form)
	if len(box.sent) != 2 || strings.Contains(box.sent[1].Text+box.sent[1].HTML, "숨긴 제목") {
		t.Fatal("a secret post was written in the mail")
	}
	form.UserUid = p.users["friend"]
	p.write(form)
	if len(box.sent) != 2 {
		t.Fatal("the manager got mail about their own post")
	}
	form.UserUid = p.users["writer"]
	for range managerMailPerHour + 5 {
		board.managers.OnPostCreated(form, 1)
	}
	if len(box.sent) != managerMailPerHour {
		t.Fatalf("sent %d mails in an hour", len(box.sent))
	}
}
