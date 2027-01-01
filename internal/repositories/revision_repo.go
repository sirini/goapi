package repositories

import (
	"database/sql"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

// 글을 고치기 전의 내용
type RevisionRepository interface {
	FindRevision(postUid uint, uid uint) (models.PostRevision, error)
	FindRevisions(postUid uint) ([]models.PostRevision, error)
	RemoveRevision(postUid uint, uid uint) (bool, error)
	RestoreRevision(param models.PostRevisionParam, title string, content string) error
}

type NuboRevisionRepository struct{ db *sql.DB }

func NewNuboRevisionRepository(db *sql.DB) *NuboRevisionRepository {
	return &NuboRevisionRepository{db: db}
}

// 제목이나 본문이 달라질 때만 지금 내용을 남긴다. 글을 고치는 거래 안에서, 고치기 바로 전에 부른다.
func keepRevisionTx(tx *sql.Tx, postUid uint, userUid uint, title string, content string) error {
	var oldTitle, oldContent string
	if err := tx.QueryRow(withPrefix("SELECT title, COALESCE(content, '') FROM {p}post WHERE uid = ? FOR UPDATE"), postUid).Scan(&oldTitle, &oldContent); err != nil {
		return err
	}
	if oldTitle == title && oldContent == content {
		return nil
	}
	if _, err := tx.Exec(withPrefix("INSERT INTO {p}post_revision (post_uid, user_uid, title, content, created) VALUES (?, ?, ?, ?, ?)"),
		postUid, userUid, oldTitle, oldContent, time.Now().UnixMilli()); err != nil {
		return err
	}
	rows, err := tx.Query(withPrefix("SELECT uid FROM {p}post_revision WHERE post_uid = ? ORDER BY uid"), postUid)
	if err != nil {
		return err
	}
	uids, err := scanUids(rows)
	if err != nil {
		return err
	}
	// 맨 처음 글은 늘 남긴다.
	for index := 1; index <= len(uids)-models.MaxPostRevisions; index++ {
		if _, err := tx.Exec(withPrefix("DELETE FROM {p}post_revision WHERE uid = ?"), uids[index]); err != nil {
			return err
		}
	}
	return nil
}

const revisionColumns = `r.uid, r.title, r.created, COALESCE(u.uid, 0), COALESCE(u.name, ''), COALESCE(u.profile, '')`

func (r *NuboRevisionRepository) FindRevisions(postUid uint) ([]models.PostRevision, error) {
	items := make([]models.PostRevision, 0)
	rows, err := r.db.Query(withPrefix("SELECT "+revisionColumns+` FROM {p}post_revision r LEFT JOIN {p}user u ON u.uid = r.user_uid
		WHERE r.post_uid = ? ORDER BY r.uid DESC`), postUid)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.PostRevision{}
		if err := rows.Scan(&item.Uid, &item.Title, &item.Created, &item.Editor.UserUid, &item.Editor.Name, &item.Editor.Profile); err != nil {
			return items, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *NuboRevisionRepository) FindRevision(postUid uint, uid uint) (models.PostRevision, error) {
	item := models.PostRevision{}
	err := r.db.QueryRow(withPrefix("SELECT "+revisionColumns+`, r.content FROM {p}post_revision r LEFT JOIN {p}user u ON u.uid = r.user_uid
		WHERE r.uid = ? AND r.post_uid = ?`), uid, postUid).Scan(&item.Uid, &item.Title, &item.Created,
		&item.Editor.UserUid, &item.Editor.Name, &item.Editor.Profile, &item.Content)
	return item, err
}

func (r *NuboRevisionRepository) RemoveRevision(postUid uint, uid uint) (bool, error) {
	return changedRows(r.db.Exec(withPrefix("DELETE FROM {p}post_revision WHERE uid = ? AND post_uid = ?"), uid, postUid))
}

// RestoreRevision은 제목과 본문만 바꾼다. 되돌리기 전의 내용도 기록으로 남아 다시 되돌릴 수 있다.
func (r *NuboRevisionRepository) RestoreRevision(param models.PostRevisionParam, title string, content string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := keepRevisionTx(tx, param.PostUid, param.UserUid, title, content); err != nil {
		return err
	}
	if _, err := tx.Exec(withPrefix("UPDATE {p}post SET title = ?, content = ?, modified = ? WHERE uid = ? AND status <> ?"),
		title, content, time.Now().UnixMilli(), param.PostUid, models.CONTENT_REMOVED); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	postsChanged(r.db)
	return nil
}
