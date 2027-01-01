package repositories

import (
	"database/sql"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

type IpBlockRepository interface {
	Find() ([]models.IpBlock, error)
	Remove(uid uint) (bool, error)
	Save(block models.IpBlock, userUid uint) error
}

type NuboIpBlockRepository struct{ db *sql.DB }

func NewNuboIpBlockRepository(db *sql.DB) *NuboIpBlockRepository {
	return &NuboIpBlockRepository{db: db}
}

// 지금 막고 있는 주소
func (r *NuboIpBlockRepository) Find() ([]models.IpBlock, error) {
	items := make([]models.IpBlock, 0)
	rows, err := r.db.Query(withPrefix("SELECT uid, address, memo, created, expires FROM {p}ip_block WHERE expires = 0 OR expires > ? ORDER BY uid DESC"), time.Now().UnixMilli())
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.IpBlock{}
		if err := rows.Scan(&item.Uid, &item.Address, &item.Memo, &item.Created, &item.Expires); err != nil {
			return items, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// 이미 막은 주소면 메모와 기한을 바꾼다. 기한이 지난 주소는 더 가지고 있지 않는다.
func (r *NuboIpBlockRepository) Save(block models.IpBlock, userUid uint) error {
	if _, err := r.db.Exec(withPrefix("DELETE FROM {p}ip_block WHERE expires > 0 AND expires <= ?"), time.Now().UnixMilli()); err != nil {
		return err
	}
	_, err := r.db.Exec(withPrefix(`INSERT INTO {p}ip_block (address, memo, user_uid, created, expires) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE memo = VALUES(memo), user_uid = VALUES(user_uid), created = VALUES(created), expires = VALUES(expires)`),
		block.Address, block.Memo, userUid, block.Created, block.Expires)
	return err
}

func (r *NuboIpBlockRepository) Remove(uid uint) (bool, error) {
	return changedRows(r.db.Exec(withPrefix("DELETE FROM {p}ip_block WHERE uid = ?"), uid))
}
