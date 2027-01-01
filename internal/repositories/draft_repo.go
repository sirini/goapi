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
	FindDueDrafts(now uint64, limit int) ([]models.PostDraft, error)
	ClaimDraft(draft models.PostDraft, note string) (bool, error)
	TakeInterruptedDrafts(note string, next string) ([]models.PostDraft, error)
	SetPublishAt(param models.PublishDraftParam) error
	SavePublishResult(uid uint, publishAt uint64, failure string) error
	GetTemplate(boardUid uint) (string, error)
	SaveTemplate(param models.BoardTemplateParam) error
	FindReactors(postUid uint) (models.PostReactorList, error)
}

type NuboDraftRepository struct{ db *sql.DB }

func NewNuboDraftRepository(db *sql.DB) *NuboDraftRepository { return &NuboDraftRepository{db: db} }

func (r *NuboDraftRepository) FindDrafts(userUid uint) ([]models.PostDraft, error) {
	drafts := make([]models.PostDraft, 0)
	rows, err := r.db.Query(withPrefix(`SELECT d.uid, b.id, b.name, d.title, d.modified, d.publish_at, d.publish_error FROM {p}post_draft d JOIN {p}board b ON b.uid = d.board_uid
		WHERE d.user_uid = ? ORDER BY d.modified DESC, d.uid DESC LIMIT ?`), userUid, models.MaxPostDrafts)
	if err != nil {
		return drafts, err
	}
	defer rows.Close()
	for rows.Next() {
		draft := models.PostDraft{}
		if err := rows.Scan(&draft.Uid, &draft.BoardId, &draft.BoardName, &draft.Title, &draft.Modified, &draft.PublishAt, &draft.PublishError); err != nil {
			return drafts, err
		}
		drafts = append(drafts, draft)
	}
	return drafts, rows.Err()
}

func (r *NuboDraftRepository) GetDraft(userUid uint, uid uint) (models.PostDraft, error) {
	draft := models.PostDraft{}
	err := r.db.QueryRow(withPrefix(`SELECT d.uid, d.user_uid, d.board_uid, b.id, b.name, d.title, d.data, d.modified, d.publish_at, d.publish_error FROM {p}post_draft d JOIN {p}board b ON b.uid = d.board_uid
		WHERE d.uid = ? AND d.user_uid = ?`), uid, userUid).
		Scan(&draft.Uid, &draft.UserUid, &draft.BoardUid, &draft.BoardId, &draft.BoardName, &draft.Title, &draft.Data, &draft.Modified, &draft.PublishAt, &draft.PublishError)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrDraftGone
	}
	return draft, err
}

// 올릴 시각이 된 글. 한 회원의 글이 한꺼번에 몰리지 않게 회원마다 하나씩 준다.
func (r *NuboDraftRepository) FindDueDrafts(now uint64, limit int) ([]models.PostDraft, error) {
	rows, err := r.db.Query(withPrefix(`SELECT d.uid, d.user_uid, d.publish_at FROM {p}post_draft d
		WHERE d.publish_at BETWEEN 1 AND ? AND NOT EXISTS (SELECT 1 FROM {p}post_draft e WHERE e.user_uid = d.user_uid AND e.publish_at > 0
			AND (e.publish_at < d.publish_at OR (e.publish_at = d.publish_at AND e.uid < d.uid))) ORDER BY d.publish_at, d.uid LIMIT ?`), now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	due := make([]models.PostDraft, 0)
	for rows.Next() {
		draft := models.PostDraft{}
		if err := rows.Scan(&draft.Uid, &draft.UserUid, &draft.PublishAt); err != nil {
			return nil, err
		}
		due = append(due, draft)
	}
	return due, rows.Err()
}

// 올리기 전에 예약을 먼저 지운다. 올리는 도중에 서버가 멈춰도 같은 글이 두 번 올라가지 않는다.
func (r *NuboDraftRepository) ClaimDraft(draft models.PostDraft, note string) (bool, error) {
	result, err := r.db.Exec(withPrefix("UPDATE {p}post_draft SET publish_at = 0, publish_error = ? WHERE uid = ? AND publish_at = ?"), note, draft.Uid, draft.PublishAt)
	return changedRows(result, err)
}

// TakeInterruptedDrafts는 올리다가 멈춘 글을 찾아 표시를 바꾼다. 표시를 바꾼 쪽만 받으므로 두 서버가 함께 불러도 한 번만 알린다.
func (r *NuboDraftRepository) TakeInterruptedDrafts(note string, next string) ([]models.PostDraft, error) {
	rows, err := r.db.Query(withPrefix("SELECT uid, user_uid FROM {p}post_draft WHERE publish_error = ? AND publish_at = 0"), note)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := make([]models.PostDraft, 0)
	for rows.Next() {
		draft := models.PostDraft{}
		if err := rows.Scan(&draft.Uid, &draft.UserUid); err != nil {
			return nil, err
		}
		found = append(found, draft)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	taken := make([]models.PostDraft, 0, len(found))
	for _, draft := range found {
		changed, err := changedRows(r.db.Exec(withPrefix("UPDATE {p}post_draft SET publish_error = ? WHERE uid = ? AND publish_error = ? AND publish_at = 0"), next, draft.Uid, note))
		if err != nil {
			return taken, err
		}
		if changed {
			taken = append(taken, draft)
		}
	}
	return taken, nil
}

func (r *NuboDraftRepository) SetPublishAt(param models.PublishDraftParam) error {
	_, err := r.db.Exec(withPrefix("UPDATE {p}post_draft SET publish_at = ?, publish_error = '' WHERE uid = ? AND user_uid = ?"), param.PublishAt, param.Uid, param.UserUid)
	return err
}

func (r *NuboDraftRepository) SavePublishResult(uid uint, publishAt uint64, failure string) error {
	_, err := r.db.Exec(withPrefix("UPDATE {p}post_draft SET publish_at = ?, publish_error = ? WHERE uid = ?"), publishAt, failure, uid)
	return err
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
		// 예약한 글을 이어 쓰는 화면이 예약된 것을 알도록 시각도 돌려준다.
		err := tx.QueryRow(withPrefix("SELECT publish_at FROM {p}post_draft WHERE uid = ? AND user_uid = ?"), param.Uid, param.UserUid).Scan(&draft.PublishAt)
		if errors.Is(err, sql.ErrNoRows) {
			return draft, ErrDraftGone
		}
		if err != nil {
			return draft, err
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
