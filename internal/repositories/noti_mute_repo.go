package repositories

import (
	"database/sql"

	"github.com/sirini/goapi/pkg/models"
)

// 회원이 받지 않기로 한 알림 종류를 저장한다.
type NotiMuteRepository interface {
	FindMuted(userUid uint) ([]models.Noti, error)
	IsMuted(userUid uint, notiType models.Noti) bool
	SaveMuted(userUid uint, types []models.Noti) error
}

type NuboNotiMuteRepository struct{ db *sql.DB }

func NewNuboNotiMuteRepository(db *sql.DB) *NuboNotiMuteRepository {
	return &NuboNotiMuteRepository{db: db}
}

func (r *NuboNotiMuteRepository) FindMuted(userUid uint) ([]models.Noti, error) {
	muted := make([]models.Noti, 0)
	rows, err := r.db.Query(withPrefix("SELECT type FROM {p}noti_mute WHERE user_uid = ? ORDER BY type"), userUid)
	if err != nil {
		return muted, err
	}
	defer rows.Close()
	for rows.Next() {
		var notiType models.Noti
		if err := rows.Scan(&notiType); err != nil {
			return muted, err
		}
		muted = append(muted, notiType)
	}
	return muted, rows.Err()
}

func (r *NuboNotiMuteRepository) IsMuted(userUid uint, notiType models.Noti) bool {
	var muted bool
	err := r.db.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}noti_mute WHERE user_uid = ? AND type = ?)"), userUid, notiType).Scan(&muted)
	return err == nil && muted
}

func (r *NuboNotiMuteRepository) SaveMuted(userUid uint, types []models.Noti) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(withPrefix("DELETE FROM {p}noti_mute WHERE user_uid = ?"), userUid); err != nil {
		return err
	}
	for _, notiType := range types {
		if _, err := tx.Exec(withPrefix("INSERT IGNORE INTO {p}noti_mute (user_uid, type) VALUES (?, ?)"), userUid, notiType); err != nil {
			return err
		}
	}
	return tx.Commit()
}
