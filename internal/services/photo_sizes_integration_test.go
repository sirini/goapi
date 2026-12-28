package services

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/utils"
)

func TestFillMediumPhotos(t *testing.T) {
	db, _ := testdb.Open(t)
	// 사진 행만 있으면 되므로 글과 파일 행은 만들지 않는다.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("SET foreign_key_checks = 0"); err != nil {
		t.Fatal(err)
	}
	previous := configs.Env.UploadDir
	configs.Env.UploadDir = t.TempDir()
	t.Cleanup(func() { configs.Env.UploadDir = previous })

	source := filepath.Join(t.TempDir(), "source.jpg")
	picture := image.NewRGBA(image.Rect(0, 0, 1600, 1200))
	for x := range 1600 {
		for y := range 1200 {
			picture.Set(x, y, color.RGBA{uint8(x / 8), uint8(y / 8), 120, 255})
		}
	}
	file, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(file, picture, nil); err != nil {
		t.Fatal(err)
	}
	file.Close()

	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	insert := func(small string, large string) {
		t.Helper()
		if _, err := db.Exec("INSERT INTO "+configs.Env.Prefix+"file_thumbnail (file_uid, post_uid, path, full_path) VALUES (1, 1, ?, ?)", small, large); err != nil {
			t.Fatal(err)
		}
	}
	add := func() (string, string) {
		t.Helper()
		thumb, err := utils.SaveThumbnailImage(source)
		if err != nil {
			t.Fatal(err)
		}
		small, _ := utils.PublicUploadPath(thumb.Small)
		large, _ := utils.PublicUploadPath(thumb.Large)
		insert(small, large)
		return small, utils.MediumPhotoPath(thumb.Small)
	}

	_, fresh := add()
	if !exists(fresh) {
		t.Fatal("a new photo has no medium size")
	}
	oldSmall, old := add()
	_ = os.Remove(old)
	_, broken := add()
	_ = os.Remove(broken)
	brokenLarge := filepath.Join(filepath.Dir(broken), "f"+filepath.Base(broken)[1:])
	if err := os.WriteFile(brokenLarge, []byte("not a photo"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 짝을 알 수 없는 예전 이름과 파일이 사라진 사진은 건너뛴다.
	insert("/upload/thumbnails/2024/01/01/tAbCdEfGh12.avif", "/upload/thumbnails/2024/01/01/fZyXw.avif")
	insert("/upload/thumbnails/2024/01/01/t00000000.webp", "/upload/thumbnails/2024/01/01/f00000000.webp")

	created, err := fillMediumPhotos(db, func(time.Duration) {})
	if err != nil || created != 2 {
		t.Fatalf("created = %d, %v", created, err)
	}
	if !exists(old) || !exists(broken) || exists(old+".tmp") {
		t.Fatal("missing medium photos were not filled")
	}
	if created, err := fillMediumPhotos(db, func(time.Duration) {}); err != nil || created != 0 {
		t.Fatalf("second run created = %d, %v", created, err)
	}
	if err := utils.RemoveUploadFile(oldSmall); err != nil {
		t.Fatal(err)
	}
	if exists(old) {
		t.Fatal("removing a photo left its medium size")
	}
}
