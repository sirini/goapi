package repositories

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

var (
	ErrTradeContractExists   = errors.New("a buyer has already been selected for this listing")
	ErrTradeContractNotFound = errors.New("trade confirmation not found")
	ErrTradeReviewExists     = errors.New("you have already left a review for this trade")
)

// 두 사람이 모두 후기를 쓰지 않아도 이 기간이 지나면 남긴 후기를 공개하고 더 받지 않는다.
const TradeReviewWindow = uint64(14 * 24 * 60 * 60 * 1000)

// 관심 거래를 등록하거나 해제한다.
func (r *NuboTradeRepository) SetWatch(postUid uint, userUid uint, watching bool) error {
	if !watching {
		_, err := r.db.Exec(itemQuery("DELETE FROM {p}trade_watch WHERE post_uid = ? AND user_uid = ?"), postUid, userUid)
		return err
	}
	_, err := r.db.Exec(itemQuery("INSERT IGNORE INTO {p}trade_watch (post_uid, user_uid, created) VALUES (?, ?, ?)"),
		postUid, userUid, time.Now().UnixMilli())
	return err
}

func (r *NuboTradeRepository) GetWatch(postUid uint, userUid uint) (models.TradeWatchState, error) {
	state := models.TradeWatchState{}
	err := r.db.QueryRow(itemQuery("SELECT COUNT(*), COALESCE(SUM(user_uid = ?), 0) > 0 FROM {p}trade_watch WHERE post_uid = ?"),
		userUid, postUid).Scan(&state.Count, &state.Mine)
	return state, err
}

// 변경 소식을 받을 회원. 서로 차단한 회원은 뺀다.
func (r *NuboTradeRepository) FindWatchers(postUid uint, limit uint) ([]uint, error) {
	rows, err := r.db.Query(itemQuery(`SELECT w.user_uid FROM {p}trade_watch w JOIN {p}post p ON p.uid = w.post_uid
		WHERE w.post_uid = ? AND p.status IN (0, 1) AND NOT EXISTS (SELECT 1 FROM {p}user_black_list b
			WHERE (b.user_uid = p.user_uid AND b.black_uid = w.user_uid) OR (b.user_uid = w.user_uid AND b.black_uid = p.user_uid))
		ORDER BY w.uid DESC LIMIT ?`), postUid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := make([]uint, 0)
	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		users = append(users, uid)
	}
	return users, rows.Err()
}

func (r *NuboTradeRepository) FindWatchedPosts(viewer models.ContentViewer, limit uint) ([]models.HomePostItem, error) {
	rows, err := r.db.Query(itemQuery(`SELECT p.uid, p.board_uid, p.user_uid, p.category_uid, p.title, p.content, p.submitted, p.modified, p.hit, p.status
		FROM {p}trade_watch w JOIN {p}post p ON p.uid = w.post_uid JOIN {p}board b ON b.uid = p.board_uid
		WHERE w.user_uid = ? AND p.status IN (0, 1) AND `+viewer.Clause("b.level_list", "b.uid")+`
		AND NOT EXISTS (SELECT 1 FROM {p}user_black_list bl WHERE bl.user_uid = p.user_uid AND bl.black_uid = ?)
		ORDER BY w.uid DESC LIMIT ?`), viewer.UserUid, viewer.UserUid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return (&NuboHomeRepository{}).AppendItem(rows)
}

// 판매자에게 쪽지를 보낸 적이 있는 회원. 이 판매글에서 문의한 회원을 먼저 보여준다.
func (r *NuboTradeRepository) FindPartners(postUid uint, sellerUid uint, limit uint) ([]models.TradePartner, error) {
	partners := make([]models.TradePartner, 0)
	rows, err := r.db.Query(itemQuery(`SELECT u.uid, u.name, u.profile, MAX(c.timestamp) AS latest, MAX(c.post_uid = ?) AS here
		FROM {p}chat c JOIN {p}user u ON u.uid = c.from_uid
		WHERE c.to_uid = ? AND c.from_uid != ? AND u.blocked = 0 AND NOT EXISTS (SELECT 1 FROM {p}user_black_list b
			WHERE (b.user_uid = c.to_uid AND b.black_uid = c.from_uid) OR (b.user_uid = c.from_uid AND b.black_uid = c.to_uid))
		GROUP BY u.uid, u.name, u.profile ORDER BY here DESC, latest DESC LIMIT ?`), postUid, sellerUid, sellerUid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		partner := models.TradePartner{}
		if err := rows.Scan(&partner.User.UserUid, &partner.User.Name, &partner.User.Profile, &partner.LastChat, &partner.AskedHere); err != nil {
			return nil, err
		}
		partners = append(partners, partner)
	}
	return partners, rows.Err()
}

const contractColumns = "c.uid, c.post_uid, c.seller_uid, c.buyer_uid, c.status, c.created, c.confirmed"

func contractTargets(contract *models.TradeContract) []any {
	return []any{&contract.Uid, &contract.PostUid, &contract.SellerUid, &contract.BuyerUid, &contract.Status, &contract.Created, &contract.Confirmed}
}

func (r *NuboTradeRepository) FindContract(column string, uid uint) (models.TradeContract, error) {
	contract := models.TradeContract{}
	if column != "uid" && column != "post_uid" {
		return contract, fmt.Errorf("invalid contract column")
	}
	err := r.db.QueryRow(itemQuery("SELECT "+contractColumns+" FROM {p}trade_contract c WHERE c."+column+" = ? LIMIT 1"), uid).Scan(contractTargets(&contract)...)
	if errors.Is(err, sql.ErrNoRows) {
		return contract, ErrTradeContractNotFound
	}
	return contract, err
}

// 판매자가 고른 구매자에게 확인을 요청하고 판매 중인 글을 예약 중으로 바꾼다.
func (r *NuboTradeRepository) InsertContract(postUid uint, sellerUid uint, buyerUid uint) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(itemQuery("INSERT IGNORE INTO {p}trade_contract (post_uid, seller_uid, buyer_uid, status, created) VALUES (?, ?, ?, ?, ?)"),
		postUid, sellerUid, buyerUid, models.TRADE_CONTRACT_REQUESTED, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	if inserted, _ := result.RowsAffected(); inserted != 1 {
		return ErrTradeContractExists
	}
	if _, err := tx.Exec(itemQuery("UPDATE {p}trade SET status = ? WHERE post_uid = ? AND status = ?"),
		models.TRADE_RESERVED, postUid, models.TRADE_AVAILABLE); err != nil {
		return err
	}
	return tx.Commit()
}

// 구매자가 확인하면 거래 완료로 바꾸고, 거절하거나 판매자가 취소하면 다시 판매 중으로 되돌린다.
func (r *NuboTradeRepository) FinishContract(contract models.TradeContract, confirmed bool) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	query := "DELETE FROM {p}trade_contract WHERE uid = ? AND status = ?"
	args := []any{contract.Uid, models.TRADE_CONTRACT_REQUESTED}
	if confirmed {
		query = "UPDATE {p}trade_contract SET status = ?, confirmed = ? WHERE uid = ? AND status = ?"
		args = append([]any{models.TRADE_CONTRACT_CONFIRMED, now}, args...)
	}
	result, err := tx.Exec(itemQuery(query), args...)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return ErrTradeContractNotFound
	}
	if confirmed {
		_, err = tx.Exec(itemQuery("UPDATE {p}trade SET status = ?, completed = ? WHERE post_uid = ?"), models.TRADE_SOLD, now, contract.PostUid)
	} else {
		_, err = tx.Exec(itemQuery("UPDATE {p}trade SET status = ? WHERE post_uid = ? AND status = ?"),
			models.TRADE_AVAILABLE, contract.PostUid, models.TRADE_RESERVED)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *NuboTradeRepository) FindContractsByUser(userUid uint, limit uint) ([]models.TradeContract, error) {
	contracts := make([]models.TradeContract, 0)
	rows, err := r.db.Query(itemQuery("SELECT "+contractColumns+` FROM {p}trade_contract c
		WHERE c.seller_uid = ? OR c.buyer_uid = ? ORDER BY c.uid DESC LIMIT ?`), userUid, userUid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		contract := models.TradeContract{}
		if err := rows.Scan(contractTargets(&contract)...); err != nil {
			return nil, err
		}
		contracts = append(contracts, contract)
	}
	return contracts, rows.Err()
}

// 거래 기록에 보여줄 글 제목과 게시판. 지운 글의 제목도 거래 당사자에게는 남긴다.
func (r *NuboTradeRepository) GetContractPost(postUid uint) (title string, boardId string, err error) {
	err = r.db.QueryRow(itemQuery("SELECT p.title, IF(p.status < 0, '', b.id) FROM {p}post p JOIN {p}board b ON b.uid = p.board_uid WHERE p.uid = ?"),
		postUid).Scan(&title, &boardId)
	return title, boardId, err
}

func (r *NuboTradeRepository) InsertReview(contract models.TradeContract, param models.TradeReviewParam) error {
	target := contract.SellerUid
	if param.UserUid == contract.SellerUid {
		target = contract.BuyerUid
	}
	result, err := r.db.Exec(itemQuery("INSERT IGNORE INTO {p}trade_review (contract_uid, writer_uid, target_uid, rating, content, created) VALUES (?, ?, ?, ?, ?, ?)"),
		contract.Uid, param.UserUid, target, param.Rating, param.Content, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	if inserted, _ := result.RowsAffected(); inserted != 1 {
		return ErrTradeReviewExists
	}
	return nil
}

func (r *NuboTradeRepository) scanReviews(query string, args ...any) ([]models.TradeReview, error) {
	reviews := make([]models.TradeReview, 0)
	rows, err := r.db.Query(itemQuery(`SELECT v.uid, v.rating, v.content, v.created, v.writer_uid, COALESCE(u.name, ''), COALESCE(u.profile, ''), v.writer_uid = c.seller_uid
		FROM {p}trade_review v JOIN {p}trade_contract c ON c.uid = v.contract_uid LEFT JOIN {p}user u ON u.uid = v.writer_uid `+query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		review := models.TradeReview{}
		if err := rows.Scan(&review.Uid, &review.Rating, &review.Content, &review.Created, &review.Writer.UserUid,
			&review.Writer.Name, &review.Writer.Profile, &review.FromSeller); err != nil {
			return nil, err
		}
		reviews = append(reviews, review)
	}
	return reviews, rows.Err()
}

func (r *NuboTradeRepository) FindContractReviews(contractUid uint) ([]models.TradeReview, error) {
	return r.scanReviews("WHERE v.contract_uid = ?", contractUid)
}

// 공개된 후기의 조건: 서로 후기를 남겼거나 작성 기한이 지났다.
const revealedReview = ` ((SELECT COUNT(*) FROM {p}trade_review o WHERE o.contract_uid = v.contract_uid) > 1 OR c.confirmed <= ?)`

func (r *NuboTradeRepository) GetReputation(userUid uint, now uint64, limit uint) (models.TradeReputation, error) {
	result := models.TradeReputation{}
	deadline := now - TradeReviewWindow
	if err := r.db.QueryRow(itemQuery("SELECT COUNT(*) FROM {p}trade_contract WHERE status = ? AND (seller_uid = ? OR buyer_uid = ?)"),
		models.TRADE_CONTRACT_CONFIRMED, userUid, userUid).Scan(&result.Completed); err != nil {
		return result, err
	}
	rows, err := r.db.Query(itemQuery("SELECT v.rating, COUNT(*) FROM {p}trade_review v JOIN {p}trade_contract c ON c.uid = v.contract_uid WHERE v.target_uid = ? AND"+
		revealedReview+" GROUP BY v.rating"), userUid, deadline)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var rating, count uint
		if err := rows.Scan(&rating, &count); err != nil {
			return result, err
		}
		if rating >= 1 && int(rating) <= len(result.Ratings) {
			result.Ratings[rating-1] = count
		}
	}
	if err := rows.Err(); err != nil || limit < 1 {
		return result, err
	}
	result.Reviews, err = r.scanReviews("WHERE v.target_uid = ? AND"+revealedReview+" ORDER BY v.uid DESC LIMIT ?", userUid, deadline, limit)
	return result, err
}

// 글 제목과 판매자, 거래 정보를 한 번에 확인한다.
func (r *NuboTradeRepository) GetSeller(postUid uint) (uint, error) {
	var uid uint
	err := r.db.QueryRow(itemQuery("SELECT p.user_uid FROM {p}post p JOIN {p}trade t ON t.post_uid = p.uid WHERE p.uid = ? AND p.status >= 0"), postUid).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("trade post not found")
	}
	return uid, err
}
