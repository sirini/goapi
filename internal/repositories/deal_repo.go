package repositories

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/linkurl"
	"github.com/sirini/goapi/pkg/models"
)

type DealRepository interface {
	GetDeals(postUids []uint) (map[uint]models.DealResult, error)
	SetClosed(postUid uint, closed bool) error
	DismissReports(postUid uint) error
	FindByLink(address string, exceptPostUid uint, since uint64) ([]models.DealDuplicate, error)
	FindReporters(postUid uint) ([]uint, error)
	GetStoredText(table models.Table, uid uint) (string, error)
	InsertReport(postUid uint, userUid uint) (bool, error)
	MarkReported(userUid uint, deals map[uint]models.DealResult) error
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
			affiliate, closed, official_url, preview_title, preview_description, preview_image,
			(SELECT COUNT(*) FROM %[1]s%[3]s r WHERE r.post_uid = d.post_uid AND r.dismissed = 0)
		FROM %[1]s%[2]s d WHERE post_uid IN (%[4]s)`, configs.Env.Prefix, models.TABLE_DEAL, models.TABLE_DEAL_REPORT, placeholders), args...)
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
			&deal.PreviewDescription, &deal.PreviewImage, &deal.Reports); err != nil {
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

// 끝났다고 알린다. 이미 알린 회원이면 false를 돌려준다.
func (r *NuboDealRepository) InsertReport(postUid uint, userUid uint) (bool, error) {
	result, err := r.db.Exec(withPrefix("INSERT IGNORE INTO {p}deal_report (post_uid, user_uid, created) VALUES (?, ?, ?)"),
		postUid, userUid, time.Now().UnixMilli())
	if err != nil {
		return false, err
	}
	added, err := result.RowsAffected()
	return added > 0, err
}

func (r *NuboDealRepository) FindReporters(postUid uint) ([]uint, error) {
	uids := make([]uint, 0)
	rows, err := r.db.Query(withPrefix("SELECT user_uid FROM {p}deal_report WHERE post_uid = ? AND dismissed = 0 ORDER BY created"), postUid)
	if err != nil {
		return uids, err
	}
	defer rows.Close()
	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			return uids, err
		}
		uids = append(uids, uid)
	}
	return uids, rows.Err()
}

func (r *NuboDealRepository) DismissReports(postUid uint) error {
	_, err := r.db.Exec(withPrefix("UPDATE {p}deal_report SET dismissed = 1 WHERE post_uid = ?"), postUid)
	return err
}

// 보고 있는 회원이 이미 알린 글인지 표시한다.
func (r *NuboDealRepository) MarkReported(userUid uint, deals map[uint]models.DealResult) error {
	if userUid < 1 || len(deals) == 0 {
		return nil
	}
	uids := make([]uint, 0, len(deals))
	for uid := range deals {
		uids = append(uids, uid)
	}
	placeholders, args := uidArgs(uids)
	rows, err := r.db.Query(withPrefix("SELECT post_uid FROM {p}deal_report WHERE user_uid = ? AND post_uid IN ("+placeholders+")"),
		append([]any{userUid}, args...)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			return err
		}
		deal := deals[uid]
		deal.Reported = true
		deals[uid] = deal
	}
	return rows.Err()
}

// 같은 상품 링크로 올라온 구매 글을 최근 것부터 찾는다. 읽을 수 있는 글인지는 서비스에서 확인한다.
func (r *NuboDealRepository) FindByLink(address string, exceptPostUid uint, since uint64) ([]models.DealDuplicate, error) {
	found := make([]models.DealDuplicate, 0)
	key := linkurl.Key(address)
	if key == "" {
		return found, nil
	}
	rows, err := r.db.Query(withPrefix(`SELECT p.board_uid, b.id, p.uid, p.title, d.price, d.currency, p.submitted, d.closed, d.ends
		FROM {p}deal d JOIN {p}post p ON p.uid = d.post_uid JOIN {p}board b ON b.uid = p.board_uid
		WHERE d.url_key = ? AND d.post_uid <> ? AND p.submitted >= ? AND p.status = ? AND b.type = ?
		ORDER BY d.post_uid DESC LIMIT 10`), key, exceptPostUid, since, models.CONTENT_NORMAL, models.BOARD_DEAL)
	if err != nil {
		return found, err
	}
	defer rows.Close()
	now := uint64(time.Now().UnixMilli())
	for rows.Next() {
		item, state := models.DealDuplicate{}, models.DealResult{}
		if err := rows.Scan(&item.BoardUid, &item.BoardId, &item.PostUid, &item.Title, &item.Price, &item.Currency, &item.Created,
			&state.Closed, &state.Ends); err != nil {
			return found, err
		}
		state.Resolve(now)
		item.Ended = state.Ended
		found = append(found, item)
	}
	return found, rows.Err()
}

// 고치기 전의 본문. 구매 글이면 저장된 링크도 붙인다.
func (r *NuboDealRepository) GetStoredText(table models.Table, uid uint) (string, error) {
	if table == models.TABLE_COMMENT {
		var content string
		err := r.db.QueryRow(withPrefix("SELECT content FROM {p}comment WHERE uid = ?"), uid).Scan(&content)
		return content, err
	}
	var content string
	err := r.db.QueryRow(withPrefix(`SELECT CONCAT_WS('\n', p.content, d.url, d.official_url) FROM {p}post p
		LEFT JOIN {p}deal d ON d.post_uid = p.uid WHERE p.uid = ?`), uid).Scan(&content)
	return content, err
}

// 글과 같은 트랜잭션에서 구매 정보를 저장한다. 저장한 시각이 가격을 확인한 시각이 된다.
func saveDealTx(tx *sql.Tx, postUid uint, deal *models.DealInfo) error {
	if deal == nil {
		return nil
	}
	_, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s%s
			(post_uid, url, shop, price, original_price, currency, coupon, ends, checked, affiliate, official_url,
			preview_title, preview_description, preview_image, url_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE url = VALUES(url), shop = VALUES(shop), price = VALUES(price),
			original_price = VALUES(original_price), currency = VALUES(currency), coupon = VALUES(coupon),
			ends = VALUES(ends), checked = VALUES(checked), affiliate = VALUES(affiliate),
			official_url = VALUES(official_url), preview_title = VALUES(preview_title),
			preview_description = VALUES(preview_description), preview_image = VALUES(preview_image), url_key = VALUES(url_key)`,
		configs.Env.Prefix, models.TABLE_DEAL),
		postUid, deal.Url, deal.Shop, deal.Price, deal.OriginalPrice, deal.Currency, deal.Coupon, deal.Ends,
		time.Now().UnixMilli(), deal.Affiliate, deal.OfficialUrl, deal.PreviewTitle, deal.PreviewDescription, deal.PreviewImage, linkurl.Key(deal.Url))
	return err
}
