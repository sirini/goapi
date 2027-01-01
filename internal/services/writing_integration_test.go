package services

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

func TestDraftsAndTemplateMySQL(t *testing.T) {
	p := newPostTools(t)
	writer, reader, drafts := p.users["writer"], p.users["reader"], p.service.Draft
	param := models.PostDraftParam{UserUid: writer, BoardUid: p.board, Title: " 쓰다  만 <글> ", Data: `{"title":"쓰다 만 <글>"}`}
	saved, err := drafts.SaveDraft(param)
	p.must(err)
	if saved.Title != "쓰다 만 &lt;글&gt;" {
		t.Fatalf("title = %q", saved.Title)
	}
	param.Uid, param.Data = saved.Uid, `{"title":"더 쓴 글"}`
	_, err = drafts.SaveDraft(param)
	p.must(err)
	if loaded, err := drafts.GetDraft(writer, saved.Uid); err != nil || loaded.Data != param.Data || loaded.BoardId != "talk" {
		t.Fatalf("draft = %+v, %v", loaded, err)
	}
	// 다른 회원은 읽지도 고치지도 지우지도 못한다.
	if _, err := drafts.GetDraft(reader, saved.Uid); !errors.Is(err, repositories.ErrDraftGone) {
		t.Fatalf("read by another member: %v", err)
	}
	stolen := param
	stolen.UserUid = reader
	if _, err := drafts.SaveDraft(stolen); !errors.Is(err, repositories.ErrDraftGone) {
		t.Fatalf("changed by another member: %v", err)
	}
	p.must(drafts.RemoveDraft(reader, saved.Uid))
	if list, err := drafts.GetDrafts(writer); err != nil || len(list) != 1 || list[0].Data != "" {
		t.Fatalf("drafts = %+v, %v", list, err)
	}
	p.must(drafts.RemoveDraft(writer, saved.Uid))
	if _, err := drafts.SaveDraft(param); !errors.Is(err, repositories.ErrDraftGone) {
		t.Fatalf("a removed draft came back: %v", err)
	}
	param.Uid = 0
	for range models.MaxPostDrafts {
		_, err := drafts.SaveDraft(param)
		p.must(err)
	}
	if _, err := drafts.SaveDraft(param); !errors.Is(err, repositories.ErrDraftLimit) {
		t.Fatalf("over the limit: %v", err)
	}
	for _, data := range []string{"", "[]", "{", "text"} {
		if _, err := drafts.SaveDraft(models.PostDraftParam{UserUid: reader, BoardUid: p.board, Data: data}); !errors.Is(err, ErrDraftInvalid) {
			t.Fatalf("data %q: %v", data, err)
		}
	}

	content, err := drafts.SaveTemplate(models.BoardTemplateParam{BoardUid: p.board, Content: `<p>기종:</p><script>alert(1)</script>`})
	p.must(err)
	if config := p.service.Board.GetEditorConfig(p.board, writer); content != "<p>기종:</p>" || config.Template != content {
		t.Fatalf("template = %q, %q", content, config.Template)
	}
	_, err = drafts.SaveTemplate(models.BoardTemplateParam{BoardUid: p.board, Content: "<p></p>"})
	p.must(err)
	if p.count("SELECT COUNT(*) FROM {p}board_template") != 0 {
		t.Fatal("an empty template was kept")
	}
}

func TestReactorsMySQL(t *testing.T) {
	p := newPostTools(t)
	writer, reader, friend := p.users["writer"], p.users["reader"], p.users["friend"]
	post := p.write(p.form)
	p.must(p.service.Board.LikeThisPost(models.BoardViewLikeParam{BoardViewCommonParam: models.BoardViewCommonParam{BoardUid: p.board, PostUid: post, UserUid: reader}, Liked: true}))
	for _, viewer := range []uint{writer, 1} {
		list, err := p.service.Draft.GetReactors(p.board, post, viewer)
		p.must(err)
		if list.Total != 1 || list.Items[0].Name != "reader" || list.Items[0].Reaction != models.REACTION_LIKE.APIValue() {
			t.Fatalf("reactors = %+v", list)
		}
	}
	for _, viewer := range []uint{friend, reader, 0} {
		if _, err := p.service.Draft.GetReactors(p.board, post, viewer); !errors.Is(err, ErrReactorsDenied) {
			t.Fatalf("member %d saw who reacted: %v", viewer, err)
		}
	}
	if _, err := p.service.Draft.GetReactors(p.other, post, 1); !errors.Is(err, ErrReactorsDenied) {
		t.Fatalf("wrong board: %v", err)
	}
}

// 복사한 글은 원래 글과 파일을 나눠 쓰지 않아야 한다.
func TestCopyPostMySQL(t *testing.T) {
	previous := configs.Env.UploadDir
	configs.Env.UploadDir = t.TempDir()
	t.Cleanup(func() { configs.Env.UploadDir = previous })
	p := newPostTools(t)
	const admin = 1
	form := p.form
	form.Tags = []string{"여행"}
	form.IsSecret = true
	post := p.write(form)
	put := func(name string) string {
		folder := filepath.Join(configs.Env.UploadDir, "old")
		p.must(os.MkdirAll(folder, 0o755))
		p.must(os.WriteFile(filepath.Join(folder, name), []byte(name), 0o644))
		return "/upload/old/" + name
	}
	p.exec("INSERT INTO {p}file (board_uid, post_uid, name, path, timestamp, downloads) VALUES (?, ?, '사진.jpg', ?, 1, 7)", p.board, post, put("aaaa.jpg"))
	photo := p.count("SELECT MAX(uid) FROM {p}file")
	p.exec("INSERT INTO {p}file (board_uid, post_uid, name, path, timestamp) VALUES (?, ?, '사라진.zip', '/upload/old/gone.zip', 1)", p.board, post)
	p.exec("INSERT INTO {p}file_thumbnail (file_uid, post_uid, path, full_path) VALUES (?, ?, ?, ?)", photo, post, put("t12345678.webp"), put("f12345678.webp"))
	put("m12345678.webp")
	p.exec("INSERT INTO {p}exif (file_uid, post_uid, make, model) VALUES (?, ?, 'NUBO', 'one')", photo, post)

	manage := func(user uint, target uint) (models.ManagePostsResult, error) {
		return p.service.Manage.Manage(models.ManagePostsParam{UserUid: user, BoardUid: p.board, PostUids: []uint{post}, Action: models.MANAGE_COPY, TargetBoardUid: target})
	}
	if _, err := manage(p.users["writer"], p.other); !errors.Is(err, ErrManageDenied) {
		t.Fatalf("a member copied a post: %v", err)
	}
	if result, err := manage(admin, 9999); err == nil {
		t.Fatalf("copied to a board that does not exist: %+v", result)
	}
	result, err := manage(admin, p.other)
	p.must(err)
	if len(result.Done) != 1 {
		t.Fatalf("result = %+v", result)
	}
	copied := uint(p.count("SELECT MAX(uid) FROM {p}post"))
	if p.count("SELECT COUNT(*) FROM {p}post WHERE uid = ? AND board_uid = ? AND user_uid = ? AND status = ? AND hit = 0", copied, p.other, p.users["writer"], models.CONTENT_SECRET) != 1 {
		t.Fatal("the copy has the wrong board, author or status")
	}
	if p.count("SELECT used FROM {p}hashtag WHERE name = '여행'") != 2 || p.count("SELECT COUNT(*) FROM {p}exif WHERE post_uid = ? AND make = 'NUBO'", copied) != 1 {
		t.Fatal("tags or photo details were not copied")
	}
	files, err := p.repos.BoardView.GetAttachments(copied)
	p.must(err)
	if len(files) != 1 || files[0].Name != "사진.jpg" || files[0].Size != 8 || files[0].Downloads != 0 {
		t.Fatalf("files = %+v", files)
	}
	paths, err := p.repos.Manage.FindFiles(copied)
	p.must(err)
	medium := utils.MediumPhotoPath(paths[0].Photo.Small)
	p.must(p.service.Board.RemovePost(p.board, post, p.users["writer"], ""))
	for _, path := range []string{paths[0].Path, paths[0].Photo.Small, paths[0].Photo.Large, medium} {
		if utils.GetFileSize(path) == 0 {
			t.Fatalf("removing the first post also removed %q of the copy", path)
		}
	}
}

func TestDownloadCountMySQL(t *testing.T) {
	previous := configs.Env.UploadDir
	configs.Env.UploadDir = t.TempDir()
	t.Cleanup(func() { configs.Env.UploadDir = previous })
	p := newPostTools(t)
	post := p.write(p.form)
	p.must(os.WriteFile(filepath.Join(configs.Env.UploadDir, "a.zip"), []byte("zip"), 0o644))
	p.exec("INSERT INTO {p}file (board_uid, post_uid, name, path, timestamp) VALUES (?, ?, 'a.zip', '/upload/a.zip', 1)", p.board, post)
	file := uint(p.count("SELECT MAX(uid) FROM {p}file"))
	for _, name := range []string{"writer", "reader", "friend"} {
		_, err := p.service.Board.Download(p.board, file, p.users[name])
		p.must(err)
	}
	if files, err := p.repos.BoardView.GetAttachments(post); err != nil || files[0].Downloads != 2 {
		t.Fatalf("files = %+v, %v", files, err)
	}
}
