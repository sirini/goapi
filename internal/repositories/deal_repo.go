package repositories

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

type DealRepository interface {
	GetDeals(postUids []uint) (map[uint]models.DealResult, error)
	SetClosed(postUid uint, closed bool) error
}

type NuboDealRepository struct {
	db *sql.DB
}

// sql.DB 포인터 주입받기
func NewNuboDealRepository(db *sql.DB) *NuboDealRepository {
	return &NuboDealRepository{db: db}
}

func uidArgs(uids []uint) (string, []any) {
	args := make([]any, len(uids))
	for i, uid := range uids {
		args[i] = uid
	}
	return strings.TrimRight(strings.Repeat("?,", len(uids)), ","), args
}

// 여러 게시글의 구매 정보를 한 번에 가져온다.
func (r *NuboDealRepository) GetDeals(postUids []uint) (map[uint]models.DealResult, error) {
	deals := make(map[uint]models.DealResult, len(postUids))
	if len(postUids) == 0 {
		return deals, nil
	}
	placeholders, args := uidArgs(postUids)
	rows, err := r.db.Query(fmt.Sprintf(`SELECT post_uid, url, shop, price, original_price, currency, coupon, ends, checked,
			affiliate, closed, official_url, preview_title, preview_description, preview_image
		FROM %s%s WHERE post_uid IN (%s)`, configs.Env.Prefix, models.TABLE_DEAL, placeholders), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := uint64(time.Now().UnixMilli())
	for rows.Next() {
		var postUid uint
		deal := models.DealResult{}
		if err := rows.Scan(&postUid, &deal.Url, &deal.Shop, &deal.Price, &deal.OriginalPrice, &deal.Currency, &deal.Coupon,
			&deal.Ends, &deal.Checked, &deal.Affiliate, &deal.Closed, &deal.OfficialUrl, &deal.PreviewTitle,
			&deal.PreviewDescription, &deal.PreviewImage); err != nil {
			return nil, err
		}
		deal.Resolve(now)
		deals[postUid] = deal
	}
	return deals, rows.Err()
}

func (r *NuboDealRepository) SetClosed(postUid uint, closed bool) error {
	_, err := r.db.Exec(fmt.Sprintf("UPDATE %s%s SET closed = ? WHERE post_uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_DEAL), closed, postUid)
	return err
}

// 글과 같은 트랜잭션에서 구매 정보를 저장한다. 저장한 시각이 가격을 확인한 시각이 된다.
func saveDealTx(tx *sql.Tx, postUid uint, deal *models.DealInfo) error {
	if deal == nil {
		return nil
	}
	_, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s%s
			(post_uid, url, shop, price, original_price, currency, coupon, ends, checked, affiliate, official_url,
			preview_title, preview_description, preview_image)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE url = VALUES(url), shop = VALUES(shop), price = VALUES(price),
			original_price = VALUES(original_price), currency = VALUES(currency), coupon = VALUES(coupon),
			ends = VALUES(ends), checked = VALUES(checked), affiliate = VALUES(affiliate),
			official_url = VALUES(official_url), preview_title = VALUES(preview_title),
			preview_description = VALUES(preview_description), preview_image = VALUES(preview_image)`,
		configs.Env.Prefix, models.TABLE_DEAL),
		postUid, deal.Url, deal.Shop, deal.Price, deal.OriginalPrice, deal.Currency, deal.Coupon, deal.Ends,
		time.Now().UnixMilli(), deal.Affiliate, deal.OfficialUrl, deal.PreviewTitle, deal.PreviewDescription, deal.PreviewImage)
	return err
}
