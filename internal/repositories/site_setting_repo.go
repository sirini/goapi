package repositories

import (
	"database/sql"
	"fmt"
	"sync"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

const siteSettingCacheTTL = 30 * time.Second

type SiteSettingRepository interface {
	GetAll() (map[string]string, error)
	Get(key string) (string, bool, error)
	SetMany(values map[string]string) error
}

type NuboSiteSettingRepository struct {
	db        *sql.DB
	mu        sync.RWMutex
	cache     map[string]string
	expiresAt time.Time
}

func NewNuboSiteSettingRepository(db *sql.DB) *NuboSiteSettingRepository {
	return &NuboSiteSettingRepository{db: db}
}

func cloneStringMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (r *NuboSiteSettingRepository) GetAll() (map[string]string, error) {
	if r == nil || r.db == nil {
		return map[string]string{}, nil
	}

	now := time.Now()
	r.mu.RLock()
	if r.cache != nil && now.Before(r.expiresAt) {
		cloned := cloneStringMap(r.cache)
		r.mu.RUnlock()
		return cloned, nil
	}
	r.mu.RUnlock()

	query := fmt.Sprintf("SELECT setting_key, setting_value FROM %s%s", configs.Env.Prefix, models.TABLE_SITE_SETTING)
	rows, err := r.db.Query(query)
	if err != nil {
		return map[string]string{}, err
	}
	defer rows.Close()

	loaded := make(map[string]string)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return loaded, err
		}
		loaded[key] = value
	}
	if err := rows.Err(); err != nil {
		return loaded, err
	}

	r.mu.Lock()
	r.cache = loaded
	r.expiresAt = time.Now().Add(siteSettingCacheTTL)
	r.mu.Unlock()

	return cloneStringMap(loaded), nil
}

func (r *NuboSiteSettingRepository) Get(key string) (string, bool, error) {
	if r == nil || r.db == nil {
		return "", false, nil
	}
	values, err := r.GetAll()
	if err != nil {
		return "", false, err
	}
	val, ok := values[key]
	return val, ok, nil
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
	if err := tx.Commit(); err != nil {
		return err
	}

	r.mu.Lock()
	r.cache = nil
	r.expiresAt = time.Time{}
	r.mu.Unlock()
	return nil
}
