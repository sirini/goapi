package repositories

import (
	"database/sql"
	"errors"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

var ErrScrapFolder = errors.New("scrap folder not found")

// 회원이 모아 둔 글과 그 묶음을 저장한다. 모두 그 회원 자신의 것만 다룬다.
type ScrapRepository interface {
	IsScrapped(userUid uint, postUid uint) bool
	Save(param models.ScrapParam) error
	FindFolders(userUid uint) ([]models.ScrapFolder, uint, error)
	FindPosts(viewer models.ContentViewer, folderUid int, page uint) ([]models.ScrapItem, bool, error)
	SaveFolder(param models.ScrapFolderParam) error
	RemoveFolder(userUid uint, folderUid uint) error
}

type NuboScrapRepository struct{ db *sql.DB }

func NewNuboScrapRepository(db *sql.DB) *NuboScrapRepository { return &NuboScrapRepository{db: db} }

func (r *NuboScrapRepository) IsScrapped(userUid uint, postUid uint) bool {
	var found bool
	err := r.db.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}post_scrap WHERE user_uid = ? AND post_uid = ?)"), userUid, postUid).Scan(&found)
	return err == nil && found
}

func (r *NuboScrapRepository) Save(param models.ScrapParam) error {
	if !param.On {
		_, err := r.db.Exec(withPrefix("DELETE FROM {p}post_scrap WHERE user_uid = ? AND post_uid = ?"), param.UserUid, param.PostUid)
		return err
	}
	if param.FolderUid > 0 {
		var found bool
		if err := r.db.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}scrap_folder WHERE uid = ? AND user_uid = ?)"), param.FolderUid, param.UserUid).Scan(&found); err != nil {
			return err
		}
		if !found {
			return ErrScrapFolder
		}
	}
	_, err := r.db.Exec(withPrefix(`INSERT INTO {p}post_scrap (user_uid, post_uid, folder_uid, created) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE folder_uid = VALUES(folder_uid)`), param.UserUid, param.PostUid, param.FolderUid, time.Now().UnixMilli())
	return err
}

// 묶음마다 담은 글의 수와 전체 수
func (r *NuboScrapRepository) FindFolders(userUid uint) ([]models.ScrapFolder, uint, error) {
	folders := make([]models.ScrapFolder, 0)
	var total uint
	if err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}post_scrap WHERE user_uid = ?"), userUid).Scan(&total); err != nil {
		return folders, 0, err
	}
	rows, err := r.db.Query(withPrefix(`SELECT f.uid, f.name, (SELECT COUNT(*) FROM {p}post_scrap s WHERE s.user_uid = f.user_uid AND s.folder_uid = f.uid)
		FROM {p}scrap_folder f WHERE f.user_uid = ? ORDER BY f.name, f.uid`), userUid)
	if err != nil {
		return folders, total, err
	}
	defer rows.Close()
	for rows.Next() {
		folder := models.ScrapFolder{}
		if err := rows.Scan(&folder.Uid, &folder.Name, &folder.Count); err != nil {
			return folders, total, err
		}
		folders = append(folders, folder)
	}
	return folders, total, rows.Err()
}

// folderUid가 음수면 모두, 0이면 묶지 않은 것. 지워졌거나 이제 볼 수 없는 글은 빠진다.
func (r *NuboScrapRepository) FindPosts(viewer models.ContentViewer, folderUid int, page uint) ([]models.ScrapItem, bool, error) {
	items := make([]models.ScrapItem, 0)
	where, args := "s.user_uid = ?", []any{viewer.UserUid}
	if folderUid >= 0 {
		where, args = where+" AND s.folder_uid = ?", append(args, folderUid)
	}
	param := models.HomePostParam{ViewerLevel: viewer.Level}
	args = append(args, models.CONTENT_NORMAL, models.CONTENT_NOTICE, models.CONTENT_SECRET, viewer.UserUid,
		models.ScrapPageSize+1, (max(page, 1)-1)*models.ScrapPageSize)
	rows, err := r.db.Query(withPrefix(`SELECT p.uid, b.id, b.name, p.title, COALESCE(u.name, ''),
		COALESCE((SELECT path FROM {p}file_thumbnail WHERE post_uid = p.uid LIMIT 1), ''), s.folder_uid, s.created, p.submitted
		FROM {p}post_scrap s JOIN {p}post p ON p.uid = s.post_uid JOIN {p}board b ON b.uid = p.board_uid LEFT JOIN {p}user u ON u.uid = p.user_uid
		WHERE `+where+` AND (p.status IN (?, ?) OR (p.status = ? AND p.user_uid = ?)) `+visibleBoardClause(param, "p.")+
		` ORDER BY s.created DESC, s.post_uid DESC LIMIT ? OFFSET ?`), args...)
	if err != nil {
		return items, false, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.ScrapItem{}
		if err := rows.Scan(&item.PostUid, &item.BoardId, &item.BoardName, &item.Title, &item.Writer, &item.Cover, &item.FolderUid, &item.Created, &item.Submitted); err != nil {
			return items, false, err
		}
		items = append(items, item)
	}
	if len(items) > models.ScrapPageSize {
		return items[:models.ScrapPageSize], true, rows.Err()
	}
	return items, false, rows.Err()
}

func (r *NuboScrapRepository) SaveFolder(param models.ScrapFolderParam) error {
	if param.Uid > 0 {
		_, err := r.db.Exec(withPrefix("UPDATE {p}scrap_folder SET name = ? WHERE uid = ? AND user_uid = ?"), param.Name, param.Uid, param.UserUid)
		return err
	}
	_, err := r.db.Exec(withPrefix("INSERT INTO {p}scrap_folder (user_uid, name) VALUES (?, ?)"), param.UserUid, param.Name)
	return err
}

// 묶음만 없애고 담아 둔 글은 묶지 않은 것으로 남긴다.
func (r *NuboScrapRepository) RemoveFolder(userUid uint, folderUid uint) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(withPrefix("UPDATE {p}post_scrap SET folder_uid = 0 WHERE user_uid = ? AND folder_uid = ?"), userUid, folderUid); err != nil {
		return err
	}
	if _, err := tx.Exec(withPrefix("DELETE FROM {p}scrap_folder WHERE uid = ? AND user_uid = ?"), folderUid, userUid); err != nil {
		return err
	}
	return tx.Commit()
}
