package repositories

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

var (
	ErrAnonymousBoard    = errors.New("only an empty general or gallery board can be made anonymous")
	ErrAnonymousHasPosts = errors.New("a board that has had posts cannot be made anonymous")
)

// 익명 게시판. 글과 댓글에는 모두 같은 회원의 번호를 적고, 쓴 사람의 브라우저에만 있는 열쇠의 해시를 남긴다.
type AnonymousRepository interface {
	Enable(boardUid uint) error
	// 글이나 댓글을 아주 지울 때 내용까지 비운다.
	Erase(table models.Table, uid uint) error
	// 글 하나에 달린 댓글마다 붙이는 번호. 0은 글쓴이다.
	FindAliases(postUid uint) (map[uint]uint, error)
	GetState(boardUid uint) (models.AnonymousBoardState, error)
	IsKeyHolder(table models.Table, uid uint, key string) bool
	IsSharedWriter(userUid uint) (bool, error)
	// 이 게시판의 글에 적을 공용 회원의 번호. 익명 게시판이 아니면 0이다.
	WriterOf(boardUid uint) (uint, error)
}

type NuboAnonymousRepository struct{ db *sql.DB }

func NewNuboAnonymousRepository(db *sql.DB) *NuboAnonymousRepository {
	return &NuboAnonymousRepository{db: db}
}

func (r *NuboAnonymousRepository) WriterOf(boardUid uint) (uint, error) {
	return anonymousWriterOf(r.db, boardUid)
}

func anonymousWriterOf(db interface {
	QueryRow(query string, args ...any) *sql.Row
}, boardUid uint) (uint, error) {
	var uid uint
	err := db.QueryRow(withPrefix("SELECT user_uid FROM {p}anonymous_board WHERE board_uid = ?"), boardUid).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return uid, err
}

func (r *NuboAnonymousRepository) IsSharedWriter(userUid uint) (bool, error) {
	var found bool
	err := r.db.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}site_setting WHERE setting_key = ? AND setting_value = ?)"),
		models.AnonymousWriterSetting, strconv.FormatUint(uint64(userUid), 10)).Scan(&found)
	return found, err
}

func (r *NuboAnonymousRepository) GetState(boardUid uint) (models.AnonymousBoardState, error) {
	state := models.AnonymousBoardState{BoardUid: boardUid}
	var boardType models.Board
	err := r.db.QueryRow(withPrefix(`SELECT b.type, EXISTS(SELECT 1 FROM {p}anonymous_board a WHERE a.board_uid = b.uid),
		EXISTS(SELECT 1 FROM {p}post p WHERE p.board_uid = b.uid) FROM {p}board b WHERE b.uid = ?`), boardUid).Scan(&boardType, &state.Anonymous, &state.HasPosts)
	state.TypeOk = boardType.CanBeAnonymous()
	return state, err
}

// Enable은 빈 게시판을 익명 게시판으로 바꾼다. 되돌리는 함수는 일부러 두지 않는다.
func (r *NuboAnonymousRepository) Enable(boardUid uint) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var boardType models.Board
	// 글을 넣는 쪽도 게시판 행을 함께 잠그므로 확인하는 사이에 글이 들어오지 못한다.
	if err := tx.QueryRow(withPrefix("SELECT type FROM {p}board WHERE uid = ? FOR UPDATE"), boardUid).Scan(&boardType); errors.Is(err, sql.ErrNoRows) {
		return ErrAnonymousBoard
	} else if err != nil {
		return err
	}
	if !boardType.CanBeAnonymous() {
		return ErrAnonymousBoard
	}
	if writerUid, err := anonymousWriterOf(tx, boardUid); err != nil || writerUid > 0 {
		return err
	}
	var hasPosts bool
	if err := tx.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}post WHERE board_uid = ?)"), boardUid).Scan(&hasPosts); err != nil {
		return err
	}
	if hasPosts {
		return ErrAnonymousHasPosts
	}
	writerUid, err := sharedWriterTx(tx)
	if err != nil {
		return err
	}
	for _, step := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO {p}anonymous_board (board_uid, user_uid) VALUES (?, ?)", []any{boardUid, writerUid}},
		// 글보다 먼저 올린 사진과 쓰던 글에도 회원 번호가 있다.
		{"UPDATE {p}image SET user_uid = ? WHERE board_uid = ?", []any{writerUid, boardUid}},
		{"DELETE FROM {p}post_draft WHERE board_uid = ?", []any{boardUid}},
		{"UPDATE {p}board SET point_view = 0, point_write = 0, point_comment = 0, point_download = 0 WHERE uid = ?", []any{boardUid}},
		{"UPDATE {p}board_rule SET own_only = 0, always_secret = 0, mail_new_post = 0 WHERE board_uid = ?", []any{boardUid}},
	} {
		if _, err := tx.Exec(withPrefix(step.query), step.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// 공용 회원을 한 번만 만든다. 비밀번호가 비어 있고 차단한 회원이라 아무도 로그인할 수 없다.
func sharedWriterTx(tx *sql.Tx) (uint, error) {
	var uid uint
	err := tx.QueryRow(withPrefix(`SELECT u.uid FROM {p}site_setting s JOIN {p}user u ON u.uid = s.setting_value
		WHERE s.setting_key = ? FOR UPDATE`), models.AnonymousWriterSetting).Scan(&uid)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return uid, err
	}
	name := models.AnonymousName
	for i := 2; ; i++ {
		var taken bool
		if err := tx.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}user WHERE name = ?)"), name).Scan(&taken); err != nil {
			return 0, err
		}
		if !taken {
			break
		}
		name = fmt.Sprintf("%s_%d", models.AnonymousName, i)
	}
	result, err := tx.Exec(withPrefix(`INSERT INTO {p}user (id, name, password, profile, level, point, signature, signup, signin, blocked)
		VALUES ('anonymous@no-email.invalid', ?, '', '', 0, 0, '', ?, 0, 1)`), name, time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	insertId, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(withPrefix("REPLACE INTO {p}site_setting (setting_key, setting_value) VALUES (?, ?)"), models.AnonymousWriterSetting, strconv.FormatInt(insertId, 10))
	return uint(insertId), err
}

// 글 번호를 함께 넣어, 같은 열쇠를 여러 글에 쓰더라도 해시로는 이을 수 없게 한다.
func anonymousHash(postUid uint, key string) []byte {
	sum := sha256.Sum256(fmt.Appendf(nil, "%d:%s", postUid, key))
	return sum[:]
}

func (r *NuboAnonymousRepository) IsKeyHolder(table models.Table, uid uint, key string) bool {
	if key == "" || uid < 1 {
		return false
	}
	query := "SELECT post_uid, key_hash FROM {p}anonymous_key WHERE post_uid = ? AND comment_uid = 0"
	if table == models.TABLE_COMMENT {
		query = "SELECT post_uid, key_hash FROM {p}anonymous_key WHERE comment_uid = ?"
	}
	var postUid uint
	var hash []byte
	if err := r.db.QueryRow(withPrefix(query), uid).Scan(&postUid, &hash); err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(hash, anonymousHash(postUid, key)) == 1
}

func (r *NuboAnonymousRepository) FindAliases(postUid uint) (map[uint]uint, error) {
	rows, err := r.db.Query(withPrefix("SELECT comment_uid, alias FROM {p}anonymous_key WHERE post_uid = ? AND comment_uid > 0"), postUid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	aliases := make(map[uint]uint)
	for rows.Next() {
		var commentUid, alias uint
		if err := rows.Scan(&commentUid, &alias); err != nil {
			return nil, err
		}
		aliases[commentUid] = alias
	}
	return aliases, rows.Err()
}

func (r *NuboAnonymousRepository) Erase(table models.Table, uid uint) error {
	queries := []string{"UPDATE {p}comment SET content = '' WHERE uid = ?"}
	if table == models.TABLE_POST {
		queries = []string{
			"UPDATE {p}post SET title = '', content = '' WHERE uid = ?",
			"UPDATE {p}comment SET content = '' WHERE post_uid = ?",
			"DELETE FROM {p}anonymous_key WHERE post_uid = ?",
		}
	}
	for _, query := range queries {
		if _, err := r.db.Exec(withPrefix(query), uid); err != nil {
			return err
		}
	}
	return nil
}

func savePostKeyTx(tx *sql.Tx, postUid uint, key string) error {
	_, err := tx.ExecContext(models.OnlyPost(postUid), withPrefix("INSERT INTO {p}anonymous_key (post_uid, comment_uid, alias, key_hash) VALUES (?, 0, 0, ?)"), postUid, anonymousHash(postUid, key))
	return err
}

// 같은 글에서 같은 열쇠로 쓴 댓글에는 같은 번호를 준다.
func saveCommentKeyTx(tx *sql.Tx, postUid uint, commentUid uint, key string) error {
	// 두 사람이 함께 처음 댓글을 달아도 같은 번호를 받지 않도록 글을 잠근다.
	var locked uint
	if err := tx.QueryRow(withPrefix("SELECT uid FROM {p}post WHERE uid = ? FOR UPDATE"), postUid).Scan(&locked); err != nil {
		return err
	}
	hash := anonymousHash(postUid, key)
	var alias uint
	err := tx.QueryRow(withPrefix("SELECT alias FROM {p}anonymous_key WHERE post_uid = ? AND key_hash = ? LIMIT 1"), postUid, hash).Scan(&alias)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRow(withPrefix("SELECT COALESCE(MAX(alias), 0) + 1 FROM {p}anonymous_key WHERE post_uid = ?"), postUid).Scan(&alias)
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(models.OnlyPost(postUid), withPrefix("INSERT INTO {p}anonymous_key (post_uid, comment_uid, alias, key_hash) VALUES (?, ?, ?, ?)"), postUid, commentUid, alias, hash)
	return err
}
