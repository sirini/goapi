package repositories

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

// 출석·활동 보상·관심 키워드를 저장한다.
type ActivityRepository interface {
	CheckIn(userUid uint, day uint, point int, bonus int) (models.Attendance, int, error)
	CountActivities(userUid uint, since uint64, keys []string) (map[string]int, error)
	CountDealFans(postUid uint, writerUid uint, signedUpBefore uint64) (uint, int, error)
	FindGranted(userUid uint, ref uint) (map[string]bool, error)
	FindKeywordTargets(postUid uint, writerUid uint, since uint64) (uint, []models.KeywordTarget, error)
	GetAttendance(userUid uint) (models.Attendance, error)
	GetKeywords(userUid uint) ([]string, error)
	GetSpentPoint(userUid uint) (int, error)
	GetWriteLevelBoards(userLevel int, maxLevel int) ([]models.LevelPerk, error)
	Grant(param models.RewardGrant) (bool, error)
	SaveKeywords(userUid uint, keywords []string) error
}

type NuboActivityRepository struct{ db *sql.DB }

func NewNuboActivityRepository(db *sql.DB) *NuboActivityRepository {
	return &NuboActivityRepository{db: db}
}

// 쿼리의 {p}를 테이블 접두사로 바꾼다.
func withPrefix(query string) string {
	return strings.ReplaceAll(query, "{p}", configs.Env.Prefix)
}

const attendanceColumns = "last_day, streak, best, total, grace_day"

func scanAttendance(row *sql.Row) (models.Attendance, error) {
	record := models.Attendance{}
	err := row.Scan(&record.LastDay, &record.Streak, &record.Best, &record.Total, &record.GraceDay)
	return record, err
}

func (r *NuboActivityRepository) GetAttendance(userUid uint) (models.Attendance, error) {
	record, err := scanAttendance(r.db.QueryRow(withPrefix("SELECT "+attendanceColumns+" FROM {p}user_attendance WHERE user_uid = ?"), userUid))
	if errors.Is(err, sql.ErrNoRows) {
		return models.Attendance{}, nil
	}
	return record, err
}

// 출석과 포인트 지급을 한 트랜잭션으로 처리한다. 이미 출석한 날이면 지급하지 않고 0을 돌려준다.
func (r *NuboActivityRepository) CheckIn(userUid uint, day uint, point int, bonus int) (models.Attendance, int, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return models.Attendance{}, 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(withPrefix("INSERT IGNORE INTO {p}user_attendance (user_uid) VALUES (?)"), userUid); err != nil {
		return models.Attendance{}, 0, err
	}
	previous, err := scanAttendance(tx.QueryRow(withPrefix("SELECT "+attendanceColumns+" FROM {p}user_attendance WHERE user_uid = ? FOR UPDATE"), userUid))
	if err != nil || previous.LastDay >= day {
		return previous, 0, err
	}
	record := previous.Next(day)
	if _, err := tx.Exec(withPrefix(`UPDATE {p}user_attendance SET last_day = ?, streak = ?, best = ?, total = ?, grace_day = ? WHERE user_uid = ?`),
		record.LastDay, record.Streak, record.Best, record.Total, record.GraceDay, userUid); err != nil {
		return previous, 0, err
	}
	awarded := point
	if err := grantPointTx(tx, models.UpdatePointParam{UserUid: userUid, Action: models.POINT_ACTION_CHECKIN, Point: point}); err != nil {
		return previous, 0, err
	}
	if record.Streak%models.StreakBonusDays == 0 {
		awarded += bonus
		if err := grantPointTx(tx, models.UpdatePointParam{UserUid: userUid, Action: models.POINT_ACTION_STREAK, Point: bonus}); err != nil {
			return previous, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return previous, 0, err
	}
	return record, awarded, nil
}

// 포인트 내역은 게시판을 반드시 가리킨다. 사이트 전체에서 주는 포인트는 첫 게시판에 기록하고 화면에는 게시판을 표시하지 않는다.
func grantPointTx(tx *sql.Tx, param models.UpdatePointParam) error {
	if param.Point < 1 {
		return nil
	}
	return changePointTx(tx, param)
}

func changePointTx(tx *sql.Tx, param models.UpdatePointParam) error {
	if param.BoardUid < 1 {
		if err := tx.QueryRow(withPrefix("SELECT uid FROM {p}board ORDER BY uid LIMIT 1")).Scan(&param.BoardUid); err != nil {
			return err
		}
	}
	return applyPointChangeTx(tx, param)
}

// 종류와 대상이 같은 보상은 한 번만 지급한다.
func (r *NuboActivityRepository) Grant(param models.RewardGrant) (bool, error) {
	if param.Point < 1 {
		return false, nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if param.Limit > 0 {
		var count int
		if err := tx.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}reward_grant WHERE user_uid = ? AND reward_key = ? AND created >= ?"),
			param.UserUid, param.Key, param.Since).Scan(&count); err != nil || count >= param.Limit {
			return false, err
		}
	}
	result, err := tx.Exec(withPrefix("INSERT IGNORE INTO {p}reward_grant (user_uid, reward_key, ref_uid, point, created) VALUES (?, ?, ?, ?, ?)"),
		param.UserUid, param.Key, param.Ref, param.Point, time.Now().UnixMilli())
	if err != nil {
		return false, err
	}
	if added, err := result.RowsAffected(); err != nil || added == 0 {
		return false, err
	}
	if err := grantPointTx(tx, models.UpdatePointParam{UserUid: param.UserUid, BoardUid: param.BoardUid, Action: param.Action, Point: param.Point}); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (r *NuboActivityRepository) FindGranted(userUid uint, ref uint) (map[string]bool, error) {
	granted := make(map[string]bool)
	rows, err := r.db.Query(withPrefix("SELECT reward_key FROM {p}reward_grant WHERE user_uid = ? AND ref_uid = ?"), userUid, ref)
	if err != nil {
		return granted, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return granted, err
		}
		granted[key] = true
	}
	return granted, rows.Err()
}

// 오늘 한 활동을 keys에 적은 것만 센다. 내 글에 단 댓글과 반응은 세지 않고, 같은 글에 여러 번 쓴 댓글은 한 번으로 본다.
func (r *NuboActivityRepository) CountActivities(userUid uint, since uint64, keys []string) (map[string]int, error) {
	counts := make(map[string]int, len(keys))
	for _, key := range keys {
		var query string
		args := []any{userUid, since, userUid}
		switch key {
		case models.MISSION_COMMENT:
			query = `SELECT COUNT(DISTINCT c.post_uid) FROM {p}comment c JOIN {p}post p ON p.uid = c.post_uid
				WHERE c.user_uid = ? AND c.submitted >= ? AND p.user_uid <> ? AND c.status <> ?`
			args = append(args, models.CONTENT_REMOVED)
		case models.MISSION_REACTION:
			query = `SELECT COUNT(*) FROM {p}post_like l JOIN {p}post p ON p.uid = l.post_uid
				WHERE l.user_uid = ? AND l.timestamp >= ? AND p.user_uid <> ? AND l.reaction_type > 0`
		case models.MISSION_POST:
			query = "SELECT COUNT(*) FROM {p}post WHERE user_uid = ? AND submitted >= ? AND status <> ?"
			args[2] = models.CONTENT_REMOVED
		default:
			continue
		}
		var count int
		if err := r.db.QueryRow(withPrefix(query), args...).Scan(&count); err != nil {
			return counts, err
		}
		counts[key] = count
	}
	return counts, nil
}

// 지금까지 쓴 포인트. 보유 포인트와 더하면 모은 포인트가 된다.
func (r *NuboActivityRepository) GetSpentPoint(userUid uint) (int, error) {
	var spent int
	err := r.db.QueryRow(withPrefix("SELECT COALESCE(SUM(-point), 0) FROM {p}point_history WHERE user_uid = ? AND point < 0"), userUid).Scan(&spent)
	return spent, err
}

// 목록을 볼 수 있지만 레벨이 더 높아야 글을 쓸 수 있는 게시판을 찾는다.
func (r *NuboActivityRepository) GetWriteLevelBoards(userLevel int, maxLevel int) ([]models.LevelPerk, error) {
	perks := make([]models.LevelPerk, 0)
	rows, err := r.db.Query(withPrefix(`SELECT id, name, level_write FROM {p}board
		WHERE level_write > 1 AND level_write <= ? AND level_list <= ? ORDER BY level_write, uid LIMIT 20`), maxLevel, userLevel)
	if err != nil {
		return perks, err
	}
	defer rows.Close()
	for rows.Next() {
		perk := models.LevelPerk{Key: models.PERK_BOARD_WRITE}
		if err := rows.Scan(&perk.BoardId, &perk.BoardName, &perk.Level); err != nil {
			return perks, err
		}
		perks = append(perks, perk)
	}
	return perks, rows.Err()
}

// 구매 정보에 좋은 반응을 남긴 회원 수. 방금 가입한 계정과 부정적인 반응은 세지 않는다.
func (r *NuboActivityRepository) CountDealFans(postUid uint, writerUid uint, signedUpBefore uint64) (uint, int, error) {
	var boardUid uint
	err := r.db.QueryRow(withPrefix("SELECT p.board_uid FROM {p}deal d JOIN {p}post p ON p.uid = d.post_uid WHERE d.post_uid = ? AND p.user_uid = ?"),
		postUid, writerUid).Scan(&boardUid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	var count int
	err = r.db.QueryRow(withPrefix(`SELECT COUNT(*) FROM {p}post_like l JOIN {p}user u ON u.uid = l.user_uid
		WHERE l.post_uid = ? AND l.user_uid <> ? AND l.reaction_type > 0 AND l.reaction_type NOT IN (?, ?, ?)
			AND u.blocked = 0 AND u.signup <= ?`),
		postUid, writerUid, models.REACTION_FACEPALM, models.REACTION_HMM, models.REACTION_SAD, signedUpBefore).Scan(&count)
	return boardUid, count, err
}

func (r *NuboActivityRepository) GetKeywords(userUid uint) ([]string, error) {
	keywords := make([]string, 0)
	rows, err := r.db.Query(withPrefix("SELECT keyword FROM {p}keyword_alert WHERE user_uid = ? ORDER BY uid"), userUid)
	if err != nil {
		return keywords, err
	}
	defer rows.Close()
	for rows.Next() {
		var keyword string
		if err := rows.Scan(&keyword); err != nil {
			return keywords, err
		}
		keywords = append(keywords, keyword)
	}
	return keywords, rows.Err()
}

// 목록 전체를 바꾼다. 그대로 둔 키워드도 다시 저장하지만 순서는 보낸 대로 유지된다.
func (r *NuboActivityRepository) SaveKeywords(userUid uint, keywords []string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(withPrefix("DELETE FROM {p}keyword_alert WHERE user_uid = ?"), userUid); err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	for _, keyword := range keywords {
		if _, err := tx.Exec(withPrefix("INSERT IGNORE INTO {p}keyword_alert (user_uid, keyword, created) VALUES (?, ?, ?)"), userUid, keyword, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// 새 글의 제목·태그·제품 이름에 관심 키워드가 들어 있는 회원을 찾는다. 본문까지 보면 관계없는 알림이 많아진다.
// 작성자 본인, 작성자를 차단한 회원, 오늘 알림을 충분히 받은 회원은 제외한다.
func (r *NuboActivityRepository) FindKeywordTargets(postUid uint, writerUid uint, since uint64) (uint, []models.KeywordTarget, error) {
	targets := make([]models.KeywordTarget, 0)
	var boardUid uint
	var text string
	err := r.db.QueryRow(withPrefix(`SELECT p.board_uid, CONCAT_WS('\n', p.title,
			(SELECT GROUP_CONCAT(h.name SEPARATOR '\n') FROM {p}post_hashtag ph JOIN {p}hashtag h ON h.uid = ph.hashtag_uid WHERE ph.post_uid = p.uid),
			(SELECT CONCAT_WS('\n', d.shop, d.preview_title) FROM {p}deal d WHERE d.post_uid = p.uid),
			(SELECT GROUP_CONCAT(CONCAT_WS('\n', i.brand, i.name) SEPARATOR '\n') FROM {p}post_item pi JOIN {p}item i ON i.uid = pi.item_uid WHERE pi.post_uid = p.uid))
		FROM {p}post p WHERE p.uid = ? AND p.status = ?`), postUid, models.CONTENT_NORMAL).Scan(&boardUid, &text)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, targets, nil
	}
	if err != nil {
		return 0, targets, err
	}
	rows, err := r.db.Query(withPrefix(`SELECT k.user_uid, MIN(k.keyword) FROM {p}keyword_alert k JOIN {p}user u ON u.uid = k.user_uid
		WHERE LOCATE(k.keyword, ?) > 0 AND k.user_uid <> ? AND u.blocked = 0
			AND NOT EXISTS (SELECT 1 FROM {p}user_black_list b WHERE b.user_uid = k.user_uid AND b.black_uid = ?)
			AND (SELECT COUNT(*) FROM {p}notification n WHERE n.to_uid = k.user_uid AND n.type = ? AND n.timestamp >= ?) < ?
		GROUP BY k.user_uid LIMIT 500`), text, writerUid, writerUid, models.NOTI_KEYWORD, since, models.MaxKeywordAlertsPerDay)
	if err != nil {
		return boardUid, targets, err
	}
	defer rows.Close()
	for rows.Next() {
		target := models.KeywordTarget{}
		if err := rows.Scan(&target.UserUid, &target.Keyword); err != nil {
			return boardUid, targets, err
		}
		targets = append(targets, target)
	}
	return boardUid, targets, rows.Err()
}
