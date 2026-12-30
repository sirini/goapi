package repositories

import (
	"database/sql"
	"errors"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

var (
	ErrDraftGone  = errors.New("draft not found")
	ErrDraftLimit = errors.New("too many drafts")
)

// 쓰다 만 글과 게시판의 글 양식. 쓰다 만 글은 모두 그 회원 자신의 것만 다룬다.
type DraftRepository interface {
	FindDrafts(userUid uint) ([]models.PostDraft, error)
	GetDraft(userUid uint, uid uint) (models.PostDraft, error)
	RemoveDraft(userUid uint, uid uint) error
	SaveDraft(param models.PostDraftParam) (models.PostDraft, error)
	GetTemplate(boardUid uint) (string, error)
	SaveTemplate(param models.BoardTemplateParam) error
	FindReactors(postUid uint) (models.PostReactorList, error)
}

type NuboDraftRepository struct{ db *sql.DB }

func NewNuboDraftRepository(db *sql.DB) *NuboDraftRepository { return &NuboDraftRepository{db: db} }

func (r *NuboDraftRepository) FindDrafts(userUid uint) ([]models.PostDraft, error) {
	drafts := make([]models.PostDraft, 0)
	rows, err := r.db.Query(withPrefix(`SELECT d.uid, b.id, b.name, d.title, d.modified FROM {p}post_draft d JOIN {p}board b ON b.uid = d.board_uid
		WHERE d.user_uid = ? ORDER BY d.modified DESC, d.uid DESC LIMIT ?`), userUid, models.MaxPostDrafts)
	if err != nil {
		return drafts, err
	}
	defer rows.Close()
	for rows.Next() {
		draft := models.PostDraft{}
		if err := rows.Scan(&draft.Uid, &draft.BoardId, &draft.BoardName, &draft.Title, &draft.Modified); err != nil {
			return drafts, err
		}
		drafts = append(drafts, draft)
	}
	return drafts, rows.Err()
}

func (r *NuboDraftRepository) GetDraft(userUid uint, uid uint) (models.PostDraft, error) {
	draft := models.PostDraft{}
	err := r.db.QueryRow(withPrefix(`SELECT d.uid, b.id, b.name, d.title, d.data, d.modified FROM {p}post_draft d JOIN {p}board b ON b.uid = d.board_uid
		WHERE d.uid = ? AND d.user_uid = ?`), uid, userUid).Scan(&draft.Uid, &draft.BoardId, &draft.BoardName, &draft.Title, &draft.Data, &draft.Modified)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrDraftGone
	}
	return draft, err
}

func (r *NuboDraftRepository) RemoveDraft(userUid uint, uid uint) error {
	_, err := r.db.Exec(withPrefix("DELETE FROM {p}post_draft WHERE uid = ? AND user_uid = ?"), uid, userUid)
	return err
}

// 지운 것을 다시 저장하면 되살리지 않고 ErrDraftGone을 돌려준다. 다른 기기에서 이미 올린 글일 수 있기 때문이다.
func (r *NuboDraftRepository) SaveDraft(param models.PostDraftParam) (models.PostDraft, error) {
	draft := models.PostDraft{Uid: param.Uid, Title: param.Title, Modified: uint64(time.Now().UnixMilli())}
	tx, err := r.db.Begin()
	if err != nil {
		return draft, err
	}
	defer tx.Rollback()
	// 같은 회원의 저장을 차례로 하게 해서 개수 제한을 넘지 않게 한다.
	var locked uint
	if err := tx.QueryRow(withPrefix("SELECT uid FROM {p}user WHERE uid = ? FOR UPDATE"), param.UserUid).Scan(&locked); err != nil {
		return draft, err
	}
	if param.Uid > 0 {
		var found bool
		if err := tx.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}post_draft WHERE uid = ? AND user_uid = ?)"), param.Uid, param.UserUid).Scan(&found); err != nil {
			return draft, err
		}
		if !found {
			return draft, ErrDraftGone
		}
		if _, err := tx.Exec(withPrefix("UPDATE {p}post_draft SET board_uid = ?, title = ?, data = ?, modified = ? WHERE uid = ?"),
			param.BoardUid, param.Title, param.Data, draft.Modified, param.Uid); err != nil {
			return draft, err
		}
		return draft, tx.Commit()
	}
	var count int
	if err := tx.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}post_draft WHERE user_uid = ?"), param.UserUid).Scan(&count); err != nil {
		return draft, err
	}
	if count >= models.MaxPostDrafts {
		return draft, ErrDraftLimit
	}
	result, err := tx.Exec(withPrefix("INSERT INTO {p}post_draft (user_uid, board_uid, title, data, modified) VALUES (?, ?, ?, ?, ?)"),
		param.UserUid, param.BoardUid, param.Title, param.Data, draft.Modified)
	if err != nil {
		return draft, err
	}
	insertId, err := result.LastInsertId()
	if err != nil {
		return draft, err
	}
	draft.Uid = uint(insertId)
	return draft, tx.Commit()
}

func (r *NuboDraftRepository) GetTemplate(boardUid uint) (string, error) {
	var content string
	err := r.db.QueryRow(withPrefix("SELECT content FROM {p}board_template WHERE board_uid = ?"), boardUid).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return content, err
}

func (r *NuboDraftRepository) SaveTemplate(param models.BoardTemplateParam) error {
	if param.Content == "" {
		_, err := r.db.Exec(withPrefix("DELETE FROM {p}board_template WHERE board_uid = ?"), param.BoardUid)
		return err
	}
	_, err := r.db.Exec(withPrefix("INSERT INTO {p}board_template (board_uid, content) VALUES (?, ?) ON DUPLICATE KEY UPDATE content = VALUES(content)"), param.BoardUid, param.Content)
	return err
}

// 최근에 반응한 회원부터 정한 수만큼 준다. Total은 모두의 수다.
func (r *NuboDraftRepository) FindReactors(postUid uint) (models.PostReactorList, error) {
	list := models.PostReactorList{Items: make([]models.PostReactor, 0)}
	if err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}post_like WHERE post_uid = ? AND reaction_type > 0"), postUid).Scan(&list.Total); err != nil {
		return list, err
	}
	rows, err := r.db.Query(withPrefix(`SELECT u.uid, u.name, u.profile, l.reaction_type, l.timestamp FROM {p}post_like l JOIN {p}user u ON u.uid = l.user_uid
		WHERE l.post_uid = ? AND l.reaction_type > 0 ORDER BY l.timestamp DESC, l.uid DESC LIMIT ?`), postUid, models.MaxReactorsToReturn)
	if err != nil {
		return list, err
	}
	defer rows.Close()
	for rows.Next() {
		item, reaction := models.PostReactor{}, models.REACTION_NONE
		if err := rows.Scan(&item.UserUid, &item.Name, &item.Profile, &reaction, &item.Timestamp); err != nil {
			return list, err
		}
		item.Reaction = reaction.APIValue()
		list.Items = append(list.Items, item)
	}
	return list, rows.Err()
}
