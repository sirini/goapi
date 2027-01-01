package repositories

import (
	"database/sql"
	"errors"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

// 글을 다시 보게 하는 두 가지, 다시 알림과 첫 화면에 다시 소개하기를 저장한다.
type FollowUpRepository interface {
	CountReminders(userUid uint) (int, error)
	CountSpotlights(userUid uint, since uint64) (int, error)
	FindSpotlightPosts(viewer models.ContentViewer, now uint64, limit int) ([]models.HomePostItem, error)
	GetPostOrigin(postUid uint) (writerUid uint, submitted uint64, status models.Status, err error)
	GetReminder(userUid uint, postUid uint) (uint64, error)
	GetSpotlight(postUid uint) (created uint64, ends uint64, err error)
	ListReminders(userUid uint) ([]models.PostReminder, error)
	RemoveSpotlight(postUid uint, now uint64) error
	SaveReminder(param models.PostReminderParam) error
	SaveSpotlight(postUid uint, userUid uint, now uint64, ends uint64) error
	TakeDueReminders(now uint64, limit int) ([]models.PostReminder, error)
}

type NuboFollowUpRepository struct{ db *sql.DB }

func NewNuboFollowUpRepository(db *sql.DB) *NuboFollowUpRepository {
	return &NuboFollowUpRepository{db: db}
}

func (r *NuboFollowUpRepository) GetReminder(userUid uint, postUid uint) (uint64, error) {
	var remindAt uint64
	err := r.db.QueryRow(withPrefix("SELECT remind_at FROM {p}post_reminder WHERE user_uid = ? AND post_uid = ?"), userUid, postUid).Scan(&remindAt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return remindAt, err
}

func (r *NuboFollowUpRepository) CountReminders(userUid uint) (int, error) {
	var count int
	err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}post_reminder WHERE user_uid = ?"), userUid).Scan(&count)
	return count, err
}

func (r *NuboFollowUpRepository) SaveReminder(param models.PostReminderParam) error {
	if param.RemindAt == 0 {
		_, err := r.db.Exec(withPrefix("DELETE FROM {p}post_reminder WHERE user_uid = ? AND post_uid = ?"), param.UserUid, param.PostUid)
		return err
	}
	_, err := r.db.Exec(withPrefix(`INSERT INTO {p}post_reminder (user_uid, post_uid, remind_at, created) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE remind_at = VALUES(remind_at)`), param.UserUid, param.PostUid, param.RemindAt, time.Now().UnixMilli())
	return err
}

func scanReminders(rows *sql.Rows) ([]models.PostReminder, error) {
	defer rows.Close()
	items := make([]models.PostReminder, 0)
	for rows.Next() {
		item := models.PostReminder{}
		if err := rows.Scan(&item.UserUid, &item.PostUid, &item.BoardId, &item.Title, &item.RemindAt); err != nil {
			return items, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const reminderQuery = `SELECT r.user_uid, r.post_uid, b.id, p.title, r.remind_at FROM {p}post_reminder r
	JOIN {p}post p ON p.uid = r.post_uid JOIN {p}board b ON b.uid = p.board_uid WHERE `

func (r *NuboFollowUpRepository) ListReminders(userUid uint) ([]models.PostReminder, error) {
	rows, err := r.db.Query(withPrefix(reminderQuery+"r.user_uid = ? AND p.status IN (?, ?) ORDER BY r.remind_at LIMIT ?"),
		userUid, models.CONTENT_NORMAL, models.CONTENT_NOTICE, models.MaxReminders)
	if err != nil {
		return []models.PostReminder{}, err
	}
	return scanReminders(rows)
}

// 시간이 된 알림을 꺼내며 지운다. 여러 서버가 함께 실행돼도 지운 쪽만 보내므로 두 번 가지 않는다.
func (r *NuboFollowUpRepository) TakeDueReminders(now uint64, limit int) ([]models.PostReminder, error) {
	rows, err := r.db.Query(withPrefix(reminderQuery+"r.remind_at <= ? ORDER BY r.remind_at LIMIT ?"), now, limit)
	if err != nil {
		return nil, err
	}
	due, err := scanReminders(rows)
	if err != nil {
		return nil, err
	}
	taken := make([]models.PostReminder, 0, len(due))
	for _, item := range due {
		result, err := r.db.Exec(withPrefix("DELETE FROM {p}post_reminder WHERE user_uid = ? AND post_uid = ? AND remind_at = ?"),
			item.UserUid, item.PostUid, item.RemindAt)
		if err != nil {
			return taken, err
		}
		if removed, err := result.RowsAffected(); err == nil && removed > 0 {
			taken = append(taken, item)
		}
	}
	return taken, nil
}

func (r *NuboFollowUpRepository) GetPostOrigin(postUid uint) (uint, uint64, models.Status, error) {
	var writerUid uint
	var submitted uint64
	var status models.Status
	err := r.db.QueryRow(withPrefix("SELECT user_uid, submitted, status FROM {p}post WHERE uid = ?"), postUid).Scan(&writerUid, &submitted, &status)
	return writerUid, submitted, status, err
}

func (r *NuboFollowUpRepository) GetSpotlight(postUid uint) (uint64, uint64, error) {
	var created, ends uint64
	err := r.db.QueryRow(withPrefix("SELECT created, ends FROM {p}post_spotlight WHERE post_uid = ?"), postUid).Scan(&created, &ends)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return created, ends, err
}

func (r *NuboFollowUpRepository) CountSpotlights(userUid uint, since uint64) (int, error) {
	var count int
	err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}post_spotlight WHERE user_uid = ? AND created >= ?"), userUid, since).Scan(&count)
	return count, err
}

func (r *NuboFollowUpRepository) SaveSpotlight(postUid uint, userUid uint, now uint64, ends uint64) error {
	_, err := r.db.Exec(withPrefix(`INSERT INTO {p}post_spotlight (post_uid, user_uid, created, ends) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE user_uid = VALUES(user_uid), created = VALUES(created), ends = VALUES(ends)`), postUid, userUid, now, ends)
	return err
}

func (r *NuboFollowUpRepository) RemoveSpotlight(postUid uint, now uint64) error {
	_, err := r.db.Exec(withPrefix("UPDATE {p}post_spotlight SET ends = ? WHERE post_uid = ? AND ends > ?"), now, postUid, now)
	return err
}

// 열람자가 목록을 볼 수 있는 게시판의 공개 글만 최근에 소개한 순서로 가져온다.
func (r *NuboFollowUpRepository) FindSpotlightPosts(viewer models.ContentViewer, now uint64, limit int) ([]models.HomePostItem, error) {
	// 소개가 끝나는 때를 놓치지 않게 5초마다 다시 읽는다.
	return rememberList(r.db, "spotlight", []any{viewer.Key(), now / 5000, limit}, func() ([]models.HomePostItem, error) {
		return r.loadSpotlightPosts(viewer, now, limit)
	}, models.TABLE_SPOTLIGHT, models.TABLE_POST, models.TABLE_POST_HIT, models.TABLE_BOARD)
}

func (r *NuboFollowUpRepository) loadSpotlightPosts(viewer models.ContentViewer, now uint64, limit int) ([]models.HomePostItem, error) {
	items := make([]models.HomePostItem, 0)
	param := models.HomePostParam{Viewer: viewer}
	rows, err := r.db.Query(withPrefix(`SELECT p.uid, p.board_uid, p.user_uid, p.category_uid, p.title, p.content, p.submitted, p.modified, p.hit, p.status
		FROM {p}post_spotlight s JOIN {p}post p ON p.uid = s.post_uid WHERE s.ends > ? AND p.status = ? `+visibleBoardClause(param, "p.")+
		` ORDER BY s.created DESC, s.post_uid DESC LIMIT ?`), now, models.CONTENT_NORMAL, limit)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.HomePostItem{}
		if err := rows.Scan(&item.Uid, &item.BoardUid, &item.UserUid, &item.CategoryUid, &item.Title, &item.Content,
			&item.Submitted, &item.Modified, &item.Hit, &item.Status); err != nil {
			return items, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
