package repositories

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

var ErrPollStarted = errors.New("a poll with votes cannot be changed")

// 글에 더하는 두 가지, 게시판이 정한 추가 입력 항목과 투표를 저장한다.
type PostExtraRepository interface {
	GetBoardFields(boardUid uint) ([]models.BoardField, error)
	SaveBoardFields(boardUid uint, fields []models.BoardField) error
	GetPostFields(postUid uint) ([]models.PostField, error)
	GetPoll(postUid uint, userUid uint) (*models.Poll, error)
	SaveVote(param models.PollVoteParam, now uint64) error
}

type NuboPostExtraRepository struct{ db *sql.DB }

func NewNuboPostExtraRepository(db *sql.DB) *NuboPostExtraRepository {
	return &NuboPostExtraRepository{db: db}
}

func (r *NuboPostExtraRepository) GetBoardFields(boardUid uint) ([]models.BoardField, error) {
	return rememberList(r.db, "board-fields", []any{boardUid}, func() ([]models.BoardField, error) {
		fields := make([]models.BoardField, 0)
		rows, err := r.db.Query(withPrefix("SELECT uid, name, kind, COALESCE(options, ''), hint, required FROM {p}board_field WHERE board_uid = ? ORDER BY sort, uid"), boardUid)
		if err != nil {
			return fields, err
		}
		defer rows.Close()
		for rows.Next() {
			field, options := models.BoardField{}, ""
			if err := rows.Scan(&field.Uid, &field.Name, &field.Kind, &options, &field.Hint, &field.Required); err != nil {
				return fields, err
			}
			field.Options = make([]string, 0)
			if options != "" {
				if err := json.Unmarshal([]byte(options), &field.Options); err != nil {
					return fields, err
				}
			}
			fields = append(fields, field)
		}
		return fields, rows.Err()
	}, models.TABLE_BOARD_FIELD)
}

// 목록에 없는 항목은 글에 적어 둔 값과 함께 지운다. 다른 게시판의 항목은 건드리지 않는다.
func (r *NuboPostExtraRepository) SaveBoardFields(boardUid uint, fields []models.BoardField) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	keep := []uint{0}
	for _, field := range fields {
		if field.Uid > 0 {
			keep = append(keep, field.Uid)
		}
	}
	placeholders, args := uidArgs(keep)
	if _, err := tx.Exec(withPrefix("DELETE FROM {p}board_field WHERE board_uid = ? AND uid NOT IN ("+placeholders+")"), append([]any{boardUid}, args...)...); err != nil {
		return err
	}
	for i, field := range fields {
		options, err := json.Marshal(field.Options)
		if err != nil {
			return err
		}
		if field.Uid > 0 {
			_, err = tx.Exec(withPrefix("UPDATE {p}board_field SET name = ?, kind = ?, options = ?, hint = ?, required = ?, sort = ? WHERE uid = ? AND board_uid = ?"),
				field.Name, field.Kind, options, field.Hint, field.Required, i, field.Uid, boardUid)
		} else {
			_, err = tx.Exec(withPrefix("INSERT INTO {p}board_field (board_uid, name, kind, options, hint, required, sort) VALUES (?, ?, ?, ?, ?, ?, ?)"),
				boardUid, field.Name, field.Kind, options, field.Hint, field.Required, i)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *NuboPostExtraRepository) GetPostFields(postUid uint) ([]models.PostField, error) {
	return rememberPost(r.db, "post-fields", postUid, nil, func() ([]models.PostField, error) {
		fields := make([]models.PostField, 0)
		rows, err := r.db.Query(withPrefix(`SELECT f.uid, f.name, f.kind, v.value FROM {p}post_field v
			JOIN {p}board_field f ON f.uid = v.field_uid JOIN {p}post p ON p.uid = v.post_uid AND p.board_uid = f.board_uid
			WHERE v.post_uid = ? ORDER BY f.sort, f.uid`), postUid)
		if err != nil {
			return fields, err
		}
		defer rows.Close()
		for rows.Next() {
			field := models.PostField{}
			if err := rows.Scan(&field.Uid, &field.Name, &field.Kind, &field.Value); err != nil {
				return fields, err
			}
			fields = append(fields, field)
		}
		return fields, rows.Err()
	}, models.TABLE_POST_FIELD, models.TABLE_BOARD_FIELD, models.TABLE_POST)
}

// 글에 붙은 투표와 지금까지의 표. 투표가 없으면 nil이다.
func (r *NuboPostExtraRepository) GetPoll(postUid uint, userUid uint) (*models.Poll, error) {
	poll := &models.Poll{Choices: make([]models.PollChoice, 0), Mine: make([]uint, 0)}
	err := r.db.QueryRow(withPrefix(`SELECT question, max_choices, ends,
		(SELECT COUNT(DISTINCT user_uid) FROM {p}poll_vote WHERE post_uid = {p}poll.post_uid) FROM {p}poll WHERE post_uid = ?`), postUid).
		Scan(&poll.Question, &poll.Max, &poll.Ends, &poll.Voters)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	poll.Closed = poll.Ends > 0 && poll.Ends <= uint64(time.Now().UnixMilli())
	rows, err := r.db.Query(withPrefix(`SELECT c.uid, c.label, c.imported, COUNT(v.user_uid), COALESCE(SUM(v.user_uid = ?), 0)
		FROM {p}poll_choice c LEFT JOIN {p}poll_vote v ON v.choice_uid = c.uid
		WHERE c.post_uid = ? GROUP BY c.uid, c.label, c.imported ORDER BY c.uid`), userUid, postUid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		choice := models.PollChoice{}
		var imported uint
		var mine bool
		if err := rows.Scan(&choice.Uid, &choice.Label, &imported, &choice.Votes, &mine); err != nil {
			return nil, err
		}
		choice.Votes += imported
		poll.Voters += imported
		if mine && userUid > 0 {
			poll.Mine = append(poll.Mine, choice.Uid)
		}
		poll.Choices = append(poll.Choices, choice)
	}
	return poll, rows.Err()
}

var (
	ErrPollClosed  = errors.New("this poll is closed")
	ErrPollChoices = errors.New("invalid poll choices")
)

// 고른 것을 저장한다. 끝나기 전에는 다시 고를 수 있고, 고른 것이 없으면 참여를 취소한다.
func (r *NuboPostExtraRepository) SaveVote(param models.PollVoteParam, now uint64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var limit uint
	var ends uint64
	// 같은 투표에 동시에 들어온 표는 차례로 처리한다.
	if err := tx.QueryRow(withPrefix("SELECT max_choices, ends FROM {p}poll WHERE post_uid = ? FOR UPDATE"), param.PostUid).Scan(&limit, &ends); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPollChoices
		}
		return err
	}
	if ends > 0 && ends <= now {
		return ErrPollClosed
	}
	choices := slices.Compact(slices.Sorted(slices.Values(param.Choices)))
	if uint(len(choices)) > limit {
		return ErrPollChoices
	}
	if _, err := tx.Exec(withPrefix("DELETE FROM {p}poll_vote WHERE post_uid = ? AND user_uid = ?"), param.PostUid, param.UserUid); err != nil {
		return err
	}
	if len(choices) > 0 {
		placeholders, args := uidArgs(choices)
		result, err := tx.Exec(withPrefix(`INSERT INTO {p}poll_vote (post_uid, user_uid, choice_uid, created)
			SELECT post_uid, ?, uid, ? FROM {p}poll_choice WHERE post_uid = ? AND uid IN (`+placeholders+")"), append([]any{param.UserUid, now, param.PostUid}, args...)...)
		if err != nil {
			return err
		}
		if saved, err := result.RowsAffected(); err != nil || saved != int64(len(choices)) {
			return ErrPollChoices
		}
	}
	return tx.Commit()
}

// 글과 함께 저장한다. 값은 서비스가 이미 확인하고 다듬었다.
func savePostExtrasTx(tx *sql.Tx, postUid uint, fields *map[uint]string, poll *models.PollParam) error {
	ctx := models.OnlyPost(postUid)
	if fields != nil {
		for uid, value := range *fields {
			query, args := "DELETE FROM {p}post_field WHERE post_uid = ? AND field_uid = ?", []any{postUid, uid}
			if value != "" {
				query, args = "INSERT INTO {p}post_field (post_uid, field_uid, value) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)", append(args, value)
			}
			if _, err := tx.ExecContext(ctx, withPrefix(query), args...); err != nil {
				return err
			}
		}
	}
	if poll == nil {
		return nil
	}
	if poll.Remove {
		_, err := tx.ExecContext(ctx, withPrefix("DELETE FROM {p}poll WHERE post_uid = ?"), postUid)
		return err
	}
	return savePollTx(tx, postUid, poll)
}

func savePollTx(tx *sql.Tx, postUid uint, poll *models.PollParam) error {
	ctx := models.OnlyPost(postUid)
	if _, err := tx.ExecContext(ctx, withPrefix(`INSERT INTO {p}poll (post_uid, question, max_choices, ends, created) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE ends = VALUES(ends)`), postUid, poll.Question, poll.Max, poll.Ends, time.Now().UnixMilli()); err != nil {
		return err
	}
	var question string
	var limit, votes uint
	if err := tx.QueryRow(withPrefix(`SELECT question, max_choices, (SELECT COUNT(*) FROM {p}poll_vote WHERE post_uid = {p}poll.post_uid) +
		(SELECT COALESCE(SUM(imported), 0) FROM {p}poll_choice WHERE post_uid = {p}poll.post_uid) FROM {p}poll WHERE post_uid = ? FOR UPDATE`), postUid).
		Scan(&question, &limit, &votes); err != nil {
		return err
	}
	rows, err := tx.Query(withPrefix("SELECT label FROM {p}poll_choice WHERE post_uid = ? ORDER BY uid"), postUid)
	if err != nil {
		return err
	}
	labels := make([]string, 0, len(poll.Choices))
	for rows.Next() {
		var label string
		if err := rows.Scan(&label); err != nil {
			rows.Close()
			return err
		}
		labels = append(labels, label)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if question == poll.Question && limit == poll.Max && slices.Equal(labels, poll.Choices) {
		return nil
	}
	// 표가 들어온 뒤에 질문이나 보기를 바꾸면 이미 고른 사람의 뜻이 달라진다.
	if votes > 0 {
		return ErrPollStarted
	}
	if _, err := tx.ExecContext(ctx, withPrefix("UPDATE {p}poll SET question = ?, max_choices = ? WHERE post_uid = ?"), poll.Question, poll.Max, postUid); err != nil {
		return err
	}
	if _, err := tx.Exec(withPrefix("DELETE FROM {p}poll_choice WHERE post_uid = ?"), postUid); err != nil {
		return err
	}
	for _, label := range poll.Choices {
		if _, err := tx.Exec(withPrefix("INSERT INTO {p}poll_choice (post_uid, label) VALUES (?, ?)"), postUid, label); err != nil {
			return err
		}
	}
	return nil
}
