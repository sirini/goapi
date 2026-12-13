package repositories

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

type AiRepository interface {
	InsertUsage(record models.AiUsageRecord) error
	GetMonthlyUsage(monthStartMs uint64) (models.AiMonthlyUsageSummary, error)
	CountUserDailyUsage(userUid uint, dayStartMs uint64) (int, error)
	CountUserDailyReactionRewards(userUid uint, dayStartMs uint64) (int, error)
	HasPostReactionRow(postUid uint, userUid uint) bool
}

type NuboAiRepository struct {
	db *sql.DB
}

func NewNuboAiRepository(db *sql.DB) *NuboAiRepository {
	return &NuboAiRepository{db: db}
}

func (r *NuboAiRepository) InsertUsage(record models.AiUsageRecord) error {
	if r == nil || r.db == nil {
		return nil
	}
	created := record.Created
	if created == 0 {
		created = uint64(time.Now().UnixMilli())
	}
	query := fmt.Sprintf(`INSERT INTO %s%s
		(user_uid, board_uid, action, model, input_tokens, output_tokens, cost_micro_usd, points_charged, created)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		configs.Env.Prefix, models.TABLE_AI_USAGE_LOG)
	_, err := r.db.Exec(
		query,
		record.UserUid,
		record.BoardUid,
		record.Action,
		record.Model,
		record.InputTokens,
		record.OutputTokens,
		record.CostMicroUSD,
		record.PointsCharged,
		created,
	)
	return err
}

func (r *NuboAiRepository) GetMonthlyUsage(monthStartMs uint64) (models.AiMonthlyUsageSummary, error) {
	summary := models.AiMonthlyUsageSummary{MonthStartMs: monthStartMs}
	if r == nil || r.db == nil {
		return summary, nil
	}
	query := fmt.Sprintf(`SELECT
		COUNT(*),
		COALESCE(SUM(input_tokens), 0),
		COALESCE(SUM(output_tokens), 0),
		COALESCE(SUM(cost_micro_usd), 0),
		COALESCE(SUM(points_charged), 0)
		FROM %s%s WHERE created >= ?`,
		configs.Env.Prefix, models.TABLE_AI_USAGE_LOG)
	err := r.db.QueryRow(query, monthStartMs).Scan(
		&summary.TotalCalls,
		&summary.TotalInputTokens,
		&summary.TotalOutputTokens,
		&summary.TotalCostMicroUSD,
		&summary.TotalPointsSpent,
	)
	if err != nil {
		return summary, err
	}
	summary.TotalCostUSD = float64(summary.TotalCostMicroUSD) / 1_000_000.0
	return summary, nil
}

func (r *NuboAiRepository) CountUserDailyUsage(userUid uint, dayStartMs uint64) (int, error) {
	if r == nil || r.db == nil || userUid < 1 {
		return 0, nil
	}
	var count int
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s%s WHERE user_uid = ? AND created >= ?`,
		configs.Env.Prefix, models.TABLE_AI_USAGE_LOG)
	err := r.db.QueryRow(query, userUid, dayStartMs).Scan(&count)
	return count, err
}

func (r *NuboAiRepository) CountUserDailyReactionRewards(userUid uint, dayStartMs uint64) (int, error) {
	if r == nil || r.db == nil || userUid < 1 {
		return 0, nil
	}
	var count int
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s%s WHERE user_uid = ? AND action = ? AND created >= ?`,
		configs.Env.Prefix, models.TABLE_POINT_HISTORY)
	err := r.db.QueryRow(query, userUid, uint(models.POINT_ACTION_REACTION), dayStartMs).Scan(&count)
	return count, err
}

func (r *NuboAiRepository) HasPostReactionRow(postUid uint, userUid uint) bool {
	if r == nil || r.db == nil || postUid < 1 || userUid < 1 {
		return false
	}
	var count int
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s%s WHERE post_uid = ? AND user_uid = ?`,
		configs.Env.Prefix, models.TABLE_POST_LIKE)
	if err := r.db.QueryRow(query, postUid, userUid).Scan(&count); err != nil {
		return true
	}
	return count > 0
}
