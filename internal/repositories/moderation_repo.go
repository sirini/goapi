package repositories

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

var (
	ErrDuplicatedReport = errors.New("the same report is already waiting for review")
	ErrSanctionNotFound = errors.New("active restriction not found")
)

type ModerationRepository interface {
	CountRecentChatPartners(userUid uint, since uint64) (uint, error)
	CountRecentTradePosts(userUid uint, since uint64) (uint, error)
	FindActiveSanctions(userUid uint, now uint64) ([]models.UserSanction, error)
	FindReportsAboutUser(userUid uint, limit uint) ([]models.AdminReportItem, error)
	FindReportTarget(targetType models.ReportTarget, targetUid uint) (models.ReportTargetInfo, error)
	FindSanctionHistory(userUid uint, limit uint) ([]models.UserSanction, error)
	GetSignup(userUid uint) (uint64, error)
	HasChatHistory(userUid uint, targetUserUid uint) (bool, error)
	InsertContentReport(param models.ContentReportParam, target models.ReportTargetInfo) (uint, error)
	InsertSanctions(param models.SanctionCreateParam, now uint64) error
	RevokeSanction(sanctionUid uint, adminUid uint, now uint64) error
	SanctionedUser(sanctionUid uint) (uint, error)
}

type NuboModerationRepository struct {
	db *sql.DB
}

// sql.DB 포인터 주입받기
func NewNuboModerationRepository(db *sql.DB) *NuboModerationRepository {
	return &NuboModerationRepository{db: db}
}

// 신고할 글·댓글·쪽지를 작성자와 원문까지 함께 찾는다. 지워진 대상은 Exists가 false다.
func (r *NuboModerationRepository) FindReportTarget(targetType models.ReportTarget, targetUid uint) (models.ReportTargetInfo, error) {
	prefix := configs.Env.Prefix
	info := models.ReportTargetInfo{Type: targetType, Uid: targetUid}
	var err error
	switch targetType {
	case models.REPORT_TARGET_USER:
		info.OwnerUid = targetUid
		info.Exists = targetUid > 0
	case models.REPORT_TARGET_POST:
		var title, content string
		err = r.db.QueryRow(fmt.Sprintf(`SELECT p.user_uid, p.board_uid, b.id, p.uid, p.title, COALESCE(p.content, ''), p.status
			FROM %spost p JOIN %sboard b ON b.uid = p.board_uid WHERE p.uid = ?`, prefix, prefix), targetUid).
			Scan(&info.OwnerUid, &info.BoardUid, &info.BoardId, &info.PostUid, &title, &content, &info.Status)
		info.Content = title + "\n" + content
	case models.REPORT_TARGET_COMMENT:
		err = r.db.QueryRow(fmt.Sprintf(`SELECT c.user_uid, c.board_uid, b.id, c.post_uid, COALESCE(c.content, ''), c.status
			FROM %scomment c JOIN %sboard b ON b.uid = c.board_uid WHERE c.uid = ?`, prefix, prefix), targetUid).
			Scan(&info.OwnerUid, &info.BoardUid, &info.BoardId, &info.PostUid, &info.Content, &info.Status)
	case models.REPORT_TARGET_CHAT:
		err = r.db.QueryRow(fmt.Sprintf(`SELECT from_uid, to_uid, message FROM %schat WHERE uid = ?`, prefix), targetUid).
			Scan(&info.OwnerUid, &info.ReceiverUid, &info.Content)
	case models.REPORT_TARGET_STICKER:
		err = r.db.QueryRow(fmt.Sprintf(`SELECT user_uid, CONCAT(name, '\n', description) FROM %ssticker_pack WHERE uid = ? AND status = ?`, prefix),
			targetUid, models.STICKER_APPROVED).Scan(&info.OwnerUid, &info.Content)
	case models.REPORT_TARGET_ITEM_REVIEW:
		err = r.db.QueryRow(fmt.Sprintf(`SELECT r.user_uid, CONCAT_WS('\n', i.name, r.detail, r.reason, r.good, r.bad) FROM %sitem_review r
			JOIN %sitem i ON i.uid = r.item_uid WHERE r.uid = ? AND i.status = ?`, prefix, prefix), targetUid, models.ITEM_ACTIVE).
			Scan(&info.OwnerUid, &info.Content)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return info, nil
	}
	if err != nil {
		return info, err
	}
	info.Exists = info.OwnerUid > 0 && info.Status != models.CONTENT_REMOVED
	return info, nil
}

// 같은 사람이 같은 대상을 처리 전에 다시 신고하는 것만 막는다. 처리된 뒤에는 새 신고로 받는다.
func (r *NuboModerationRepository) InsertContentReport(param models.ContentReportParam, target models.ReportTargetInfo) (uint, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	table := configs.Env.Prefix + string(models.TABLE_REPORT)
	// 신고자 행을 잠가 동시에 들어온 같은 신고를 한 건만 남긴다.
	var lockedUid uint
	if err := tx.QueryRow(fmt.Sprintf("SELECT uid FROM %s%s WHERE uid = ? FOR UPDATE", configs.Env.Prefix, models.TABLE_USER),
		param.ActionUserUid).Scan(&lockedUid); err != nil {
		return 0, err
	}
	var pending bool
	if err := tx.QueryRow(fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s
		WHERE from_uid = ? AND target_type = ? AND target_uid = ? AND solved = 0)`, table),
		param.ActionUserUid, param.TargetType, param.TargetUid).Scan(&pending); err != nil {
		return 0, err
	}
	if pending {
		return 0, ErrDuplicatedReport
	}
	result, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s
		(to_uid, from_uid, request, response, timestamp, solved, target_type, target_uid, reason, snapshot)
		VALUES (?, ?, ?, '', ?, 0, ?, ?, ?, ?)`, table),
		target.OwnerUid, param.ActionUserUid, param.Content, time.Now().UnixMilli(),
		param.TargetType, param.TargetUid, param.Reason, target.Content)
	if err != nil {
		return 0, err
	}
	uid, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	return uint(uid), tx.Commit()
}

const sanctionColumns = `s.uid, s.user_uid, s.admin_uid, COALESCE(a.name, ''), s.report_uid, s.scope, s.reason,
	s.started, s.ends, s.revoked`

func (r *NuboModerationRepository) querySanctions(where string, now uint64, args ...any) ([]models.UserSanction, error) {
	rows, err := r.db.Query(fmt.Sprintf(`SELECT %s FROM %s%s s LEFT JOIN %s%s a ON a.uid = s.admin_uid WHERE %s`,
		sanctionColumns, configs.Env.Prefix, models.TABLE_USER_SANCTION, configs.Env.Prefix, models.TABLE_USER, where), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]models.UserSanction, 0)
	for rows.Next() {
		item := models.UserSanction{}
		if err := rows.Scan(&item.Uid, &item.UserUid, &item.AdminUid, &item.AdminName, &item.ReportUid, &item.Scope,
			&item.Reason, &item.Started, &item.Ends, &item.Revoked); err != nil {
			return nil, err
		}
		item.Active = item.Revoked == 0 && item.Started <= now && (item.Ends == 0 || item.Ends > now)
		items = append(items, item)
	}
	return items, rows.Err()
}

// 지금 적용 중인 제한만 가져온다. 기한은 조회하는 시점에 판단하므로 따로 해제 작업이 필요 없다.
func (r *NuboModerationRepository) FindActiveSanctions(userUid uint, now uint64) ([]models.UserSanction, error) {
	return r.querySanctions(`s.user_uid = ? AND s.revoked = 0 AND s.started <= ? AND (s.ends = 0 OR s.ends > ?)
		ORDER BY s.uid DESC`, now, userUid, now, now)
}

func (r *NuboModerationRepository) FindSanctionHistory(userUid uint, limit uint) ([]models.UserSanction, error) {
	return r.querySanctions("s.user_uid = ? ORDER BY s.uid DESC LIMIT ?", uint64(time.Now().UnixMilli()), userUid, limit)
}

func (r *NuboModerationRepository) InsertSanctions(param models.SanctionCreateParam, now uint64) error {
	var ends uint64
	if param.Days > 0 {
		ends = now + uint64(param.Days)*86400000
	}
	placeholders := make([]string, 0, len(param.Scopes))
	args := make([]any, 0, len(param.Scopes)*7)
	for _, scope := range param.Scopes {
		placeholders = append(placeholders, "(?, ?, ?, ?, ?, ?, ?)")
		args = append(args, param.UserUid, param.AdminUid, param.ReportUid, scope, param.Reason, now, ends)
	}
	_, err := r.db.Exec(fmt.Sprintf(`INSERT INTO %s%s (user_uid, admin_uid, report_uid, scope, reason, started, ends) VALUES %s`,
		configs.Env.Prefix, models.TABLE_USER_SANCTION, strings.Join(placeholders, ", ")), args...)
	return err
}

func (r *NuboModerationRepository) RevokeSanction(sanctionUid uint, adminUid uint, now uint64) error {
	result, err := r.db.Exec(fmt.Sprintf(`UPDATE %s%s SET revoked = ?, revoked_by = ?
		WHERE uid = ? AND revoked = 0 AND (ends = 0 OR ends > ?) LIMIT 1`, configs.Env.Prefix, models.TABLE_USER_SANCTION),
		now, adminUid, sanctionUid, now)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected < 1 {
		return ErrSanctionNotFound
	}
	return nil
}

func (r *NuboModerationRepository) SanctionedUser(sanctionUid uint) (uint, error) {
	var userUid uint
	err := r.db.QueryRow(withPrefix("SELECT user_uid FROM {p}user_sanction WHERE uid = ?"), sanctionUid).Scan(&userUid)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrSanctionNotFound
	}
	return userUid, err
}

func (r *NuboModerationRepository) FindReportsAboutUser(userUid uint, limit uint) ([]models.AdminReportItem, error) {
	rows, err := r.db.Query(reportSelect(configs.Env.Prefix)+" WHERE r.to_uid = ? ORDER BY r.uid DESC LIMIT ?", userUid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanReports(rows)
}

func (r *NuboModerationRepository) GetSignup(userUid uint) (uint64, error) {
	var signup uint64
	err := r.db.QueryRow(fmt.Sprintf("SELECT signup FROM %s%s WHERE uid = ?", configs.Env.Prefix, models.TABLE_USER), userUid).Scan(&signup)
	return signup, err
}

// 상대가 먼저 말을 걸었거나 이미 대화한 사이면 새 상대로 세지 않는다.
func (r *NuboModerationRepository) HasChatHistory(userUid uint, targetUserUid uint) (bool, error) {
	var exists bool
	err := r.db.QueryRow(fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %[1]s WHERE to_uid = ? AND from_uid = ?)
		OR EXISTS(SELECT 1 FROM %[1]s WHERE to_uid = ? AND from_uid = ?)`, configs.Env.Prefix+string(models.TABLE_CHAT)),
		userUid, targetUserUid, targetUserUid, userUid).Scan(&exists)
	return exists, err
}

// 기준 시각 이후 내가 처음으로 말을 건 상대의 수
func (r *NuboModerationRepository) CountRecentChatPartners(userUid uint, since uint64) (uint, error) {
	var count uint
	err := r.db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM (
			SELECT to_uid, MIN(uid) AS first_uid, MIN(timestamp) AS first_at FROM %[1]s WHERE from_uid = ? GROUP BY to_uid
		) sent WHERE sent.first_at >= ? AND NOT EXISTS(
			SELECT 1 FROM %[1]s c WHERE c.to_uid = ? AND c.from_uid = sent.to_uid AND c.uid < sent.first_uid)`,
		configs.Env.Prefix+string(models.TABLE_CHAT)), userUid, since, userUid).Scan(&count)
	return count, err
}

// 지운 판매글도 세어야 지우고 다시 올리는 방식으로 제한을 피할 수 없다.
func (r *NuboModerationRepository) CountRecentTradePosts(userUid uint, since uint64) (uint, error) {
	var count uint
	err := r.db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s%s p JOIN %s%s t ON t.post_uid = p.uid
		WHERE p.user_uid = ? AND p.submitted >= ?`, configs.Env.Prefix, models.TABLE_POST, configs.Env.Prefix, models.TABLE_TRADE),
		userUid, since).Scan(&count)
	return count, err
}

// 신고 목록 화면들이 함께 쓰는 조회문. 대상 글은 번호로만 연결하므로 지워졌어도 원문 사본은 남는다.
func reportSelect(prefix string) string {
	return fmt.Sprintf(`SELECT r.uid, r.to_uid, r.from_uid, r.request, r.response, r.timestamp, r.solved,
			COALESCE(t_user.name, ''), COALESCE(t_user.profile, ''), COALESCE(f_user.name, ''), COALESCE(f_user.profile, ''),
			r.target_type, r.target_uid, r.reason, COALESCE(r.snapshot, ''), r.resolution, r.resolved,
			COALESCE(p.uid, 0), COALESCE(b.id, ''), COALESCE(IF(r.target_type = 2, c.status, p.status), 0),
			IF(r.target_uid = 0, 0, (SELECT COUNT(*) FROM %[1]sreport o WHERE o.target_type = r.target_type AND o.target_uid = r.target_uid)),
			(SELECT COUNT(*) FROM %[1]sreport o WHERE o.to_uid = r.to_uid)
		FROM %[1]sreport AS r
		LEFT JOIN %[1]suser AS t_user ON r.to_uid = t_user.uid
		LEFT JOIN %[1]suser AS f_user ON r.from_uid = f_user.uid
		LEFT JOIN %[1]scomment AS c ON r.target_type = 2 AND c.uid = r.target_uid
		LEFT JOIN %[1]spost AS p ON p.uid = IF(r.target_type = 1, r.target_uid, c.post_uid)
		LEFT JOIN %[1]sboard AS b ON b.uid = p.board_uid`, prefix)
}

func scanReports(rows *sql.Rows) ([]models.AdminReportItem, error) {
	items := make([]models.AdminReportItem, 0)
	for rows.Next() {
		item := models.AdminReportItem{}
		if err := rows.Scan(&item.Uid, &item.To.UserUid, &item.From.UserUid,
			&item.Request, &item.Response, &item.Date, &item.Solved,
			&item.To.Name, &item.To.Profile, &item.From.Name, &item.From.Profile,
			&item.Target.Type, &item.Target.Uid, &item.Reason, &item.Snapshot, &item.Resolution, &item.Resolved,
			&item.Target.PostUid, &item.Target.BoardId, &item.Target.Status, &item.TargetCount, &item.UserCount,
		); err != nil {
			return nil, err
		}
		item.Target.OwnerUid = item.To.UserUid
		switch item.Target.Type {
		case models.REPORT_TARGET_POST, models.REPORT_TARGET_COMMENT:
			item.Target.Exists = item.Target.PostUid > 0 && item.Target.Status != models.CONTENT_REMOVED
		default:
			item.Target.Exists = true
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
