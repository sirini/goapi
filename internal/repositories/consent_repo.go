package repositories

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

// AppleRelaySuffix는 애플 숨김 메일 주소의 끝부분. 발신 도메인을 애플에 등록하지 않으면 메일이 되돌아온다.
const AppleRelaySuffix = "@privaterelay.appleid.com"

// 동의 기록과 연락받을 메일, 메일을 보내면 안 되는 주소를 다룬다.
type ConsentRepository interface {
	AddConsents(userUid uint, items []models.ConsentRecord) error
	LatestConsents(userUid uint) (map[string]models.ConsentRecord, error)
	ConsentHistory(userUid uint, limit uint) ([]models.ConsentRecord, error)
	Contact(userUid uint) (models.ContactEmail, error)
	SavePendingContact(userUid uint, email, codeHash string, expires uint64) error
	ConfirmContact(userUid uint, codeHash string, now uint64) (bool, error)
	RemoveContact(userUid uint) error
	Suppression(email string) (string, error)
	ReplaceSuppressions(items []models.MailSuppression) error
	NewsletterRecipients(withRelay bool) ([]models.MailRecipient, error)
	CountNewsletter(withRelay bool) (subscribers uint, blocked uint, err error)
}

type NuboConsentRepository struct{ db *sql.DB }

func NewNuboConsentRepository(db *sql.DB) *NuboConsentRepository {
	return &NuboConsentRepository{db: db}
}

func (r *NuboConsentRepository) AddConsents(userUid uint, items []models.ConsentRecord) error {
	if len(items) == 0 {
		return nil
	}
	values := make([]string, 0, len(items))
	args := make([]any, 0, len(items)*7)
	for _, item := range items {
		values = append(values, "(?, ?, ?, ?, ?, ?, ?)")
		args = append(args, userUid, item.Kind, item.Version, item.Granted, item.Source, item.Wording, item.Created)
	}
	_, err := r.db.Exec(withPrefix("INSERT INTO {p}user_consent (user_uid, kind, version, granted, source, wording, created) VALUES "+strings.Join(values, ", ")), args...)
	return err
}

const consentColumns = "kind, version, granted, source, wording, created"

func (r *NuboConsentRepository) queryConsents(query string, args ...any) ([]models.ConsentRecord, error) {
	result := make([]models.ConsentRecord, 0)
	rows, err := r.db.Query(withPrefix(query), args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.ConsentRecord{}
		if err := rows.Scan(&item.Kind, &item.Version, &item.Granted, &item.Source, &item.Wording, &item.Created); err != nil {
			return result, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *NuboConsentRepository) LatestConsents(userUid uint) (map[string]models.ConsentRecord, error) {
	items, err := r.queryConsents("SELECT "+consentColumns+` FROM {p}user_consent WHERE uid IN (
		SELECT * FROM (SELECT MAX(uid) FROM {p}user_consent WHERE user_uid = ? GROUP BY kind) latest)`, userUid)
	result := make(map[string]models.ConsentRecord, len(items))
	for _, item := range items {
		result[item.Kind] = item
	}
	return result, err
}

func (r *NuboConsentRepository) ConsentHistory(userUid uint, limit uint) ([]models.ConsentRecord, error) {
	return r.queryConsents("SELECT "+consentColumns+" FROM {p}user_consent WHERE user_uid = ? ORDER BY uid DESC LIMIT ?", userUid, limit)
}

func (r *NuboConsentRepository) Contact(userUid uint) (models.ContactEmail, error) {
	item := models.ContactEmail{}
	err := r.db.QueryRow(withPrefix("SELECT email, verified, pending, code_expires FROM {p}user_contact WHERE user_uid = ?"), userUid).
		Scan(&item.Email, &item.Verified, &item.Pending, &item.CodeExpires)
	if err == sql.ErrNoRows {
		return item, nil
	}
	return item, err
}

func (r *NuboConsentRepository) SavePendingContact(userUid uint, email, codeHash string, expires uint64) error {
	_, err := r.db.Exec(withPrefix(`INSERT INTO {p}user_contact (user_uid, pending, code, code_expires) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE pending = VALUES(pending), code = VALUES(code), code_expires = VALUES(code_expires)`), userUid, email, codeHash, expires)
	return err
}

// 코드가 맞을 때만 확인한 주소로 바꾸고, 쓴 코드는 지운다.
func (r *NuboConsentRepository) ConfirmContact(userUid uint, codeHash string, now uint64) (bool, error) {
	result, err := r.db.Exec(withPrefix(`UPDATE {p}user_contact SET email = pending, verified = ?, pending = '', code = '', code_expires = 0
		WHERE user_uid = ? AND code <> '' AND code = ? AND pending <> '' AND code_expires >= ?`), now, userUid, codeHash, now)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed == 1, err
}

func (r *NuboConsentRepository) RemoveContact(userUid uint) error {
	_, err := r.db.Exec(withPrefix("DELETE FROM {p}user_contact WHERE user_uid = ?"), userUid)
	return err
}

func (r *NuboConsentRepository) Suppression(email string) (string, error) {
	var reason string
	err := r.db.QueryRow(withPrefix("SELECT reason FROM {p}mail_suppression WHERE email = ?"), email).Scan(&reason)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return reason, err
}

// 메일 회사의 목록을 그대로 옮긴다. 목록에서 빠진 주소는 다시 받을 수 있게 된 것이다.
func (r *NuboConsentRepository) ReplaceSuppressions(items []models.MailSuppression) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(withPrefix("DELETE FROM {p}mail_suppression")); err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	for _, item := range items {
		if _, err := tx.Exec(withPrefix("INSERT IGNORE INTO {p}mail_suppression (email, reason, created) VALUES (?, ?, ?)"), item.Email, item.Reason, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// 마지막 기록이 "받기"인 회원과, 그 회원이 정한 주소
const newsletterFrom = ` FROM (SELECT u.uid, u.name, IF(COALESCE(k.email, '') <> '', k.email, u.id) AS email
	FROM {p}user_consent c
	JOIN (SELECT MAX(uid) AS uid FROM {p}user_consent WHERE kind = 'newsletter' GROUP BY user_uid) last ON last.uid = c.uid
	JOIN {p}user u ON u.uid = c.user_uid
	LEFT JOIN {p}user_contact k ON k.user_uid = u.uid
	WHERE c.granted = 1 AND u.blocked = 0) member`

func mailableWhere(withRelay bool) string {
	where := ` WHERE member.email <> '' AND member.email NOT LIKE '%.invalid'
		AND NOT EXISTS (SELECT 1 FROM {p}mail_suppression s WHERE s.email = member.email)`
	if !withRelay {
		where += " AND member.email NOT LIKE '%" + AppleRelaySuffix + "'"
	}
	return where
}

func (r *NuboConsentRepository) NewsletterRecipients(withRelay bool) ([]models.MailRecipient, error) {
	result := make([]models.MailRecipient, 0)
	rows, err := r.db.Query(withPrefix("SELECT member.email, member.name" + newsletterFrom + mailableWhere(withRelay) + " ORDER BY member.uid"))
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.MailRecipient{}
		if err := rows.Scan(&item.Email, &item.Name); err != nil {
			return result, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *NuboConsentRepository) CountNewsletter(withRelay bool) (uint, uint, error) {
	var total, mailable uint
	if err := r.db.QueryRow(withPrefix("SELECT COUNT(*)" + newsletterFrom)).Scan(&total); err != nil {
		return 0, 0, fmt.Errorf("count newsletter members: %w", err)
	}
	if err := r.db.QueryRow(withPrefix("SELECT COUNT(*)" + newsletterFrom + mailableWhere(withRelay))).Scan(&mailable); err != nil {
		return 0, 0, fmt.Errorf("count newsletter recipients: %w", err)
	}
	return mailable, total - mailable, nil
}
