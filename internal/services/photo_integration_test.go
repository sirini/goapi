package services

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

func TestPhotoLibraryMySQL(t *testing.T) {
	p := newPostTools(t)
	writer, reader, photos := p.users["writer"], p.users["reader"], p.service.Photo
	path := func(number int) string { return fmt.Sprintf("/upload/images/2027/01/02/0000000%d-w2048.webp", number) }
	add := func(board uint, user uint, number int, name string) {
		t.Helper()
		p.must(p.repos.BoardEdit.InsertImagePaths(board, user, []models.InsertedPhoto{{Path: path(number), Name: name, Width: 2048, Height: 1365}}, false))
	}
	add(p.board, writer, 1, "바다 100%.jpg")
	add(p.other, writer, 2, "산_정상.jpg")
	add(p.board, reader, 3, "남의 사진.jpg")
	add(p.board, writer, 4, "")

	list, err := photos.GetPhotos(models.PhotoListParam{UserUid: writer, Limit: 2})
	p.must(err)
	if list.Total != 3 || !list.More || len(list.Photos) != 2 || list.Photos[0].Path != path(4) || list.Photos[1].BoardId != "archive" || list.Photos[1].Height != 1365 {
		t.Fatalf("photos = %+v", list)
	}
	list, err = photos.GetPhotos(models.PhotoListParam{UserUid: writer, Before: list.Photos[1].Uid, Limit: 2})
	p.must(err)
	if list.More || len(list.Photos) != 1 || list.Photos[0].Path != path(1) {
		t.Fatalf("next photos = %+v", list)
	}
	mine := list.Photos[0].Uid
	// 찾는 말의 %와 _는 글자 그대로 찾는다.
	for keyword, want := range map[string]int{"100%": 1, "산_": 1, "%": 1, "남의": 0, "바_": 0} {
		if found, err := photos.GetPhotos(models.PhotoListParam{UserUid: writer, Limit: 10, Keyword: keyword}); err != nil || len(found.Photos) != want {
			t.Fatalf("keyword %q found %d, %v", keyword, len(found.Photos), err)
		}
	}

	p.must(photos.SaveText(models.PhotoTextParam{UserUid: writer, Uid: mine, Name: "바다", Alt: " 해 질 무렵의  바다 "}))
	if found, err := photos.GetPhotos(models.PhotoListParam{UserUid: writer, Limit: 10, Keyword: "무렵"}); err != nil || len(found.Photos) != 1 || found.Photos[0].Alt != "해 질 무렵의 바다" {
		t.Fatalf("alt = %+v, %v", found, err)
	}
	if err := photos.SaveText(models.PhotoTextParam{UserUid: reader, Uid: mine, Name: "x"}); !errors.Is(err, repositories.ErrPhotoGone) {
		t.Fatalf("another member renamed a photo: %v", err)
	}
	if err := photos.SaveText(models.PhotoTextParam{UserUid: writer, Uid: mine, Name: strings.Repeat("가", models.MaxPhotoText+1)}); !errors.Is(err, ErrPhotoText) {
		t.Fatalf("a long name was accepted: %v", err)
	}

	p.form.Content = `<p>사진</p><img src="` + path(1) + `">`
	post := p.write(p.form)
	_, err = p.service.Draft.SaveDraft(models.PostDraftParam{UserUid: writer, BoardUid: p.board, Data: `{"content":"<img src=\"` + path(1) + `\">"}`})
	p.must(err)
	usage, err := photos.GetUsage(writer, mine)
	p.must(err)
	if len(usage.Posts) != 1 || usage.Posts[0].Uid != post || usage.Drafts != 1 {
		t.Fatalf("usage = %+v", usage)
	}
	if _, err := photos.GetUsage(reader, mine); !errors.Is(err, repositories.ErrPhotoGone) {
		t.Fatalf("another member asked about a photo: %v", err)
	}

	// 익명 게시판에서 올린 사진은 나오지 않는다.
	p.exec("INSERT INTO {p}anonymous_board (board_uid, user_uid) VALUES (?, ?)", p.other, reader)
	if list, err := photos.GetPhotos(models.PhotoListParam{UserUid: writer, Limit: 10}); err != nil || list.Total != 2 {
		t.Fatalf("anonymous photos = %+v, %v", list, err)
	}
}

// 다른 게시판의 글에서도 쓰는 사진은 올린 게시판을 지워도 남는다.
func TestRemovingBoardKeepsPhotosUsedElsewhereMySQL(t *testing.T) {
	p := newPostTools(t)
	writer := p.users["writer"]
	shared, drafted, alone, cover := "/upload/images/2027/01/02/0000000a-w2048.webp", "/upload/images/2027/01/02/0000000b-w900.webp", "/upload/images/2027/01/02/0000000c-w900.webp", "/upload/images/2027/01/02/0000000d-w900.webp"
	p.must(p.repos.BoardEdit.InsertImagePaths(p.other, writer, []models.InsertedPhoto{{Path: shared}, {Path: drafted}, {Path: alone}, {Path: cover}}, false))
	p.form.Content = `<p>다른 게시판의 사진</p><img src="` + shared + `">`
	p.form.Meta = &models.PostMeta{Cover: cover}
	post := p.write(p.form)
	usage, err := p.service.Photo.GetUsage(writer, uint(p.count("SELECT uid FROM {p}image WHERE path = ?", cover)))
	if err != nil || len(usage.Posts) != 1 || usage.Posts[0].Uid != post {
		t.Fatalf("a cover is not counted as used: %+v, %v", usage, err)
	}
	_, err = p.service.Draft.SaveDraft(models.PostDraftParam{UserUid: writer, BoardUid: p.board, Data: `{"content":"<img src=\"` + drafted + `\">"}`})
	p.must(err)
	paths, err := p.repos.Admin.RemoveBoardData(p.other)
	p.must(err)
	if len(paths) != 1 || paths[0] != alone { // 글의 표지로만 쓰는 사진도 남는다
		t.Fatalf("files to remove = %v", paths)
	}
	if p.count("SELECT COUNT(*) FROM {p}image WHERE board_uid = ?", p.board) != 3 {
		t.Fatal("the shared photos were not moved")
	}
}
