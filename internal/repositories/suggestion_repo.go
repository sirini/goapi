package repositories

import (
	"database/sql"
	"errors"

	"github.com/sirini/goapi/pkg/models"
)

var ErrSuggestionNotFound = errors.New("suggestion not found")

type SuggestionRepository interface {
	CountSince(userUid uint, since uint64) (uint, error)
	FindByStatus(status models.SuggestionStatus, page uint, limit uint) (models.SuggestionList, error)
	FindByTarget(target string, limit uint) ([]models.Suggestion, error)
	FindByUser(userUid uint, limit uint) ([]models.Suggestion, error)
	FindByUid(uid uint) (models.Suggestion, error)
	FindHelpers(target string) ([]models.UserBasicInfo, error)
	Insert(item models.Suggestion) (uint, error)
	Remove(uid uint, userUid uint) error
	Review(param models.SuggestionReviewParam, now uint64) error
}

type NuboSuggestionRepository struct{ db *sql.DB }

func NewNuboSuggestionRepository(db *sql.DB) *NuboSuggestionRepository {
	return &NuboSuggestionRepository{db: db}
}

const suggestionSelect = `SELECT s.uid, u.uid, u.name, u.profile, s.target, s.title, s.kind, s.content, s.source, s.status, s.answer, s.created, s.handled
	FROM {p}suggestion s JOIN {p}user u ON u.uid = s.user_uid `

func (r *NuboSuggestionRepository) find(where string, args ...any) ([]models.Suggestion, error) {
	items := make([]models.Suggestion, 0)
	rows, err := r.db.Query(withPrefix(suggestionSelect+where), args...)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.Suggestion{}
		if err := rows.Scan(&item.Uid, &item.User.UserUid, &item.User.Name, &item.User.Profile, &item.Target, &item.Title, &item.Kind,
			&item.Content, &item.Source, &item.Status, &item.Answer, &item.Created, &item.Handled); err != nil {
			return items, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *NuboSuggestionRepository) CountSince(userUid uint, since uint64) (uint, error) {
	var count uint
	err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}suggestion WHERE user_uid = ? AND created > ?"), userUid, since).Scan(&count)
	return count, err
}

// 기다리는 것은 먼저 온 것부터, 처리한 것은 최근 것부터 보여 준다.
func (r *NuboSuggestionRepository) FindByStatus(status models.SuggestionStatus, page uint, limit uint) (models.SuggestionList, error) {
	list := models.SuggestionList{Items: make([]models.Suggestion, 0)}
	if err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}suggestion WHERE status = ?"), status).Scan(&list.Total); err != nil {
		return list, err
	}
	order := "ORDER BY s.handled DESC, s.uid DESC"
	if status == models.SUGGESTION_PENDING {
		order = "ORDER BY s.uid"
	}
	var err error
	list.Items, err = r.find("WHERE s.status = ? "+order+" LIMIT ? OFFSET ?", status, limit, (max(page, 1)-1)*limit)
	return list, err
}

func (r *NuboSuggestionRepository) FindByTarget(target string, limit uint) ([]models.Suggestion, error) {
	return r.find("WHERE s.target = ? AND s.status = ? ORDER BY s.uid DESC LIMIT ?", target, models.SUGGESTION_ACCEPTED, limit)
}

func (r *NuboSuggestionRepository) FindByUser(userUid uint, limit uint) ([]models.Suggestion, error) {
	return r.find("WHERE s.user_uid = ? ORDER BY s.uid DESC LIMIT ?", userUid, limit)
}

func (r *NuboSuggestionRepository) FindByUid(uid uint) (models.Suggestion, error) {
	items, err := r.find("WHERE s.uid = ?", uid)
	if err == nil && len(items) < 1 {
		err = ErrSuggestionNotFound
	}
	if err != nil {
		return models.Suggestion{}, err
	}
	return items[0], nil
}

func (r *NuboSuggestionRepository) FindHelpers(target string) ([]models.UserBasicInfo, error) {
	helpers := make([]models.UserBasicInfo, 0)
	rows, err := r.db.Query(withPrefix(`SELECT u.uid, u.name, u.profile FROM {p}suggestion s JOIN {p}user u ON u.uid = s.user_uid
		WHERE s.target = ? AND s.status = ? GROUP BY u.uid, u.name, u.profile ORDER BY MIN(s.uid) LIMIT 50`), target, models.SUGGESTION_APPLIED)
	if err != nil {
		return helpers, err
	}
	defer rows.Close()
	for rows.Next() {
		user := models.UserBasicInfo{}
		if err := rows.Scan(&user.UserUid, &user.Name, &user.Profile); err != nil {
			return helpers, err
		}
		helpers = append(helpers, user)
	}
	return helpers, rows.Err()
}

func (r *NuboSuggestionRepository) Insert(item models.Suggestion) (uint, error) {
	result, err := r.db.Exec(withPrefix(`INSERT INTO {p}suggestion (user_uid, target, title, kind, content, source, status, answer, created, handled)
		VALUES (?, ?, ?, ?, ?, ?, ?, '', ?, 0)`),
		item.User.UserUid, item.Target, item.Title, item.Kind, item.Content, item.Source, item.Status, item.Created)
	if err != nil {
		return 0, err
	}
	uid, err := result.LastInsertId()
	return uint(uid), err
}

// 제 것만 지울 수 있다.
func (r *NuboSuggestionRepository) Remove(uid uint, userUid uint) error {
	result, err := r.db.Exec(withPrefix("DELETE FROM {p}suggestion WHERE uid = ? AND user_uid = ?"), uid, userUid)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count < 1 {
		return errors.Join(err, ErrSuggestionNotFound)
	}
	return nil
}

func (r *NuboSuggestionRepository) Review(param models.SuggestionReviewParam, now uint64) error {
	_, err := r.db.Exec(withPrefix("UPDATE {p}suggestion SET status = ?, answer = ?, handled = ? WHERE uid = ?"), param.Status, param.Answer, now, param.Uid)
	return err
}
