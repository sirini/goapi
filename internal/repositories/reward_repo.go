package repositories

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

type RewardRepository interface {
	UpdateUserLevel(userUid uint, level int) (bool, error)
	GetPointHistory(userUid uint, limit int) ([]models.PointHistoryItem, error)
	// limit에 이르면 더 세지 않는다. 글을 많이 쓴 회원도 금방 끝난다.
	CountUserPosts(userUid uint, limit int) int
	CountUserComments(userUid uint, limit int) int
	CountPostReactions(postUid uint) int
	FindUserUidsByNames(names []string) ([]uint, error)
	InsertCommentHelpful(commentUid uint, userUid uint) (bool, error)
	CountCommentHelpful(commentUid uint) int
	GetCommentMeta(commentUid uint) (boardUid uint, postUid uint, writerUid uint, err error)
}

type NuboRewardRepository struct {
	db *sql.DB
}

func NewNuboRewardRepository(db *sql.DB) *NuboRewardRepository {
	return &NuboRewardRepository{db: db}
}

// 자동 레벨업은 일반 회원(Lv.1~8)의 승급만 허용하며, 관리자(Lv.9) 승격이나 강등을 원천 차단한다.
func (r *NuboRewardRepository) UpdateUserLevel(userUid uint, level int) (bool, error) {
	if r == nil || r.db == nil || userUid < 1 || level < 1 || level >= 9 {
		return false, nil
	}
	query := fmt.Sprintf(`UPDATE %s%s SET level = ?
		WHERE uid = ? AND level > 0 AND level < 9 AND level < ? LIMIT 1`,
		configs.Env.Prefix, models.TABLE_USER)
	res, err := r.db.Exec(query, level, userUid, level)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (r *NuboRewardRepository) GetPointHistory(userUid uint, limit int) ([]models.PointHistoryItem, error) {
	items := make([]models.PointHistoryItem, 0)
	if r == nil || r.db == nil || userUid < 1 {
		return items, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	query := fmt.Sprintf(`SELECT ph.uid, ph.board_uid, COALESCE(b.id, ''), COALESCE(b.name, ''), ph.action, ph.point, ph.created
		FROM %s%s AS ph
		LEFT JOIN %s%s AS b ON b.uid = ph.board_uid
		WHERE ph.user_uid = ?
		ORDER BY ph.uid DESC
		LIMIT ?`,
		configs.Env.Prefix, models.TABLE_POINT_HISTORY,
		configs.Env.Prefix, models.TABLE_BOARD)
	rows, err := r.db.Query(query, userUid, limit)
	if err != nil {
		return items, err
	}
	defer rows.Close()

	for rows.Next() {
		var item models.PointHistoryItem
		var actionCode uint
		if err := rows.Scan(&item.Uid, &item.BoardUid, &item.BoardId, &item.BoardName, &actionCode, &item.Point, &item.Created); err != nil {
			return items, err
		}
		action := models.PointAction(actionCode)
		item.Action = action.String()
		if action.IsSiteWide() {
			item.BoardUid, item.BoardId, item.BoardName = 0, "", ""
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *NuboRewardRepository) CountUserPosts(userUid uint, limit int) int {
	if r == nil || r.db == nil || userUid < 1 {
		return 0
	}
	var count int
	query := fmt.Sprintf(`SELECT COUNT(*) FROM (SELECT 1 FROM %s%s WHERE user_uid = ? AND status != ? LIMIT ?) AS found`,
		configs.Env.Prefix, models.TABLE_POST)
	_ = r.db.QueryRow(query, userUid, models.CONTENT_REMOVED, limit).Scan(&count)
	return count
}

func (r *NuboRewardRepository) CountUserComments(userUid uint, limit int) int {
	if r == nil || r.db == nil || userUid < 1 {
		return 0
	}
	var count int
	query := fmt.Sprintf(`SELECT COUNT(*) FROM (SELECT 1 FROM %s%s WHERE user_uid = ? AND status != ? LIMIT ?) AS found`,
		configs.Env.Prefix, models.TABLE_COMMENT)
	_ = r.db.QueryRow(query, userUid, models.CONTENT_REMOVED, limit).Scan(&count)
	return count
}

func (r *NuboRewardRepository) CountPostReactions(postUid uint) int {
	if r == nil || r.db == nil || postUid < 1 {
		return 0
	}
	var count int
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s%s WHERE post_uid = ? AND reaction_type > 0`,
		configs.Env.Prefix, models.TABLE_POST_LIKE)
	_ = r.db.QueryRow(query, postUid).Scan(&count)
	return count
}

func (r *NuboRewardRepository) FindUserUidsByNames(names []string) ([]uint, error) {
	uids := make([]uint, 0)
	if r == nil || r.db == nil || len(names) == 0 {
		return uids, nil
	}
	placeholders := make([]string, len(names))
	args := make([]any, len(names))
	for i, name := range names {
		placeholders[i] = "?"
		args[i] = name
	}
	query := fmt.Sprintf(`SELECT uid FROM %s%s WHERE blocked = 0 AND name IN (%s)`,
		configs.Env.Prefix, models.TABLE_USER, strings.Join(placeholders, ","))
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return uids, err
	}
	defer rows.Close()

	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			return uids, err
		}
		if uid > 0 {
			uids = append(uids, uid)
		}
	}
	return uids, rows.Err()
}

func (r *NuboRewardRepository) InsertCommentHelpful(commentUid uint, userUid uint) (bool, error) {
	if r == nil || r.db == nil || commentUid < 1 || userUid < 1 {
		return false, nil
	}
	query := fmt.Sprintf(`INSERT IGNORE INTO %s%s (comment_uid, user_uid, created) VALUES (?, ?, ?)`,
		configs.Env.Prefix, models.TABLE_COMMENT_HELPFUL)
	res, err := r.db.Exec(query, commentUid, userUid, uint64(time.Now().UnixMilli()))
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (r *NuboRewardRepository) CountCommentHelpful(commentUid uint) int {
	if r == nil || r.db == nil || commentUid < 1 {
		return 0
	}
	var count int
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s%s WHERE comment_uid = ?`,
		configs.Env.Prefix, models.TABLE_COMMENT_HELPFUL)
	_ = r.db.QueryRow(query, commentUid).Scan(&count)
	return count
}

func (r *NuboRewardRepository) GetCommentMeta(commentUid uint) (uint, uint, uint, error) {
	if r == nil || r.db == nil || commentUid < 1 {
		return 0, 0, 0, sql.ErrNoRows
	}
	var boardUid, postUid, writerUid uint
	var status int
	query := fmt.Sprintf(`SELECT board_uid, post_uid, user_uid, status FROM %s%s WHERE uid = ? LIMIT 1`,
		configs.Env.Prefix, models.TABLE_COMMENT)
	err := r.db.QueryRow(query, commentUid).Scan(&boardUid, &postUid, &writerUid, &status)
	if err != nil {
		return 0, 0, 0, err
	}
	if models.Status(status) == models.CONTENT_REMOVED {
		return 0, 0, 0, fmt.Errorf("comment is removed")
	}
	return boardUid, postUid, writerUid, nil
}
