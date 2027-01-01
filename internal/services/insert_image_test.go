package services

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/sirini/goapi/pkg/utils"
	"golang.org/x/image/webp"
)

func pictureHeaders(t *testing.T, widths ...int) []*multipart.FileHeader {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, width := range widths {
		picture := image.NewGray(image.Rect(0, 0, width, width/2))
		picture.SetGray(1, 1, color.Gray{Y: 200})
		part, err := form.CreateFormFile("images[]", "p.png")
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(part, picture); err != nil {
			t.Fatal(err)
		}
	}
	_ = form.Close()
	request := httptest.NewRequest(http.MethodPost, "/", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	if err := request.ParseMultipartForm(64 << 20); err != nil {
		t.Fatal(err)
	}
	return request.MultipartForm.File["images[]"]
}

// 고른 차례를 지키고, 작은 사진은 늘리지 않고, 큰 사진에는 작은 짝을 만든다.
func TestInsertImagesKeepOrderAndSize(t *testing.T) {
	t.Chdir(t.TempDir())
	photos, err := saveInsertImages(pictureHeaders(t, 3000, 200, 1600, 1100), false)
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(photos))
	for _, photo := range photos {
		if photo.Name != "p.png" || photo.Height != photo.Width/2 {
			t.Fatalf("photo = %+v", photo)
		}
		paths = append(paths, photo.Path)
	}
	names := regexp.MustCompile(`^/upload/images/\d{4}/\d\d/\d\d/[0-9a-f]{8}-w(\d+)\.webp$`)
	for index, want := range []struct {
		width string
		small bool
	}{{"2048", true}, {"200", false}, {"1600", true}, {"1100", false}} {
		match := names.FindStringSubmatch(paths[index])
		if match == nil || match[1] != want.width {
			t.Fatalf("path %d = %q, want width %s", index, paths[index], want.width)
		}
		small := utils.SmallInsertPath(paths[index])
		if (small != "") != want.small {
			t.Fatalf("small photo of %q = %q", paths[index], small)
		}
		if small != "" {
			file, err := utils.UploadFilePath(small)
			if err != nil {
				t.Fatal(err)
			}
			opened, err := os.Open(file)
			if err != nil {
				t.Fatal(err)
			}
			config, err := webp.DecodeConfig(opened)
			_ = opened.Close()
			if err != nil || config.Width != 1024 {
				t.Fatalf("small photo width = %d, %v", config.Width, err)
			}
			if err := utils.RemoveUploadFile(paths[index]); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(file); !os.IsNotExist(err) {
				t.Fatalf("small photo is still there: %v", err)
			}
		}
	}
}

func TestInsertImagesRemoveEverythingOnFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	headers := pictureHeaders(t, 300)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("images[]", "text.png")
	_, _ = part.Write([]byte("not a picture"))
	_ = form.Close()
	request := httptest.NewRequest(http.MethodPost, "/", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	if _, err := saveInsertImages(append(headers, request.MultipartForm.File["images[]"]...), false); err == nil {
		t.Fatal("a broken picture was accepted")
	}
	_ = filepath.WalkDir("upload", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			t.Errorf("%s was left behind", path)
		}
		return nil
	})
}
