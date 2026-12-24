package services

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io/fs"
	"mime/multipart"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

type attachmentOrderRepo struct {
	repositories.BoardEditRepository
	names    []string
	thumbs   []uint
	exifs    []uint
	failFile uint
}

func (r *attachmentOrderRepo) InsertFile(param models.EditorSaveFileParam) (uint, error) {
	r.names = append(r.names, param.Name)
	return uint(len(r.names)), nil
}
func (r *attachmentOrderRepo) InsertFileThumbnail(param models.EditorSaveThumbnailParam) error {
	if param.FileUid == r.failFile {
		return errors.New("thumbnail insert failed")
	}
	r.thumbs = append(r.thumbs, param.FileUid)
	return nil
}
func (r *attachmentOrderRepo) InsertExif(fileUid uint, _ uint, _ models.BoardExif) error {
	r.exifs = append(r.exifs, fileUid)
	return nil
}

type attachmentCleanupRepo struct {
	repositories.BoardViewRepository
	removed []uint
}

func (r *attachmentCleanupRepo) RemoveAttachedFile(fileUid uint, path string) []string {
	r.removed = append(r.removed, fileUid)
	return []string{path}
}

// 큰 사진을 앞에 두어 처리 시간이 순서에 영향을 주는지 드러낸다.
func attachmentOrderFiles(t *testing.T) ([]*multipart.FileHeader, []string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	names := []string{}
	for i, size := range []int{2400, 1200, 400, 40} {
		name := fmt.Sprintf("%d.jpg", i)
		part, err := writer.CreateFormFile("attachments[]", name)
		if err != nil {
			t.Fatal(err)
		}
		picture := image.NewRGBA(image.Rect(0, 0, size, size))
		for y := range size {
			for x := range size {
				picture.Set(x, y, color.RGBA{uint8(x), uint8(y), uint8(x * y), 255})
			}
		}
		if err := jpeg.Encode(part, picture, nil); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	_ = writer.Close()
	form, err := multipart.NewReader(&body, writer.Boundary()).ReadForm(32 << 20)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = form.RemoveAll() })
	return form.File["attachments[]"], names
}

func useTemporaryUploadDir(t *testing.T) string {
	t.Helper()
	previous := configs.Env.UploadDir
	configs.Env.UploadDir = t.TempDir()
	t.Cleanup(func() { configs.Env.UploadDir = previous })
	return configs.Env.UploadDir
}

func TestSaveAttachmentsKeepsUploadOrder(t *testing.T) {
	useTemporaryUploadDir(t)
	files, names := attachmentOrderFiles(t)
	edit := &attachmentOrderRepo{}
	s := newNuboBoardService(&repositories.Repository{BoardEdit: edit}, configs.ImageDescriptionConfig{}, nil)
	if err := s.SaveAttachments(models.EditorSaveAttachedParam{BoardUid: 2, PostUid: 7, Files: files}); err != nil {
		t.Fatal(err)
	}
	want := []uint{1, 2, 3, 4}
	if !slices.Equal(edit.names, names) || !slices.Equal(edit.thumbs, want) || !slices.Equal(edit.exifs, want) {
		t.Fatalf("files %v thumbs %v exifs %v, want upload order", edit.names, edit.thumbs, edit.exifs)
	}
}

func TestSaveAttachmentsRollsBackEveryFileOnFailure(t *testing.T) {
	uploadDir := useTemporaryUploadDir(t)
	files, _ := attachmentOrderFiles(t)
	view := &attachmentCleanupRepo{}
	s := newNuboBoardService(&repositories.Repository{
		BoardEdit: &attachmentOrderRepo{failFile: 3}, BoardView: view,
	}, configs.ImageDescriptionConfig{}, nil)
	if err := s.SaveAttachments(models.EditorSaveAttachedParam{BoardUid: 2, PostUid: 7, Files: files}); err == nil {
		t.Fatal("failed thumbnail insert was ignored")
	}
	if !slices.Equal(view.removed, []uint{1, 2, 3, 4}) {
		t.Fatalf("rolled back %v, want every file", view.removed)
	}
	_ = filepath.WalkDir(uploadDir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			t.Errorf("leftover file: %s", path)
		}
		return nil
	})
}
