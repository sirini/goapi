package utils

import (
	"io"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/sirini/goapi/pkg/models"
)

// CopyUploadFile은 업로드 폴더의 파일을 같은 분류의 오늘 폴더에 새 이름으로 복사하고 공개 경로를 돌려준다.
// name은 확장자를 뺀 새 이름이다.
func CopyUploadFile(publicPath string, target models.UploadCategory, name string) (string, error) {
	source, err := UploadFilePath(publicPath)
	if err != nil {
		return "", err
	}
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	folder, err := MakeSavePath(target)
	if err != nil {
		return "", err
	}
	copied := filepath.Join(folder, name+storedExtension(source))
	out, err := os.OpenFile(copied, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(copied)
		return "", err
	}
	return PublicUploadPath(copied)
}

// CopyPhotoSizes는 작은 사진과 큰 사진을 이름이 짝을 이루게 복사한다. 가운데 크기도 있으면 함께 복사한다.
func CopyPhotoSizes(photo models.BoardThumbnail) (models.BoardThumbnail, error) {
	name, copied := uuid.New().String()[:8], models.BoardThumbnail{}
	var err error
	if copied.Small, err = CopyUploadFile(photo.Small, models.UPLOAD_THUMB, "t"+name); err != nil {
		return copied, err
	}
	if copied.Large, err = CopyUploadFile(photo.Large, models.UPLOAD_THUMB, "f"+name); err != nil {
		_ = RemoveUploadFile(copied.Small)
		return models.BoardThumbnail{}, err
	}
	// 가운데 크기가 없으면 다음에 서버가 켜질 때 만든다.
	if medium := MediumPhotoPath(photo.Small); medium != "" {
		_, _ = CopyUploadFile(medium, models.UPLOAD_THUMB, "m"+name)
	}
	return copied, nil
}
