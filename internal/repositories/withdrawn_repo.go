package repositories

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

// 탈퇴한 회원의 보관 기록을 조회하고 지운다.
type WithdrawnRepository interface {
	GetWithdrawn(uid uint) (models.WithdrawnMemberDetail, error)
	ListWithdrawn(keyword string, limit uint, offset uint) (models.WithdrawnMemberList, error)
	RemoveWithdrawn(uid uint) (bool, error)
}

type NuboWithdrawnRepository struct{ db *sql.DB }

func NewNuboWithdrawnRepository(db *sql.DB) *NuboWithdrawnRepository {
	return &NuboWithdrawnRepository{db: db}
}

const withdrawnColumns = "uid, user_uid, email, name, signup, withdrawn"

// 비밀번호·로그인 값과 글 본문·쪽지 내용은 보관하지 않는다. 신고에는 신고 당시의 내용이 함께 남는다.
func archiveAccountTx(tx *sql.Tx, userUid uint) error {
	prefix := configs.Env.Prefix
	posts := fmt.Sprintf("SELECT uid FROM %spost WHERE user_uid = ?", prefix)
	sections := []struct {
		name  string
		query string
		args  []any
	}{
		{"oauth", "SELECT * FROM {p}user_oauth_identity WHERE user_uid = ?", []any{userUid}},
		{"consents", "SELECT kind, version, granted, source, wording, created FROM {p}user_consent WHERE user_uid = ? ORDER BY uid", []any{userUid}},
		{"signins", "SELECT * FROM {p}user_access_log WHERE user_uid = ?", []any{userUid}},
		{"posts", "SELECT uid, board_uid, title, submitted, status FROM {p}post WHERE user_uid = ? ORDER BY uid DESC LIMIT 5000", []any{userUid}},
		{"comments", "SELECT uid, post_uid, submitted, status FROM {p}comment WHERE user_uid = ? ORDER BY uid DESC LIMIT 5000", []any{userUid}},
		{"trades", "SELECT * FROM {p}trade WHERE post_uid IN (" + posts + ")", []any{userUid}},
		{"contracts", "SELECT * FROM {p}trade_contract WHERE seller_uid = ? OR buyer_uid = ?", []any{userUid, userUid}},
		{"reviews", "SELECT * FROM {p}trade_review WHERE writer_uid = ? OR target_uid = ?", []any{userUid, userUid}},
		{"stickers", "SELECT * FROM {p}sticker_pack WHERE user_uid = ?", []any{userUid}},
		{"sanctions", "SELECT * FROM {p}user_sanction WHERE user_uid = ?", []any{userUid}},
		{"reports", "SELECT * FROM {p}report WHERE to_uid = ? OR from_uid = ?", []any{userUid, userUid}},
	}
	records := make(map[string][]map[string]any, len(sections)+1)
	account, err := selectRowsTx(tx, "SELECT * FROM {p}user WHERE uid = ?", userUid)
	if err != nil || len(account) != 1 {
		return fmt.Errorf("archive account: %w", err)
	}
	delete(account[0], "password")
	records["account"] = account
	for _, section := range sections {
		if records[section.name], err = selectRowsTx(tx, section.query, section.args...); err != nil {
			return fmt.Errorf("archive %s: %w", section.name, err)
		}
	}
	encoded, err := json.Marshal(records)
	if err != nil {
		return err
	}
	_, err = tx.Exec(withPrefix(`INSERT INTO {p}withdrawn_member (user_uid, email, name, signup, withdrawn, records)
		SELECT uid, id, name, signup, ?, ? FROM {p}user WHERE uid = ?`), time.Now().UnixMilli(), string(encoded), userUid)
	return err
}

func selectRowsTx(tx *sql.Tx, query string, args ...any) ([]map[string]any, error) {
	rows, err := tx.Query(withPrefix(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0)
	for rows.Next() {
		values, targets := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(columns))
		for i, column := range columns {
			if raw, ok := values[i].([]byte); ok {
				row[column] = string(raw)
			} else {
				row[column] = values[i]
			}
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

// 회원 번호·이메일·이름으로 찾는다.
func (r *NuboWithdrawnRepository) ListWithdrawn(keyword string, limit uint, offset uint) (models.WithdrawnMemberList, error) {
	result := models.WithdrawnMemberList{Items: make([]models.WithdrawnMember, 0)}
	pattern := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(keyword) + "%"
	where, args := " WHERE CAST(user_uid AS CHAR) = ? OR email LIKE ? OR name LIKE ?", []any{keyword, pattern, pattern}
	if keyword == "" {
		where, args = "", nil
	}
	if err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}withdrawn_member"+where), args...).Scan(&result.Total); err != nil {
		return result, err
	}
	rows, err := r.db.Query(withPrefix("SELECT "+withdrawnColumns+" FROM {p}withdrawn_member"+where+" ORDER BY uid DESC LIMIT ? OFFSET ?"), append(args, limit, offset)...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.WithdrawnMember{}
		if err := rows.Scan(&item.Uid, &item.UserUid, &item.Email, &item.Name, &item.Signup, &item.Withdrawn); err != nil {
			return result, err
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func (r *NuboWithdrawnRepository) GetWithdrawn(uid uint) (models.WithdrawnMemberDetail, error) {
	item := models.WithdrawnMemberDetail{}
	var records string
	if err := r.db.QueryRow(withPrefix("SELECT "+withdrawnColumns+", COALESCE(records, '{}') FROM {p}withdrawn_member WHERE uid = ?"), uid).
		Scan(&item.Uid, &item.UserUid, &item.Email, &item.Name, &item.Signup, &item.Withdrawn, &records); err != nil {
		return item, err
	}
	item.Records = json.RawMessage(records)
	return item, nil
}

func (r *NuboWithdrawnRepository) RemoveWithdrawn(uid uint) (bool, error) {
	result, err := r.db.Exec(withPrefix("DELETE FROM {p}withdrawn_member WHERE uid = ?"), uid)
	if err != nil {
		return false, err
	}
	removed, err := result.RowsAffected()
	return removed > 0, err
}
