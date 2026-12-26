package repositories

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

var (
	ErrStickerMissing = errors.New("sticker pack is not available")
	ErrStickerState   = errors.New("this sticker pack has already been reviewed")
)

// 회원이 만든 이모티콘 묶음과 받은 기록을 저장한다.
type StickerRepository interface {
	AcquirePack(userUid uint, packUid uint, price int, creatorPoint int) (bool, error)
	CancelPack(userUid uint, packUid uint) ([]string, error)
	CountPending(userUid uint) (int, error)
	FindUsableSticker(userUid uint, stickerUid uint) (string, error)
	HasBuiltInPack(key string) (bool, error)
	InsertBuiltInPack(pack models.BuiltInStickerPack, paths []string) error
	InsertPack(param models.StickerSubmitParam, paths []string) (uint, error)
	ListPacks(param models.StickerListParam) ([]models.StickerPack, uint, error)
	ReviewPack(param models.StickerReviewParam) (uint, []string, error)
}

type NuboStickerRepository struct{ db *sql.DB }

func NewNuboStickerRepository(db *sql.DB) *NuboStickerRepository {
	return &NuboStickerRepository{db: db}
}

// 새 묶음은 검토 대기로 저장한다. 만든 회원은 포인트를 내지 않고 바로 받은 것으로 둔다.
func (r *NuboStickerRepository) InsertPack(param models.StickerSubmitParam, paths []string) (uint, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	result, err := tx.Exec(withPrefix("INSERT INTO {p}sticker_pack (user_uid, name, description, created) VALUES (?, ?, ?, ?)"),
		param.UserUid, param.Name, param.Description, now)
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := insertStickersTx(tx, id, paths); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(withPrefix("INSERT INTO {p}sticker_owner (user_uid, pack_uid, created) VALUES (?, ?, ?)"), param.UserUid, id, now); err != nil {
		return 0, err
	}
	return uint(id), tx.Commit()
}

func insertStickersTx(tx *sql.Tx, packUid int64, paths []string) error {
	for _, path := range paths {
		if _, err := tx.Exec(withPrefix("INSERT INTO {p}sticker (pack_uid, path) VALUES (?, ?)"), packUid, path); err != nil {
			return err
		}
	}
	return nil
}

// 관리자가 내린 기본 묶음도 있는 것으로 본다.
func (r *NuboStickerRepository) HasBuiltInPack(key string) (bool, error) {
	var exists bool
	err := r.db.QueryRow(withPrefix("SELECT EXISTS (SELECT 1 FROM {p}sticker_pack WHERE built_in = ?)"), key).Scan(&exists)
	return exists, err
}

// 기본 묶음은 만든 회원 없이 바로 공개한다.
func (r *NuboStickerRepository) InsertBuiltInPack(pack models.BuiltInStickerPack, paths []string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(withPrefix("INSERT INTO {p}sticker_pack (user_uid, name, description, status, built_in, created) VALUES (0, ?, ?, ?, ?, ?)"),
		pack.Name, pack.Description, models.STICKER_APPROVED, pack.Key, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	if err := insertStickersTx(tx, id, paths); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *NuboStickerRepository) CountPending(userUid uint) (int, error) {
	var count int
	err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}sticker_pack WHERE user_uid = ? AND status = ?"), userUid, models.STICKER_PENDING).Scan(&count)
	return count, err
}

func (r *NuboStickerRepository) ListPacks(param models.StickerListParam) ([]models.StickerPack, uint, error) {
	packs := make([]models.StickerPack, 0)
	where, args := " WHERE 1 = 1", []any{}
	if !param.AnyStatus {
		where, args = where+" AND p.status = ?", append(args, param.Status)
	}
	if param.WriterUid > 0 {
		where, args = where+" AND p.user_uid = ?", append(args, param.WriterUid)
	}
	if param.OwnerUid > 0 {
		where += " AND (p.built_in <> '' OR EXISTS (SELECT 1 FROM {p}sticker_owner mine WHERE mine.pack_uid = p.uid AND mine.user_uid = ?))"
		args = append(args, param.OwnerUid)
	}
	if param.Keyword != "" {
		pattern := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(param.Keyword) + "%"
		where, args = where+" AND (p.name LIKE ? OR p.description LIKE ?)", append(args, pattern, pattern)
	}
	var total uint
	if err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}sticker_pack p"+where), args...).Scan(&total); err != nil {
		return packs, 0, err
	}
	order := " ORDER BY p.uid DESC"
	if param.Sort == "popular" {
		order = " ORDER BY holders DESC, p.uid DESC"
	}
	query := `SELECT p.uid, p.name, p.description, p.status, p.reason, p.created, p.user_uid, COALESCE(u.name, ''), COALESCE(u.profile, ''),
		(SELECT COUNT(*) FROM {p}sticker_owner o WHERE o.pack_uid = p.uid AND o.user_uid <> p.user_uid) AS holders,
		p.built_in <> '' OR EXISTS (SELECT 1 FROM {p}sticker_owner v WHERE v.pack_uid = p.uid AND v.user_uid = ?), p.built_in <> ''
		FROM {p}sticker_pack p LEFT JOIN {p}user u ON u.uid = p.user_uid`
	rows, err := r.db.Query(withPrefix(query+where+order+" LIMIT ? OFFSET ?"),
		append(append([]any{param.ViewerUid}, args...), param.Limit, (max(param.Page, 1)-1)*param.Limit)...)
	if err != nil {
		return packs, 0, err
	}
	defer rows.Close()
	index := make(map[uint]int)
	uids := make([]uint, 0)
	for rows.Next() {
		pack := models.StickerPack{Stickers: make([]models.Sticker, 0)}
		if err := rows.Scan(&pack.Uid, &pack.Name, &pack.Description, &pack.Status, &pack.Reason, &pack.Created,
			&pack.Writer.UserUid, &pack.Writer.Name, &pack.Writer.Profile, &pack.Holders, &pack.Owned, &pack.BuiltIn); err != nil {
			return packs, 0, err
		}
		index[pack.Uid] = len(packs)
		uids = append(uids, pack.Uid)
		packs = append(packs, pack)
	}
	if err := rows.Err(); err != nil {
		return packs, 0, err
	}
	marks, ids := uniqueUintArgs(uids)
	if len(ids) == 0 {
		return packs, total, nil
	}
	images, err := r.db.Query(withPrefix("SELECT uid, pack_uid, path FROM {p}sticker WHERE pack_uid IN ("+marks+") ORDER BY uid"), ids...)
	if err != nil {
		return packs, 0, err
	}
	defer images.Close()
	for images.Next() {
		var packUid uint
		sticker := models.Sticker{}
		if err := images.Scan(&sticker.Uid, &packUid, &sticker.Path); err != nil {
			return packs, 0, err
		}
		pack := &packs[index[packUid]]
		pack.Stickers = append(pack.Stickers, sticker)
	}
	return packs, total, images.Err()
}

// 받은 묶음에 들어 있고 지금 쓸 수 있는 이모티콘의 그림 경로를 찾는다.
func (r *NuboStickerRepository) FindUsableSticker(userUid uint, stickerUid uint) (string, error) {
	var path string
	err := r.db.QueryRow(withPrefix(`SELECT s.path FROM {p}sticker s JOIN {p}sticker_pack p ON p.uid = s.pack_uid
		LEFT JOIN {p}sticker_owner o ON o.pack_uid = p.uid AND o.user_uid = ?
		WHERE s.uid = ? AND p.status = ? AND (p.built_in <> '' OR o.user_uid IS NOT NULL)`),
		userUid, stickerUid, models.STICKER_APPROVED).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrStickerMissing
	}
	return path, err
}

// 포인트를 내고 묶음을 받는다. 이미 받았으면 포인트를 다시 쓰지 않고 false를 돌려준다.
func (r *NuboStickerRepository) AcquirePack(userUid uint, packUid uint, price int, creatorPoint int) (bool, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var creatorUid uint
	var builtIn bool
	err = tx.QueryRow(withPrefix("SELECT user_uid, built_in <> '' FROM {p}sticker_pack WHERE uid = ? AND status = ? FOR UPDATE"), packUid, models.STICKER_APPROVED).Scan(&creatorUid, &builtIn)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrStickerMissing
	}
	if err != nil || builtIn {
		return false, err
	}
	result, err := tx.Exec(withPrefix("INSERT IGNORE INTO {p}sticker_owner (user_uid, pack_uid, paid, created) VALUES (?, ?, ?, ?)"),
		userUid, packUid, price, time.Now().UnixMilli())
	if err != nil {
		return false, err
	}
	if added, err := result.RowsAffected(); err != nil || added == 0 {
		return false, err
	}
	if price > 0 {
		if err := changePointTx(tx, models.UpdatePointParam{UserUid: userUid, Action: models.POINT_ACTION_STICKER, Point: -price}); err != nil {
			return false, err
		}
	}
	if creatorUid > 0 && creatorUid != userUid {
		if err := grantPointTx(tx, models.UpdatePointParam{UserUid: creatorUid, Action: models.POINT_ACTION_STICKER_SALE, Point: creatorPoint}); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

func stickerPathsTx(tx *sql.Tx, packUid uint) ([]string, error) {
	rows, err := tx.Query(withPrefix("SELECT path FROM {p}sticker WHERE pack_uid = ?"), packUid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	paths := make([]string, 0)
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, rows.Err()
}

// 만든 회원과 지워야 할 그림 경로를 돌려준다. 승인된 묶음을 내리면 받은 회원에게 낸 포인트를 돌려준다.
func (r *NuboStickerRepository) ReviewPack(param models.StickerReviewParam) (uint, []string, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	var creatorUid uint
	var current models.StickerStatus
	err = tx.QueryRow(withPrefix("SELECT user_uid, status FROM {p}sticker_pack WHERE uid = ? FOR UPDATE"), param.Uid).Scan(&creatorUid, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, ErrStickerMissing
	}
	if err != nil {
		return 0, nil, err
	}
	reviewing := current == models.STICKER_PENDING && (param.Status == models.STICKER_APPROVED || param.Status == models.STICKER_REJECTED)
	removing := current == models.STICKER_APPROVED && param.Status == models.STICKER_REMOVED
	if !reviewing && !removing {
		return 0, nil, ErrStickerState
	}
	if _, err := tx.Exec(withPrefix("UPDATE {p}sticker_pack SET status = ?, reason = ?, reviewer_uid = ?, reviewed = ? WHERE uid = ?"),
		param.Status, param.Reason, param.AdminUid, time.Now().UnixMilli(), param.Uid); err != nil {
		return 0, nil, err
	}
	paths := make([]string, 0)
	if param.Status != models.STICKER_APPROVED {
		if paths, err = stickerPathsTx(tx, param.Uid); err != nil {
			return 0, nil, err
		}
		if removing {
			if err := refundStickerTx(tx, param.Uid); err != nil {
				return 0, nil, err
			}
		}
		for _, table := range []string{"sticker", "sticker_owner"} {
			if _, err := tx.Exec(withPrefix("DELETE FROM {p}"+table+" WHERE pack_uid = ?"), param.Uid); err != nil {
				return 0, nil, err
			}
		}
	}
	return creatorUid, paths, tx.Commit()
}

func refundStickerTx(tx *sql.Tx, packUid uint) error {
	rows, err := tx.Query(withPrefix("SELECT user_uid, paid FROM {p}sticker_owner WHERE pack_uid = ? AND paid > 0"), packUid)
	if err != nil {
		return err
	}
	defer rows.Close()
	refunds := make([]models.UpdatePointParam, 0)
	for rows.Next() {
		refund := models.UpdatePointParam{Action: models.POINT_ACTION_STICKER}
		if err := rows.Scan(&refund.UserUid, &refund.Point); err != nil {
			return err
		}
		refunds = append(refunds, refund)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_ = rows.Close()
	for _, refund := range refunds {
		if err := grantPointTx(tx, refund); err != nil {
			return err
		}
	}
	return nil
}

// 아직 승인되지 않은 내 묶음을 지운다. 승인된 묶음은 이미 받은 회원이 있으므로 관리자만 내릴 수 있다.
func (r *NuboStickerRepository) CancelPack(userUid uint, packUid uint) ([]string, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	paths, err := stickerPathsTx(tx, packUid)
	if err != nil {
		return nil, err
	}
	result, err := tx.Exec(withPrefix("DELETE FROM {p}sticker_pack WHERE uid = ? AND user_uid = ? AND status <> ?"), packUid, userUid, models.STICKER_APPROVED)
	if err != nil {
		return nil, err
	}
	if removed, err := result.RowsAffected(); err != nil || removed == 0 {
		if err == nil {
			err = ErrStickerMissing
		}
		return nil, err
	}
	return paths, tx.Commit()
}
