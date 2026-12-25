package repositories

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

var (
	ErrMemoLimit  = errors.New("too many member memos")
	ErrMemoTarget = errors.New("member for the memo not found")
)

type UserMemoRepository interface {
	GetMemos(userUid uint) ([]models.UserMemo, error)
	RemoveMemo(userUid uint, targetUid uint) error
	SaveMemo(userUid uint, targetUid uint, memo string) (models.UserMemo, error)
}

type NuboUserMemoRepository struct{ db *sql.DB }

func NewNuboUserMemoRepository(db *sql.DB) *NuboUserMemoRepository {
	return &NuboUserMemoRepository{db: db}
}

// 내가 남긴 메모를 최근에 고친 순서로 가져온다.
func (r *NuboUserMemoRepository) GetMemos(userUid uint) ([]models.UserMemo, error) {
	memos := make([]models.UserMemo, 0)
	rows, err := r.db.Query(fmt.Sprintf(`SELECT m.target_uid, u.name, m.first_name, m.memo, m.updated
		FROM %[1]s%[2]s m JOIN %[1]s%[3]s u ON u.uid = m.target_uid
		WHERE m.user_uid = ? ORDER BY m.updated DESC, m.target_uid DESC`,
		configs.Env.Prefix, models.TABLE_USER_MEMO, models.TABLE_USER), userUid)
	if err != nil {
		return memos, err
	}
	defer rows.Close()
	for rows.Next() {
		memo := models.UserMemo{}
		if err := rows.Scan(&memo.UserUid, &memo.Name, &memo.FirstName, &memo.Memo, &memo.Updated); err != nil {
			return memos, err
		}
		memos = append(memos, memo)
	}
	return memos, rows.Err()
}

func (r *NuboUserMemoRepository) RemoveMemo(userUid uint, targetUid uint) error {
	_, err := r.db.Exec(fmt.Sprintf("DELETE FROM %s%s WHERE user_uid = ? AND target_uid = ?",
		configs.Env.Prefix, models.TABLE_USER_MEMO), userUid, targetUid)
	return err
}

// 메모를 쓰거나 고친다. 처음 메모할 때의 이름은 고쳐도 그대로 둔다.
func (r *NuboUserMemoRepository) SaveMemo(userUid uint, targetUid uint, memo string) (models.UserMemo, error) {
	saved := models.UserMemo{UserUid: targetUid, Memo: memo, Updated: uint64(time.Now().UnixMilli())}
	table := configs.Env.Prefix + string(models.TABLE_USER_MEMO)
	// 탈퇴한 회원은 아이디가 비어 있다.
	err := r.db.QueryRow(fmt.Sprintf("SELECT name FROM %s%s WHERE uid = ? AND id <> '' LIMIT 1",
		configs.Env.Prefix, models.TABLE_USER), targetUid).Scan(&saved.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return saved, ErrMemoTarget
	}
	if err != nil {
		return saved, err
	}
	var others int
	if err := r.db.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE user_uid = ? AND target_uid <> ?", userUid, targetUid).Scan(&others); err != nil {
		return saved, err
	}
	if others >= models.MaxUserMemoCount {
		return saved, ErrMemoLimit
	}
	if _, err := r.db.Exec("INSERT INTO "+table+` (user_uid, target_uid, first_name, memo, updated) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE memo = VALUES(memo), updated = VALUES(updated)`,
		userUid, targetUid, saved.Name, memo, saved.Updated); err != nil {
		return saved, err
	}
	err = r.db.QueryRow("SELECT first_name FROM "+table+" WHERE user_uid = ? AND target_uid = ?", userUid, targetUid).Scan(&saved.FirstName)
	return saved, err
}
