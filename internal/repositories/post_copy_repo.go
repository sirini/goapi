package repositories

import (
	"time"

	"github.com/sirini/goapi/pkg/models"
)

// 글에 붙은 파일과 그 사진들의 경로
func (r *NuboManageRepository) FindFiles(postUid uint) ([]models.PostFile, error) {
	files := make([]models.PostFile, 0)
	rows, err := r.db.Query(withPrefix(`SELECT f.uid, f.path, COALESCE(t.path, ''), COALESCE(t.full_path, '')
		FROM {p}file f LEFT JOIN {p}file_thumbnail t ON t.file_uid = f.uid WHERE f.post_uid = ? ORDER BY f.uid`), postUid)
	if err != nil {
		return files, err
	}
	defer rows.Close()
	for rows.Next() {
		file := models.PostFile{}
		if err := rows.Scan(&file.Uid, &file.Path, &file.Photo.Small, &file.Photo.Large); err != nil {
			return files, err
		}
		files = append(files, file)
	}
	return files, rows.Err()
}

// 글을 다른 게시판에 새 글로 복사한다. files는 이미 복사해 둔 파일이고 Uid는 원래 파일의 번호다.
// 조회수, 댓글, 추천, 투표와 게시판마다 다른 추가 항목은 가져가지 않는다. 공지는 보통 글이 된다.
func (r *NuboManageRepository) CopyPost(postUid uint, targetBoardUid uint, files []models.PostFile) (uint, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	category, err := movedCategoryTx(tx, targetBoardUid, postUid)
	if err != nil {
		return 0, err
	}
	now := time.Now().UnixMilli()
	result, err := tx.Exec(withPrefix(`INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, modified, hit, status, comments_closed)
		SELECT ?, user_uid, ?, title, content, ?, 0, 0, IF(status = ? OR `+secretBoard+`, ?, ?), comments_closed FROM {p}post WHERE uid = ? AND status <> ?`),
		targetBoardUid, category, now, models.CONTENT_SECRET, targetBoardUid, models.CONTENT_SECRET, models.CONTENT_NORMAL, postUid, models.CONTENT_REMOVED)
	if copied, err := changedRows(result, err); err != nil || !copied {
		return 0, err
	}
	insertId, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, step := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO {p}post_hashtag (board_uid, post_uid, hashtag_uid) SELECT ?, ?, hashtag_uid FROM {p}post_hashtag WHERE post_uid = ?", []any{targetBoardUid, insertId, postUid}},
		{"UPDATE {p}hashtag SET used = used + 1 WHERE uid IN (SELECT hashtag_uid FROM {p}post_hashtag WHERE post_uid = ?)", []any{insertId}},
		{"INSERT INTO {p}post_meta (post_uid, summary, cover) SELECT ?, summary, cover FROM {p}post_meta WHERE post_uid = ?", []any{insertId, postUid}},
		{"INSERT INTO {p}post_item (post_uid, item_uid) SELECT ?, item_uid FROM {p}post_item WHERE post_uid = ? ORDER BY uid", []any{insertId, postUid}},
	} {
		if _, err := tx.Exec(withPrefix(step.query), step.args...); err != nil {
			return 0, err
		}
	}
	for _, file := range files {
		added, err := tx.Exec(withPrefix("INSERT INTO {p}file (board_uid, post_uid, name, path, timestamp) SELECT ?, ?, name, ?, ? FROM {p}file WHERE uid = ?"),
			targetBoardUid, insertId, file.Path, now, file.Uid)
		if err != nil {
			return 0, err
		}
		fileUid, err := added.LastInsertId()
		if err != nil {
			return 0, err
		}
		if file.Photo.Small == "" {
			continue
		}
		for _, step := range []struct {
			query string
			args  []any
		}{
			{"INSERT INTO {p}file_thumbnail (file_uid, post_uid, path, full_path) VALUES (?, ?, ?, ?)", []any{fileUid, insertId, file.Photo.Small, file.Photo.Large}},
			{`INSERT INTO {p}exif (file_uid, post_uid, make, model, aperture, iso, focal_length, exposure, width, height, date)
				SELECT ?, ?, make, model, aperture, iso, focal_length, exposure, width, height, date FROM {p}exif WHERE file_uid = ?`, []any{fileUid, insertId, file.Uid}},
			{"INSERT INTO {p}image_description (file_uid, post_uid, description, written) SELECT ?, ?, description, written FROM {p}image_description WHERE file_uid = ?", []any{fileUid, insertId, file.Uid}},
		} {
			if _, err := tx.Exec(withPrefix(step.query), step.args...); err != nil {
				return 0, err
			}
		}
	}
	return uint(insertId), tx.Commit()
}
