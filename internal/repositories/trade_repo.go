package repositories

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type TradeRepository interface {
	FindContract(column string, uid uint) (models.TradeContract, error)
	FindContractReviews(contractUid uint) ([]models.TradeReview, error)
	FindContractsByUser(userUid uint, limit uint) ([]models.TradeContract, error)
	FindPartners(postUid uint, sellerUid uint, limit uint) ([]models.TradePartner, error)
	FindWatchedPosts(viewer models.ContentViewer, limit uint) ([]models.HomePostItem, error)
	FindWatchers(postUid uint, limit uint) ([]uint, error)
	FinishContract(contract models.TradeContract, confirmed bool) error
	GetContractPost(postUid uint) (title string, boardId string, err error)
	GetReputation(userUid uint, now uint64, limit uint) (models.TradeReputation, error)
	GetSeller(postUid uint) (uint, error)
	GetWatch(postUid uint, userUid uint) (models.TradeWatchState, error)
	InsertContract(postUid uint, sellerUid uint, buyerUid uint) error
	InsertReview(contract models.TradeContract, param models.TradeReviewParam) error
	SetWatch(postUid uint, userUid uint, watching bool) error
	GetTradeItem(postUid uint) (models.TradeResult, error)
	GetTradeItems(postUids []uint) (map[uint]models.TradeResult, error)
	InsertTradePost(param models.TradeWriteParam, point models.UpdatePointParam) (uint, error)
	UpdateStatus(postUid uint, newStatus models.TradeStatus) error
	UpdateTradePost(param models.TradeModifyParam) error
}

type NuboTradeRepository struct {
	db *sql.DB
}

func (r *NuboTradeRepository) GetTradeItems(postUids []uint) (map[uint]models.TradeResult, error) {
	items := make(map[uint]models.TradeResult, len(postUids))
	if len(postUids) == 0 {
		return items, nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(postUids)), ",")
	args := make([]any, len(postUids))
	for i, uid := range postUids {
		args[i] = uid
	}
	query := fmt.Sprintf(`SELECT post_uid, uid, brand, price, price_type, currency, product_condition,
		location, shipping_type, status, completed FROM %s%s WHERE post_uid IN (%s)`,
		configs.Env.Prefix, models.TABLE_TRADE, placeholders)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var postUid uint
		item := models.TradeResult{}
		if err := rows.Scan(&postUid, &item.Uid, &item.Brand, &item.Price, &item.PriceType, &item.Currency,
			&item.ProductCondition, &item.Location, &item.ShippingType, &item.Status, &item.Completed); err != nil {
			return nil, err
		}
		items[postUid] = item
	}
	return items, rows.Err()
}

func (r *NuboTradeRepository) InsertTradePost(param models.TradeWriteParam, point models.UpdatePointParam) (uint, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return models.FAILED, err
	}
	defer tx.Rollback()
	if err := applyPointChangeTx(tx, point); err != nil {
		return models.FAILED, err
	}
	categoryUid, err := postCategoryTx(tx, param.BoardUid, param.CategoryUid, 0)
	if err != nil {
		return models.FAILED, err
	}
	postQuery := fmt.Sprintf(`INSERT INTO %s%s
		(board_uid, user_uid, category_uid, title, content, submitted, modified, hit, status)
		VALUES (?, ?, ?, ?, ?, ?, 0, 0, ?)`, configs.Env.Prefix, models.TABLE_POST)
	postResult, err := tx.Exec(postQuery, param.BoardUid, param.UserUid, categoryUid, param.Title,
		param.Content, time.Now().UnixMilli(), utils.GetContentStatus(param.IsNotice, param.IsSecret))
	if err != nil {
		return models.FAILED, err
	}
	postUid, err := postResult.LastInsertId()
	if err != nil {
		return models.FAILED, err
	}
	tradeQuery := fmt.Sprintf(`INSERT INTO %s%s
		(post_uid, brand, price, price_type, currency, product_condition, location, shipping_type, status, completed)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`, configs.Env.Prefix, models.TABLE_TRADE)
	if _, err := tx.Exec(tradeQuery, postUid, param.Brand, param.Price, param.PriceType, param.Currency,
		param.ProductCondition, param.Location, param.ShippingType, models.TRADE_AVAILABLE); err != nil {
		return models.FAILED, err
	}
	if err := savePostItemsTx(tx, uint(postUid), param.UserUid, param.ItemUids); err != nil {
		return models.FAILED, err
	}
	if err := saveCommentsClosedTx(tx, uint(postUid), param.CommentsClosed); err != nil {
		return models.FAILED, err
	}
	if err := savePostExtrasTx(tx, uint(postUid), param.Fields, param.Poll); err != nil {
		return models.FAILED, err
	}
	if err := tx.Commit(); err != nil {
		return models.FAILED, err
	}
	return uint(postUid), nil
}

func (r *NuboTradeRepository) UpdateTradePost(param models.TradeModifyParam) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 분류를 저장하는 관리 화면과 서로 기다리지 않도록 글보다 분류를 먼저 잠근다.
	categoryUid, err := postCategoryTx(tx, param.BoardUid, param.CategoryUid, param.PostUid)
	if err != nil {
		return err
	}
	// MySQL은 값이 그대로인 UPDATE를 0행으로 보고하므로 변경 행 수가 아니라 존재 여부로 판단한다.
	var tradeUid uint
	existsQuery := fmt.Sprintf(`SELECT t.uid FROM %s%s AS t JOIN %s%s AS p ON p.uid = t.post_uid
		WHERE p.uid = ? AND p.board_uid = ? AND p.status != ? LIMIT 1 FOR UPDATE`,
		configs.Env.Prefix, models.TABLE_TRADE, configs.Env.Prefix, models.TABLE_POST)
	if err := tx.QueryRow(existsQuery, param.PostUid, param.BoardUid, models.CONTENT_REMOVED).Scan(&tradeUid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("trade post not found")
		}
		return err
	}
	if err := keepRevisionTx(tx, param.PostUid, param.UserUid, param.Title, param.Content); err != nil {
		return err
	}
	postQuery := fmt.Sprintf(`UPDATE %s%s SET category_uid = ?, title = ?, content = ?, modified = ?, status = ?
		WHERE uid = ? AND board_uid = ? LIMIT 1`, configs.Env.Prefix, models.TABLE_POST)
	if _, err := tx.Exec(postQuery, categoryUid, param.Title, param.Content, time.Now().UnixMilli(),
		utils.GetContentStatus(param.IsNotice, param.IsSecret), param.PostUid, param.BoardUid); err != nil {
		return err
	}
	tradeQuery := fmt.Sprintf(`UPDATE %s%s SET brand = ?, price = ?, price_type = ?, currency = ?,
		product_condition = ?, location = ?, shipping_type = ? WHERE uid = ? LIMIT 1`,
		configs.Env.Prefix, models.TABLE_TRADE)
	if _, err := tx.Exec(tradeQuery, param.Brand, param.Price, param.PriceType, param.Currency,
		param.ProductCondition, param.Location, param.ShippingType, tradeUid); err != nil {
		return err
	}
	if err := savePostItemsTx(tx, param.PostUid, param.UserUid, param.ItemUids); err != nil {
		return err
	}
	if err := saveCommentsClosedTx(tx, param.PostUid, param.CommentsClosed); err != nil {
		return err
	}
	if err := savePostExtrasTx(tx, param.PostUid, param.Fields, param.Poll); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	postsChanged(r.db)
	return nil
}

// sql.DB 포인터 주입받기
func NewNuboTradeRepository(db *sql.DB) *NuboTradeRepository {
	return &NuboTradeRepository{db: db}
}

// 물품 거래 내역 가져오기
func (r *NuboTradeRepository) GetTradeItem(postUid uint) (models.TradeResult, error) {
	item := models.TradeResult{}
	query := fmt.Sprintf(`
		SELECT uid, brand, price, price_type, currency, product_condition, location, shipping_type, status, completed
		FROM %s%s WHERE post_uid = ? LIMIT 1`, configs.Env.Prefix, models.TABLE_TRADE)
	err := r.db.QueryRow(query, postUid).Scan(
		&item.Uid,
		&item.Brand,
		&item.Price,
		&item.PriceType,
		&item.Currency,
		&item.ProductCondition,
		&item.Location,
		&item.ShippingType,
		&item.Status,
		&item.Completed,
	)
	return item, err
}

// 거래 상태 업데이트
func (r *NuboTradeRepository) UpdateStatus(postUid uint, newStatus models.TradeStatus) error {
	completed := ""
	if newStatus == models.TRADE_SOLD {
		completed = fmt.Sprintf(", completed = %d", time.Now().UnixMilli())
	} else {
		completed = ", completed = 0"
	}

	query := fmt.Sprintf(`UPDATE %s%s SET status = ? %s WHERE post_uid = ? LIMIT 1`,
		configs.Env.Prefix, models.TABLE_TRADE, completed)
	_, err := r.db.Exec(query, newStatus, postUid)
	return err
}
