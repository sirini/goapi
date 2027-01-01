package repositories

import (
	"database/sql"
	"errors"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

// 게시판 번호 하나를 받아, 글을 모두 비밀글로 두는 게시판인지 묻는 조건
const secretBoard = "EXISTS (SELECT 1 FROM {p}board_rule br WHERE br.board_uid = ? AND (br.own_only = 1 OR br.always_secret = 1))"

// 게시판마다 정하는 규칙과 그 규칙을 지키는지 확인할 때 쓰는 값
type BoardRuleRepository interface {
	CopyBoard(param models.BoardCopyParam) (uint, error)
	CountFiles(postUid uint) (uint, error)
	GetRule(boardUid uint) (models.BoardRuleParam, error)
	HasOthersComment(postUid uint) (bool, error)
	IsOlderThan(table models.Table, uid uint, days uint) (bool, error)
	SaveRule(param models.BoardRuleParam) error
}

type NuboBoardRuleRepository struct{ db *sql.DB }

func NewNuboBoardRuleRepository(db *sql.DB) *NuboBoardRuleRepository {
	return &NuboBoardRuleRepository{db: db}
}

func (r *NuboBoardRuleRepository) GetRule(boardUid uint) (models.BoardRuleParam, error) {
	return loadBoardRule(r.db, boardUid)
}

func loadBoardRule(db *sql.DB, boardUid uint) (models.BoardRuleParam, error) {
	found := models.BoardRuleParam{BoardUid: boardUid}
	rule := &found.Rule
	err := db.QueryRow(withPrefix(`SELECT lock_commented, lock_days, own_only, always_secret, min_length, max_length, max_files, max_file_mb, mail_new_post, header, footer
		FROM {p}board_rule WHERE board_uid = ?`), boardUid).Scan(&rule.LockCommented, &rule.LockDays, &rule.OwnOnly, &rule.AlwaysSecret,
		&rule.MinLength, &rule.MaxLength, &rule.MaxFiles, &rule.MaxFileMb, &rule.MailNewPost, &found.Header, &found.Footer)
	if errors.Is(err, sql.ErrNoRows) {
		return found, nil
	}
	return found, err
}

// SaveRule은 내 글만 보이는 게시판으로 바꿀 때 이미 있던 글도 비밀글로 바꾼다. 그러지 않으면 모아 보기와 검색에 남의 글이 나온다.
func (r *NuboBoardRuleRepository) SaveRule(param models.BoardRuleParam) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rule := param.Rule
	if _, err := tx.Exec(withPrefix(`REPLACE INTO {p}board_rule
		(board_uid, lock_commented, lock_days, own_only, always_secret, min_length, max_length, max_files, max_file_mb, mail_new_post, header, footer)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), param.BoardUid, rule.LockCommented, rule.LockDays, rule.OwnOnly, rule.AlwaysSecret,
		rule.MinLength, rule.MaxLength, rule.MaxFiles, rule.MaxFileMb, rule.MailNewPost, param.Header, param.Footer); err != nil {
		return err
	}
	if rule.OwnOnly {
		for _, query := range []string{
			"UPDATE {p}post SET status = ? WHERE board_uid = ? AND status = ?",
			"UPDATE {p}post_trash t JOIN {p}post p ON p.uid = t.post_uid SET t.status = ? WHERE p.board_uid = ? AND t.status = ?",
		} {
			if _, err := tx.Exec(withPrefix(query), models.CONTENT_SECRET, param.BoardUid, models.CONTENT_NORMAL); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	postsChanged(r.db)
	return nil
}

func (r *NuboBoardRuleRepository) HasOthersComment(postUid uint) (bool, error) {
	var found bool
	err := r.db.QueryRow(withPrefix(`SELECT EXISTS(SELECT 1 FROM {p}comment c JOIN {p}post p ON p.uid = c.post_uid
		WHERE c.post_uid = ? AND c.status <> ? AND (c.user_uid <> p.user_uid
			OR EXISTS(SELECT 1 FROM {p}anonymous_key k WHERE k.comment_uid = c.uid AND k.alias > 0)))`), postUid, models.CONTENT_REMOVED).Scan(&found)
	return found, err
}

func (r *NuboBoardRuleRepository) IsOlderThan(table models.Table, uid uint, days uint) (bool, error) {
	var submitted int64
	err := r.db.QueryRow(withPrefix("SELECT submitted FROM {p}"+string(table)+" WHERE uid = ?"), uid).Scan(&submitted)
	return err == nil && submitted < time.Now().AddDate(0, 0, -int(days)).UnixMilli(), err
}

func (r *NuboBoardRuleRepository) CountFiles(postUid uint) (uint, error) {
	var count uint
	err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}file WHERE post_uid = ?"), postUid).Scan(&count)
	return count, err
}

// CopyBoard는 설정, 분류, 추가 항목, 글 양식, 규칙, 들어올 수 있는 회원 그룹, 익명 여부가 같은 게시판을 만든다.
func (r *NuboBoardRuleRepository) CopyBoard(param models.BoardCopyParam) (uint, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(withPrefix(`INSERT INTO {p}board (id, name, group_uid, admin_uid, type, skin_key, info, row_count, width, use_category,
			level_list, level_view, level_write, level_comment, level_download, point_view, point_write, point_comment, point_download)
		SELECT ?, ?, group_uid, admin_uid, type, skin_key, info, row_count, width, use_category,
			level_list, level_view, level_write, level_comment, level_download, point_view, point_write, point_comment, point_download
		FROM {p}board WHERE uid = ?`), param.Id, param.Name, param.BoardUid)
	if copied, err := changedRows(result, err); err != nil || !copied {
		return 0, err
	}
	insertId, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, query := range []string{
		"INSERT INTO {p}board_category (board_uid, name, sort) SELECT ?, name, sort FROM {p}board_category WHERE board_uid = ? ORDER BY sort, uid",
		"INSERT INTO {p}board_field (board_uid, name, kind, options, hint, required, sort) SELECT ?, name, kind, options, hint, required, sort FROM {p}board_field WHERE board_uid = ? ORDER BY sort, uid",
		"INSERT INTO {p}board_template (board_uid, content) SELECT ?, content FROM {p}board_template WHERE board_uid = ?",
		`INSERT INTO {p}board_rule (board_uid, lock_commented, lock_days, own_only, always_secret, min_length, max_length, max_files, max_file_mb, mail_new_post, header, footer)
			SELECT ?, lock_commented, lock_days, own_only, always_secret, min_length, max_length, max_files, max_file_mb, mail_new_post, header, footer FROM {p}board_rule WHERE board_uid = ?`,
		"INSERT INTO {p}board_gate (board_uid, scope, " + gateLevels + ") SELECT ?, scope, " + gateLevels + " FROM {p}board_gate WHERE board_uid = ?",
		"INSERT INTO {p}anonymous_board (board_uid, user_uid) SELECT ?, user_uid FROM {p}anonymous_board WHERE board_uid = ?",
		"INSERT INTO {p}board_group (board_uid, group_uid) SELECT ?, group_uid FROM {p}board_group WHERE board_uid = ?",
	} {
		if _, err := tx.Exec(withPrefix(query), insertId, param.BoardUid); err != nil {
			return 0, err
		}
	}
	return uint(insertId), tx.Commit()
}

// 내 글만 보이는 게시판의 목록. 모두 최신순이고, 한 사람의 글만 보므로 따로 저장하지 않는다.
func (r *NuboBoardRepository) findOwnPosts(param models.BoardListParam) ([]models.BoardListItem, error) {
	conditions, args, ok := r.listConditions(param)
	if !ok {
		return []models.BoardListItem{}, nil
	}
	limit := param.Limit
	if param.NoticeCount < limit {
		limit -= param.NoticeCount
	}
	args = append([]any{models.CONTENT_REMOVED}, append(args, limit, (max(param.Page, 1)-1)*limit)...)
	items, err := r.scanListItems(listItemsQuery(withPrefix("SELECT p.uid FROM {p}post AS p WHERE "+conditions+" ORDER BY p.uid DESC LIMIT ? OFFSET ?"), "p.uid DESC"), args)
	if err != nil {
		return nil, err
	}
	return items, attachPostReactions(r.db, items, param.UserUid)
}

func (r *NuboBoardRepository) countOwnPosts(param models.BoardListParam) uint {
	conditions, args, ok := r.listConditions(param)
	if !ok {
		return 0
	}
	var count uint
	r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}post AS p WHERE "+conditions), args...).Scan(&count)
	return count
}

// SetCategory는 글의 분류만 바꾼다. 글을 고친 것이 아니므로 수정 시각은 그대로 둔다.
func (r *NuboManageRepository) SetCategory(postUid uint, categoryUid uint) (bool, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// 지우는 중인 분류로 옮기지 않도록 분류를 먼저 잠근다.
	category, err := pickCategoryTx(tx, `SELECT c.uid FROM {p}board_category c JOIN {p}post p ON p.board_uid = c.board_uid
		WHERE c.uid = ? AND p.uid = ? AND p.status <> ? LOCK IN SHARE MODE`, categoryUid, postUid, models.CONTENT_REMOVED)
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(withPrefix("UPDATE {p}post SET category_uid = ? WHERE uid = ?"), category, postUid); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	postsChanged(r.db)
	return true, nil
}
