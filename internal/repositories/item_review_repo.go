package repositories

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

var ErrItemReviewNotFound = errors.New("item review not found")

type ItemReviewRepository interface {
	CountReviews(userUid uint) (uint, error)
	FindBriefs(slugs []string, viewer models.ContentViewer) ([]models.ItemReviewBrief, error)
	FindOwnReview(itemUid uint, userUid uint) (models.ItemReview, error)
	FindReviewOwner(uid uint) (uint, error)
	FindReviews(param models.ItemReviewListParam) ([]models.ItemReview, error)
	GetReviewSummary(param models.ItemReviewListParam) (models.ItemReviewSummary, error)
	RemoveReview(uid uint) error
	SaveReview(param models.ItemReviewParam) (uint, error)
}

type NuboItemReviewRepository struct{ db *sql.DB }

// sql.DB 포인터 주입받기
func NewNuboItemReviewRepository(db *sql.DB) *NuboItemReviewRepository {
	return &NuboItemReviewRepository{db: db}
}

const itemReviewColumns = `r.uid, i.uid, i.slug, i.name, i.brand, i.image, i.kind_uid, COALESCE(k.name, ''), i.status, u.uid, u.name, u.profile,
	r.status, r.satisfaction, r.bought, r.detail, r.reason, r.good, r.bad, r.created, r.modified`

// 열람자가 볼 수 있는 후기만 고르는 조건. 승인 전 아이템은 요청한 회원에게만 보이고, 서로 차단한 회원의 후기는 개수에도 넣지 않는다.
func itemReviewSource(viewer models.ContentViewer) (string, []any) {
	return ` FROM {p}item_review r JOIN {p}item i ON i.uid = r.item_uid JOIN {p}user u ON u.uid = r.user_uid
		LEFT JOIN {p}item_kind k ON k.uid = i.kind_uid
		WHERE (i.status = ? OR (i.status = ? AND i.requested_by = ? AND ? > 0))
		AND NOT EXISTS (SELECT 1 FROM {p}user_black_list bl WHERE (bl.user_uid = r.user_uid AND bl.black_uid = ?)
			OR (bl.user_uid = ? AND bl.black_uid = r.user_uid))`,
		[]any{models.ITEM_ACTIVE, models.ITEM_REQUESTED, viewer.UserUid, viewer.UserUid, viewer.UserUid, viewer.UserUid}
}

func itemReviewFilter(param models.ItemReviewListParam) (string, []any) {
	source, args := itemReviewSource(param.Viewer)
	for _, filter := range []struct {
		clause string
		uid    uint
	}{{" AND r.item_uid = ?", param.ItemUid}, {" AND r.user_uid = ?", param.UserUid}, {" AND i.kind_uid = ?", param.KindUid}} {
		if filter.uid > 0 {
			source += filter.clause
			args = append(args, filter.uid)
		}
	}
	if param.Answer != "" {
		source += " AND EXISTS (SELECT 1 FROM {p}item_review_answer a WHERE a.review_uid = r.uid AND a.question = ? AND a.answer = ?)"
		args = append(args, param.Question, param.Answer)
	}
	return source, args
}

func (r *NuboItemReviewRepository) query(source string, args ...any) ([]models.ItemReview, error) {
	reviews := make([]models.ItemReview, 0)
	rows, err := r.db.Query(itemQuery("SELECT "+itemReviewColumns+source), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	index := make(map[uint]int)
	uids := make([]uint, 0)
	for rows.Next() {
		v := models.ItemReview{Answers: make([]models.ItemQuestion, 0)}
		var itemStatus models.ItemStatus
		if err := rows.Scan(&v.Uid, &v.Item.Uid, &v.Item.Slug, &v.Item.Name, &v.Item.Brand, &v.Item.Image, &v.Kind.Uid, &v.Kind.Name, &itemStatus,
			&v.Writer.UserUid, &v.Writer.Name, &v.Writer.Profile, &v.Status, &v.Satisfaction, &v.Bought, &v.Detail,
			&v.Reason, &v.Good, &v.Bad, &v.Created, &v.Modified); err != nil {
			return nil, err
		}
		v.Pending = itemStatus == models.ITEM_REQUESTED
		index[v.Uid] = len(reviews)
		uids = append(uids, v.Uid)
		reviews = append(reviews, v)
	}
	if err := rows.Err(); err != nil || len(uids) == 0 {
		return reviews, err
	}
	_ = rows.Close()

	placeholders, answerArgs := uidArgs(uids)
	answers, err := r.db.Query(itemQuery("SELECT review_uid, question, answer FROM {p}item_review_answer WHERE review_uid IN ("+placeholders+") ORDER BY uid"), answerArgs...)
	if err != nil {
		return nil, err
	}
	defer answers.Close()
	for answers.Next() {
		var uid uint
		var question, answer string
		if err := answers.Scan(&uid, &question, &answer); err != nil {
			return nil, err
		}
		list := &reviews[index[uid]].Answers
		if last := len(*list) - 1; last >= 0 && (*list)[last].Name == question {
			(*list)[last].Options = append((*list)[last].Options, answer)
		} else {
			*list = append(*list, models.ItemQuestion{Name: question, Options: []string{answer}})
		}
	}
	return reviews, answers.Err()
}

func (r *NuboItemReviewRepository) FindReviews(param models.ItemReviewListParam) ([]models.ItemReview, error) {
	source, args := itemReviewFilter(param)
	if param.SinceUid > 0 {
		source += " AND r.uid < ?"
		args = append(args, param.SinceUid)
	}
	return r.query(source+" ORDER BY r.uid DESC LIMIT ?", append(args, param.Bunch)...)
}

func (r *NuboItemReviewRepository) FindOwnReview(itemUid uint, userUid uint) (models.ItemReview, error) {
	reviews, err := r.FindReviews(models.ItemReviewListParam{ItemUid: itemUid, UserUid: userUid, Bunch: 1, Viewer: models.ContentViewer{UserUid: userUid}})
	if err != nil {
		return models.ItemReview{}, err
	}
	if len(reviews) == 0 {
		return models.ItemReview{}, ErrItemReviewNotFound
	}
	return reviews[0], nil
}

func (r *NuboItemReviewRepository) GetReviewSummary(param models.ItemReviewListParam) (models.ItemReviewSummary, error) {
	summary := models.ItemReviewSummary{Answers: make([]models.ItemAnswerCount, 0)}
	source, args := itemReviewFilter(param)
	if err := r.db.QueryRow(itemQuery("SELECT COUNT(*), COALESCE(SUM(r.status = 0), 0), COALESCE(SUM(r.satisfaction > 0), 0), COALESCE(AVG(NULLIF(r.satisfaction, 0)), 0)"+source), args...).
		Scan(&summary.Count, &summary.Using, &summary.Rated, &summary.Average); err != nil || summary.Count == 0 {
		return summary, err
	}
	rows, err := r.db.Query(itemQuery("SELECT ra.question, ra.answer, COUNT(*) FROM {p}item_review_answer ra WHERE ra.review_uid IN (SELECT r.uid"+source+
		") GROUP BY ra.question, ra.answer ORDER BY MIN(ra.uid)"), args...)
	if err != nil {
		return summary, err
	}
	defer rows.Close()
	for rows.Next() {
		count := models.ItemAnswerCount{}
		if err := rows.Scan(&count.Question, &count.Answer, &count.Count); err != nil {
			return summary, err
		}
		summary.Answers = append(summary.Answers, count)
	}
	return summary, rows.Err()
}

// 후기가 하나라도 있는 아이템만 돌려준다.
func (r *NuboItemReviewRepository) FindBriefs(slugs []string, viewer models.ContentViewer) ([]models.ItemReviewBrief, error) {
	briefs := make([]models.ItemReviewBrief, 0)
	if len(slugs) == 0 {
		return briefs, nil
	}
	source, args := itemReviewSource(viewer)
	for _, slug := range slugs {
		args = append(args, slug)
	}
	rows, err := r.db.Query(itemQuery(`SELECT i.slug, COUNT(*), COALESCE(SUM(r.status = 0), 0), COALESCE(AVG(NULLIF(r.satisfaction, 0)), 0),
		COALESCE(MAX(CASE WHEN r.good <> '' OR r.reason <> '' OR r.bad <> '' THEN r.uid END), 0)`+source+
		" AND i.slug IN ("+strings.TrimRight(strings.Repeat("?,", len(slugs)), ",")+") GROUP BY i.slug"), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	latest := make(map[uint]int)
	uids := make([]uint, 0)
	for rows.Next() {
		brief := models.ItemReviewBrief{}
		var uid uint
		if err := rows.Scan(&brief.Slug, &brief.Count, &brief.Using, &brief.Average, &uid); err != nil {
			return nil, err
		}
		if uid > 0 {
			latest[uid] = len(briefs)
			uids = append(uids, uid)
		}
		briefs = append(briefs, brief)
	}
	if err := rows.Err(); err != nil || len(uids) == 0 {
		return briefs, err
	}
	_ = rows.Close()
	source, args = itemReviewSource(viewer)
	placeholders, uidList := uidArgs(uids)
	reviews, err := r.query(source+" AND r.uid IN ("+placeholders+")", append(args, uidList...)...)
	if err != nil {
		return nil, err
	}
	for i := range reviews {
		briefs[latest[reviews[i].Uid]].Latest = &reviews[i]
	}
	return briefs, nil
}

func (r *NuboItemReviewRepository) CountReviews(userUid uint) (uint, error) {
	var count uint
	err := r.db.QueryRow(itemQuery("SELECT COUNT(*) FROM {p}item_review WHERE user_uid = ?"), userUid).Scan(&count)
	return count, err
}

func (r *NuboItemReviewRepository) FindReviewOwner(uid uint) (uint, error) {
	var owner uint
	err := r.db.QueryRow(itemQuery("SELECT user_uid FROM {p}item_review WHERE uid = ?"), uid).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrItemReviewNotFound
	}
	return owner, err
}

func (r *NuboItemReviewRepository) SaveReview(param models.ItemReviewParam) (uint, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	if _, err := tx.Exec(itemQuery(`INSERT INTO {p}item_review
		(user_uid, item_uid, status, satisfaction, bought, detail, reason, good, bad, created, modified)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE status = VALUES(status), satisfaction = VALUES(satisfaction), bought = VALUES(bought), detail = VALUES(detail),
			reason = VALUES(reason), good = VALUES(good), bad = VALUES(bad), modified = VALUES(modified)`),
		param.UserUid, param.ItemUid, param.Status, param.Satisfaction, param.Bought, param.Detail, param.Reason, param.Good, param.Bad, now, now); err != nil {
		return 0, err
	}
	var uid uint
	if err := tx.QueryRow(itemQuery("SELECT uid FROM {p}item_review WHERE user_uid = ? AND item_uid = ?"), param.UserUid, param.ItemUid).Scan(&uid); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(itemQuery("DELETE FROM {p}item_review_answer WHERE review_uid = ?"), uid); err != nil {
		return 0, err
	}
	for _, answer := range param.Answers {
		for _, option := range answer.Options {
			if _, err := tx.Exec(itemQuery("INSERT INTO {p}item_review_answer (review_uid, question, answer) VALUES (?, ?, ?)"), uid, answer.Name, option); err != nil {
				return 0, err
			}
		}
	}
	return uid, tx.Commit()
}

func (r *NuboItemReviewRepository) RemoveReview(uid uint) error {
	_, err := r.db.Exec(itemQuery("DELETE FROM {p}item_review WHERE uid = ? LIMIT 1"), uid)
	return err
}
