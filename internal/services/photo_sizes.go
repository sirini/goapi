package services

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/utils"
)

// 디스크가 이보다 적게 남으면 예전 사진의 가운데 크기를 만들지 않는다.
const minFreeUpload = 1 << 30

var mediumPhotosReady atomic.Bool

// MediumPhotosReady는 모든 사진에 가운데 크기가 있는지 알려 준다. 웹은 그때부터 목록에서 이 크기를 쓴다.
func MediumPhotosReady() bool { return mediumPhotosReady.Load() }

// PrepareMediumPhotos는 가운데 크기가 없는 예전 사진을 한 장씩 만들고, 모두 갖춰지면 웹에 알린다.
// 파일이 있는지를 시작할 때마다 다시 확인하므로 업로드 폴더를 옮기거나 되돌려도 맞는다.
func PrepareMediumPhotos(db *sql.DB) {
	created, err := fillMediumPhotos(db, func(spent time.Duration) { time.Sleep(3 * spent) })
	if created > 0 {
		log.Printf("🖼️ Medium photos created: %d", created)
	}
	if err != nil {
		log.Printf("⚠️ Medium photos are not used yet: %v", err)
		return
	}
	changes.Begin()
	mediumPhotosReady.Store(true)
	changes.End(changes.Change{})
}

// rest는 한 장을 만들 때마다 불린다. 방문자의 요청이 밀리지 않게 쉬는 데 쓴다.
func fillMediumPhotos(db *sql.DB, rest func(spent time.Duration)) (int, error) {
	created := 0
	var last uint
	for {
		photos, err := repositories.ListPhotoPaths(db, last, 1000)
		if err != nil {
			return created, err
		}
		if len(photos) == 0 {
			return created, nil
		}
		for _, photo := range photos {
			last = photo.Uid
			medium := utils.MediumPhotoPath(photo.Small)
			if medium == "" {
				continue
			}
			started := time.Now()
			made, err := makeMediumPhoto(photo, medium)
			if err != nil {
				return created, fmt.Errorf("%s: %w", medium, err)
			}
			if made {
				created++
				rest(time.Since(started))
			}
		}
	}
}

func makeMediumPhoto(photo repositories.PhotoPaths, publicPath string) (bool, error) {
	target, err := utils.UploadFilePath(publicPath)
	if err != nil {
		return false, nil
	}
	if _, err := os.Stat(target); err == nil {
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	small, smallErr := utils.UploadFilePath(photo.Small)
	large, largeErr := utils.UploadFilePath(photo.Large)
	if smallErr != nil || largeErr != nil {
		return false, nil
	}
	// 원래 사진이 사라졌으면 어느 크기로도 보이지 않는다. 다른 사진까지 막지 않는다.
	if _, err := os.Stat(small); err != nil {
		return false, nil
	}
	if free, err := freeBytes(small); err == nil && free < minFreeUpload {
		return false, errors.New("not enough free disk space")
	}
	// 만들다 멈춰도 반쪽 파일이 남지 않도록 다 만든 뒤에 이름을 바꾼다.
	temporary := target + ".tmp"
	defer os.Remove(temporary)
	if err := utils.SaveMediumPhoto(large, temporary); err != nil {
		// 큰 사진을 읽을 수 없으면 작은 사진을 대신 쓴다.
		content, readErr := os.ReadFile(small)
		if readErr != nil {
			return false, readErr
		}
		if err := os.WriteFile(temporary, content, 0o644); err != nil {
			return false, err
		}
	}
	return true, os.Rename(temporary, target)
}

func freeBytes(path string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}
