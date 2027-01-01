package repositories

import (
	"database/sql"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

// 관리자가 지운 글을 정한 날 동안 되살릴 수 있게 둔다.
type ManageRepository interface {
	CopyPost(postUid uint, targetBoardUid uint, files []models.PostFile) (uint, error)
	FindFiles(postUid uint) ([]models.PostFile, error)
	Trash(postUid uint, userUid uint, reason string) (bool, error)
	Restore(postUid uint) (bool, error)
	SetCategory(postUid uint, categoryUid uint) (bool, error)
	IsTrashed(postUid uint) bool
	FindTrash(boardUid uint, page uint) (models.TrashList, error)
	FindExpired(before uint64, limit int) ([]uint, error)
	// 휴지통에서 빼낸다. 여러 서버가 함께 실행돼도 한 곳만 true를 받는다.
	TakeTrash(postUid uint) (bool, error)
}

type NuboManageRepository struct{ db *sql.DB }

func NewNuboManageRepository(db *sql.DB) *NuboManageRepository { return &NuboManageRepository{db: db} }

func changedRows(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

func (r *NuboManageRepository) Trash(postUid uint, userUid uint, reason string) (bool, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var status models.Status
	if err := tx.QueryRow(withPrefix("SELECT status FROM {p}post WHERE uid = ? FOR UPDATE"), postUid).Scan(&status); err != nil {
		return false, err
	}
	if status == models.CONTENT_REMOVED {
		return false, nil
	}
	for _, step := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO {p}post_trash (post_uid, status, user_uid, reason, removed) VALUES (?, ?, ?, ?, ?)", []any{postUid, status, userUid, reason, time.Now().UnixMilli()}},
		{"INSERT INTO {p}comment_trash (comment_uid, post_uid, status) SELECT uid, post_uid, status FROM {p}comment WHERE post_uid = ? AND status <> ?", []any{postUid, models.CONTENT_REMOVED}},
		{"UPDATE {p}comment SET status = ? WHERE post_uid = ?", []any{models.CONTENT_REMOVED, postUid}},
		{"UPDATE {p}post SET status = ? WHERE uid = ?", []any{models.CONTENT_REMOVED, postUid}},
	} {
		if _, err := tx.Exec(withPrefix(step.query), step.args...); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	postsChanged(r.db)
	return true, nil
}

func (r *NuboManageRepository) Restore(postUid uint) (bool, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	restored, err := changedRows(tx.Exec(withPrefix("UPDATE {p}post p JOIN {p}post_trash t ON t.post_uid = p.uid SET p.status = t.status WHERE p.uid = ?"), postUid))
	if err != nil || !restored {
		return false, err
	}
	for _, query := range []string{
		"UPDATE {p}comment c JOIN {p}comment_trash t ON t.comment_uid = c.uid SET c.status = t.status WHERE t.post_uid = ?",
		"DELETE FROM {p}comment_trash WHERE post_uid = ?",
		"DELETE FROM {p}post_trash WHERE post_uid = ?",
	} {
		if _, err := tx.Exec(withPrefix(query), postUid); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	postsChanged(r.db)
	return true, nil
}

func (r *NuboManageRepository) IsTrashed(postUid uint) bool {
	var found bool
	err := r.db.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}post_trash WHERE post_uid = ?)"), postUid).Scan(&found)
	return err == nil && found
}

func (r *NuboManageRepository) TakeTrash(postUid uint) (bool, error) {
	if _, err := r.db.Exec(withPrefix("DELETE FROM {p}comment_trash WHERE post_uid = ?"), postUid); err != nil {
		return false, err
	}
	return changedRows(r.db.Exec(withPrefix("DELETE FROM {p}post_trash WHERE post_uid = ?"), postUid))
}

func (r *NuboManageRepository) FindTrash(boardUid uint, page uint) (models.TrashList, error) {
	list := models.TrashList{Items: make([]models.TrashItem, 0)}
	if err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}post_trash t JOIN {p}post p ON p.uid = t.post_uid WHERE p.board_uid = ?"), boardUid).Scan(&list.Total); err != nil {
		return list, err
	}
	rows, err := r.db.Query(withPrefix(`SELECT t.post_uid, p.title, COALESCE(w.name, ''), COALESCE(m.name, ''), t.reason, t.removed
		FROM {p}post_trash t JOIN {p}post p ON p.uid = t.post_uid LEFT JOIN {p}user w ON w.uid = p.user_uid LEFT JOIN {p}user m ON m.uid = t.user_uid
		WHERE p.board_uid = ? ORDER BY t.removed DESC, t.post_uid DESC LIMIT ? OFFSET ?`), boardUid, models.TrashPageSize+1, (max(page, 1)-1)*models.TrashPageSize)
	if err != nil {
		return list, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.TrashItem{}
		if err := rows.Scan(&item.PostUid, &item.Title, &item.Writer, &item.Remover, &item.Reason, &item.Removed); err != nil {
			return list, err
		}
		item.Expires = item.Removed + models.TrashDays*24*60*60*1000
		list.Items = append(list.Items, item)
	}
	if list.HasNext = len(list.Items) > models.TrashPageSize; list.HasNext {
		list.Items = list.Items[:models.TrashPageSize]
	}
	return list, rows.Err()
}

func (r *NuboManageRepository) FindExpired(before uint64, limit int) ([]uint, error) {
	rows, err := r.db.Query(withPrefix("SELECT post_uid FROM {p}post_trash WHERE removed <= ? ORDER BY removed LIMIT ?"), before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	posts := make([]uint, 0)
	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			return posts, err
		}
		posts = append(posts, uid)
	}
	return posts, rows.Err()
}
