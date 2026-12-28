package repositories

import (
	"database/sql"
	"fmt"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

type PhotoPaths struct {
	Uid   uint
	Small string
	Large string
}

// ListPhotoPaths는 after 다음 번호의 사진 경로를 번호 순서로 돌려준다.
func ListPhotoPaths(db *sql.DB, after uint, limit uint) ([]PhotoPaths, error) {
	photos := make([]PhotoPaths, 0, limit)
	rows, err := db.Query(fmt.Sprintf("SELECT uid, path, full_path FROM %s%s WHERE uid > ? ORDER BY uid LIMIT ?",
		configs.Env.Prefix, models.TABLE_FILE_THUMB), after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var photo PhotoPaths
		if err := rows.Scan(&photo.Uid, &photo.Small, &photo.Large); err != nil {
			return nil, err
		}
		photos = append(photos, photo)
	}
	return photos, rows.Err()
}
