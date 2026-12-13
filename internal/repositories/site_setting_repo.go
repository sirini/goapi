package repositories

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

type SiteSettingRepository interface {
	GetAll() (map[string]string, error)
	Get(key string) (string, bool, error)
	SetMany(values map[string]string) error
}

type NuboSiteSettingRepository struct {
	db *sql.DB
}

func NewNuboSiteSettingRepository(db *sql.DB) *NuboSiteSettingRepository {
	return &NuboSiteSettingRepository{db: db}
}

func (r *NuboSiteSettingRepository) GetAll() (map[string]string, error) {
	result := make(map[string]string)
	if r == nil || r.db == nil {
		return result, nil
	}
	query := fmt.Sprintf("SELECT setting_key, setting_value FROM %s%s", configs.Env.Prefix, models.TABLE_SITE_SETTING)
	rows, err := r.db.Query(query)
	if err != nil {
		return result, err
	}
	defer rows.Close()

	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return result, err
		}
		result[key] = value
	}
	return result, rows.Err()
}

func (r *NuboSiteSettingRepository) Get(key string) (string, bool, error) {
	if r == nil || r.db == nil {
		return "", false, nil
	}
	var value string
	query := fmt.Sprintf("SELECT setting_value FROM %s%s WHERE setting_key = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_SITE_SETTING)
	err := r.db.QueryRow(query, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func (r *NuboSiteSettingRepository) SetMany(values map[string]string) error {
	if r == nil || r.db == nil || len(values) == 0 {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := uint64(time.Now().UnixMilli())
	query := fmt.Sprintf(`INSERT INTO %s%s (setting_key, setting_value, updated)
		VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE setting_value = VALUES(setting_value), updated = VALUES(updated)`,
		configs.Env.Prefix, models.TABLE_SITE_SETTING)
	for key, value := range values {
		if _, err := tx.Exec(query, key, value, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
