package repositories

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

var (
	ErrItemNotFound  = errors.New("item not found")
	ErrItemKindInUse = errors.New("items still use this kind")
)

type ItemRepository interface {
	CountRecentRequests(userUid uint, since uint64) (uint, error)
	CountSections(itemUid uint, viewer models.ContentViewer) (map[models.ItemSection]uint, error)
	FindBySlug(slug string) (models.Item, uint, error)
	FindByUid(uid uint) (models.Item, uint, error)
	FindItems(param models.ItemListParam) (models.ItemListResult, error)
	FindKinds() ([]models.ItemKind, error)
	FindPhotos(itemUid uint, viewer models.ContentViewer, limit uint) ([]models.ItemPhoto, error)
	FindPosts(param models.ItemPostParam) ([]models.HomePostItem, error)
	FindSameName(kindUid uint, brand string, name string) (models.Item, error)
	GetPostItems(postUid uint, viewerUid uint) ([]models.ItemLink, error)
	GetPriceSummary(itemUid uint, section models.ItemSection, viewer models.ContentViewer, now uint64) (*models.ItemPriceSummary, error)
	MergeItem(fromUid uint, toUid uint) error
	RemoveItem(uid uint) error
	RemoveKind(uid uint) error
	SaveItem(param models.ItemSaveParam) (uint, error)
	SaveKind(kind models.ItemKind) error
	SlugExists(slug string) (bool, error)
}

type NuboItemRepository struct {
	db *sql.DB
}

// sql.DB 포인터 주입받기
func NewNuboItemRepository(db *sql.DB) *NuboItemRepository {
	return &NuboItemRepository{db: db}
}

func itemQuery(query string) string {
	return strings.ReplaceAll(query, "{p}", configs.Env.Prefix)
}

const itemColumns = `i.uid, i.slug, i.name, i.brand, i.image, i.kind_uid, COALESCE(k.name, ''), i.summary, i.official_url,
	COALESCE(i.attributes, ''), i.status, i.merged_into, i.requested_by, i.modified,
	(SELECT COUNT(*) FROM {p}post_item pi JOIN {p}post p ON p.uid = pi.post_uid WHERE pi.item_uid = i.uid AND p.status IN (0, 1))`

func scanItem(row interface{ Scan(...any) error }) (models.Item, uint, error) {
	item := models.Item{Attributes: make([]models.ItemAttribute, 0)}
	var attributes string
	var mergedInto uint
	err := row.Scan(&item.Uid, &item.Slug, &item.Name, &item.Brand, &item.Image, &item.Kind.Uid, &item.Kind.Name, &item.Summary,
		&item.OfficialUrl, &attributes, &item.Status, &mergedInto, &item.RequestedBy, &item.Modified, &item.PostCount)
	if errors.Is(err, sql.ErrNoRows) {
		return item, 0, ErrItemNotFound
	}
	if err == nil && attributes != "" {
		_ = json.Unmarshal([]byte(attributes), &item.Attributes)
	}
	return item, mergedInto, err
}

func (r *NuboItemRepository) FindBySlug(slug string) (models.Item, uint, error) {
	return scanItem(r.db.QueryRow(itemQuery("SELECT "+itemColumns+
		" FROM {p}item i LEFT JOIN {p}item_kind k ON k.uid = i.kind_uid WHERE i.slug = ? LIMIT 1"), slug))
}

func (r *NuboItemRepository) FindByUid(uid uint) (models.Item, uint, error) {
	return scanItem(r.db.QueryRow(itemQuery("SELECT "+itemColumns+
		" FROM {p}item i LEFT JOIN {p}item_kind k ON k.uid = i.kind_uid WHERE i.uid = ? LIMIT 1"), uid))
}

func (r *NuboItemRepository) FindSameName(kindUid uint, brand string, name string) (models.Item, error) {
	item, _, err := scanItem(r.db.QueryRow(itemQuery("SELECT "+itemColumns+
		` FROM {p}item i LEFT JOIN {p}item_kind k ON k.uid = i.kind_uid
		WHERE i.kind_uid = ? AND i.brand = ? AND i.name = ? AND i.status != ? LIMIT 1`), kindUid, brand, name, models.ITEM_MERGED))
	return item, err
}

func (r *NuboItemRepository) FindItems(param models.ItemListParam) (models.ItemListResult, error) {
	result := models.ItemListResult{Items: make([]models.Item, 0)}
	where := "i.status = ?"
	args := []any{param.Status}
	if param.KindUid > 0 {
		where += " AND i.kind_uid = ?"
		args = append(args, param.KindUid)
	}
	// 단어마다 이름, 브랜드, 종류 이름 중 하나에 들어 있으면 찾는다. "키크론 q1"처럼 함께 적어도 된다.
	words := strings.Fields(param.Keyword)
	for _, word := range words[:min(len(words), 5)] {
		where += " AND CONCAT(i.brand, ' ', i.name, ' ', COALESCE(k.name, '')) LIKE ?"
		args = append(args, "%"+likeEscaper.Replace(word)+"%")
	}
	if err := r.db.QueryRow(itemQuery("SELECT COUNT(*) FROM {p}item i LEFT JOIN {p}item_kind k ON k.uid = i.kind_uid WHERE "+where), args...).Scan(&result.Total); err != nil {
		return result, err
	}
	rows, err := r.db.Query(itemQuery("SELECT "+itemColumns+" FROM {p}item i LEFT JOIN {p}item_kind k ON k.uid = i.kind_uid WHERE "+
		where+" ORDER BY i.modified DESC, i.uid DESC LIMIT ? OFFSET ?"), append(args, param.Limit, (max(param.Page, 1)-1)*param.Limit)...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		item, _, err := scanItem(rows)
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func (r *NuboItemRepository) FindKinds() ([]models.ItemKind, error) {
	kinds := make([]models.ItemKind, 0)
	rows, err := r.db.Query(itemQuery(`SELECT k.uid, k.name, COALESCE(k.attributes, ''), COALESCE(k.questions, ''),
		(SELECT COUNT(*) FROM {p}item i WHERE i.kind_uid = k.uid AND i.status = 0) FROM {p}item_kind k ORDER BY k.uid`))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		kind := models.ItemKind{Attributes: make([]string, 0), Questions: make([]models.ItemQuestion, 0)}
		var attributes, questions string
		if err := rows.Scan(&kind.Uid, &kind.Name, &attributes, &questions, &kind.ItemCount); err != nil {
			return nil, err
		}
		if attributes != "" {
			_ = json.Unmarshal([]byte(attributes), &kind.Attributes)
		}
		if questions != "" {
			_ = json.Unmarshal([]byte(questions), &kind.Questions)
		}
		kinds = append(kinds, kind)
	}
	return kinds, rows.Err()
}

func (r *NuboItemRepository) SaveKind(kind models.ItemKind) error {
	attributes, err := json.Marshal(kind.Attributes)
	if err != nil {
		return err
	}
	var questions any
	if kind.Questions != nil {
		encoded, err := json.Marshal(kind.Questions)
		if err != nil {
			return err
		}
		questions = string(encoded)
	}
	if kind.Uid > 0 {
		_, err = r.db.Exec(itemQuery("UPDATE {p}item_kind SET name = ?, attributes = ?, questions = COALESCE(?, questions) WHERE uid = ? LIMIT 1"),
			kind.Name, string(attributes), questions, kind.Uid)
		return err
	}
	_, err = r.db.Exec(itemQuery("INSERT INTO {p}item_kind (name, attributes, questions, created) VALUES (?, ?, ?, ?)"),
		kind.Name, string(attributes), questions, time.Now().UnixMilli())
	return err
}

func (r *NuboItemRepository) RemoveKind(uid uint) error {
	var used uint
	if err := r.db.QueryRow(itemQuery("SELECT COUNT(*) FROM {p}item WHERE kind_uid = ?"), uid).Scan(&used); err != nil {
		return err
	}
	if used > 0 {
		return ErrItemKindInUse
	}
	_, err := r.db.Exec(itemQuery("DELETE FROM {p}item_kind WHERE uid = ? LIMIT 1"), uid)
	return err
}

func (r *NuboItemRepository) SlugExists(slug string) (bool, error) {
	var count uint
	err := r.db.QueryRow(itemQuery("SELECT COUNT(*) FROM {p}item WHERE slug = ?"), slug).Scan(&count)
	return count > 0, err
}

func (r *NuboItemRepository) CountRecentRequests(userUid uint, since uint64) (uint, error) {
	var count uint
	err := r.db.QueryRow(itemQuery("SELECT COUNT(*) FROM {p}item WHERE requested_by = ? AND created >= ?"), userUid, since).Scan(&count)
	return count, err
}

// 새 아이템을 넣거나 기존 아이템을 고친다. 주소(slug)는 외부 링크가 끊기지 않도록 처음 정한 값을 유지한다.
func (r *NuboItemRepository) SaveItem(param models.ItemSaveParam) (uint, error) {
	attributes, err := json.Marshal(param.Attributes)
	if err != nil {
		return 0, err
	}
	now := time.Now().UnixMilli()
	if param.Uid > 0 {
		_, err = r.db.Exec(itemQuery(`UPDATE {p}item SET kind_uid = ?, name = ?, brand = ?, summary = ?, image = ?, official_url = ?,
			attributes = ?, status = ?, modified = ? WHERE uid = ? AND status != ? LIMIT 1`),
			param.KindUid, param.Name, param.Brand, param.Summary, param.Image, param.OfficialUrl, string(attributes), param.Status, now,
			param.Uid, models.ITEM_MERGED)
		return param.Uid, err
	}
	result, err := r.db.Exec(itemQuery(`INSERT INTO {p}item
		(kind_uid, slug, name, brand, summary, image, official_url, attributes, status, requested_by, created, modified)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		param.KindUid, param.Slug, param.Name, param.Brand, param.Summary, param.Image, param.OfficialUrl, string(attributes),
		param.Status, param.RequestedBy, now, now)
	if err != nil {
		return 0, err
	}
	uid, err := result.LastInsertId()
	return uint(uid), err
}

func (r *NuboItemRepository) RemoveItem(uid uint) error {
	_, err := r.db.Exec(itemQuery("DELETE FROM {p}item WHERE uid = ? LIMIT 1"), uid)
	return err
}

// 같은 제품을 가리키는 아이템을 하나로 합친다. 글과 후기는 모두 옮기고 옛 주소는 새 아이템으로 이어진다.
func (r *NuboItemRepository) MergeItem(fromUid uint, toUid uint) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active uint
	if err := tx.QueryRow(itemQuery("SELECT COUNT(*) FROM {p}item WHERE uid = ? AND status = ? FOR UPDATE"), toUid, models.ITEM_ACTIVE).Scan(&active); err != nil {
		return err
	}
	if active != 1 || fromUid == toUid {
		return ErrItemNotFound
	}
	for _, step := range []struct {
		query string
		args  []any
	}{
		{"INSERT IGNORE INTO {p}post_item (post_uid, item_uid) SELECT post_uid, ? FROM {p}post_item WHERE item_uid = ?", []any{toUid, fromUid}},
		{"DELETE FROM {p}post_item WHERE item_uid = ?", []any{fromUid}},
		// 두 아이템에 모두 후기를 남긴 회원은 남는 아이템의 후기를 쓴다.
		{"UPDATE IGNORE {p}item_review SET item_uid = ? WHERE item_uid = ?", []any{toUid, fromUid}},
		{"DELETE FROM {p}item_review WHERE item_uid = ?", []any{fromUid}},
		{"UPDATE {p}item SET merged_into = ? WHERE merged_into = ?", []any{toUid, fromUid}},
		{"UPDATE {p}item SET status = ?, merged_into = ? WHERE uid = ?", []any{models.ITEM_MERGED, toUid, fromUid}},
	} {
		if _, err := tx.Exec(itemQuery(step.query), step.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// 글에 연결된 아이템. 아직 승인되지 않은 아이템은 요청한 회원에게만 보여준다.
func (r *NuboItemRepository) GetPostItems(postUid uint, viewerUid uint) ([]models.ItemLink, error) {
	items := make([]models.ItemLink, 0)
	rows, err := r.db.Query(itemQuery(`SELECT i.uid, i.slug, i.name, i.brand, i.image FROM {p}post_item pi JOIN {p}item i ON i.uid = pi.item_uid
		WHERE pi.post_uid = ? AND (i.status = ? OR (i.status = ? AND i.requested_by = ? AND ? > 0)) ORDER BY pi.uid`),
		postUid, models.ITEM_ACTIVE, models.ITEM_REQUESTED, viewerUid, viewerUid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.ItemLink{}
		if err := rows.Scan(&item.Uid, &item.Slug, &item.Name, &item.Brand, &item.Image); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// 아이템에 연결된 글 가운데 열람자가 목록에서 볼 수 있는 글만 고르는 조건.
// 비밀글과 지운 글, 서로 차단한 회원의 글은 개수에도 넣지 않는다.
func itemPostSource(viewer models.ContentViewer, needsBody bool) (string, []any) {
	query := `FROM {p}post_item pi JOIN {p}post p ON p.uid = pi.post_uid JOIN {p}board b ON b.uid = p.board_uid
		WHERE pi.item_uid = ? AND p.status IN (0, 1) AND ` + viewer.Clause("b.level_list", "b.uid") + `
		AND NOT EXISTS (SELECT 1 FROM {p}user_black_list bl WHERE (bl.user_uid = p.user_uid AND bl.black_uid = ?)
			OR (bl.user_uid = ? AND bl.black_uid = p.user_uid))`
	args := []any{viewer.UserUid, viewer.UserUid}
	if needsBody {
		query += " AND " + viewer.Clause("b.level_view", "b.uid") + " AND b.point_view >= 0"
	}
	return query, args
}

func itemSectionClause(section models.ItemSection) string {
	switch section {
	case models.ITEM_SECTION_TRADE:
		return fmt.Sprintf(" AND b.type = %d", models.BOARD_TRADE)
	case models.ITEM_SECTION_DEAL:
		return fmt.Sprintf(" AND b.type = %d", models.BOARD_DEAL)
	default:
		return fmt.Sprintf(" AND b.type NOT IN (%d, %d)", models.BOARD_TRADE, models.BOARD_DEAL)
	}
}

func (r *NuboItemRepository) CountSections(itemUid uint, viewer models.ContentViewer) (map[models.ItemSection]uint, error) {
	source, args := itemPostSource(viewer, false)
	counts := map[models.ItemSection]uint{models.ITEM_SECTION_TALK: 0, models.ITEM_SECTION_TRADE: 0, models.ITEM_SECTION_DEAL: 0}
	rows, err := r.db.Query(itemQuery("SELECT b.type, COUNT(*) "+source+" GROUP BY b.type"), append([]any{itemUid}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind models.Board
		var count uint
		if err := rows.Scan(&kind, &count); err != nil {
			return nil, err
		}
		switch kind {
		case models.BOARD_TRADE:
			counts[models.ITEM_SECTION_TRADE] += count
		case models.BOARD_DEAL:
			counts[models.ITEM_SECTION_DEAL] += count
		default:
			counts[models.ITEM_SECTION_TALK] += count
		}
	}
	return counts, rows.Err()
}

func (r *NuboItemRepository) FindPosts(param models.ItemPostParam) ([]models.HomePostItem, error) {
	source, args := itemPostSource(param.Viewer, false)
	source += itemSectionClause(param.Section)
	args = append([]any{param.ItemUid}, args...)
	if param.SinceUid > 0 {
		source += " AND p.uid < ?"
		args = append(args, param.SinceUid)
	}
	rows, err := r.db.Query(itemQuery(`SELECT p.uid, p.board_uid, p.user_uid, p.category_uid, p.title, p.content, p.submitted, p.modified, p.hit, p.status `+
		source+" ORDER BY p.uid DESC LIMIT ?"), append(args, param.Bunch)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return (&NuboHomeRepository{}).AppendItem(rows)
}

// 회원들이 올린 글의 첨부 사진. 본문을 볼 수 있는 게시판의 사진만 쓴다.
func (r *NuboItemRepository) FindPhotos(itemUid uint, viewer models.ContentViewer, limit uint) ([]models.ItemPhoto, error) {
	photos := make([]models.ItemPhoto, 0)
	source, args := itemPostSource(viewer, true)
	rows, err := r.db.Query(itemQuery(`SELECT p.uid, b.id, p.title, (SELECT ft.path FROM {p}file_thumbnail ft WHERE ft.post_uid = p.uid ORDER BY ft.uid LIMIT 1) AS cover `+
		source+itemSectionClause(models.ITEM_SECTION_TALK)+" HAVING cover IS NOT NULL ORDER BY p.uid DESC LIMIT ?"),
		append(append([]any{itemUid}, args...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		photo := models.ItemPhoto{}
		if err := rows.Scan(&photo.PostUid, &photo.BoardId, &photo.Title, &photo.Path); err != nil {
			return nil, err
		}
		photos = append(photos, photo)
	}
	return photos, rows.Err()
}

// 가장 많이 쓰인 통화를 기준으로 가격 범위를 계산한다. 거래 취소와 무료 나눔, 끝난 할인은 넣지 않는다.
func (r *NuboItemRepository) GetPriceSummary(itemUid uint, section models.ItemSection, viewer models.ContentViewer, now uint64) (*models.ItemPriceSummary, error) {
	source, args := itemPostSource(viewer, true)
	args = append([]any{itemUid}, args...)
	table, condition := models.TABLE_TRADE, " AND d.status != ? AND d.price_type != ?"
	extra := []any{models.TRADE_WITHDRAWN, models.TRADE_PRICE_FREE}
	if section == models.ITEM_SECTION_DEAL {
		table, condition = models.TABLE_DEAL, " AND d.closed = 0 AND (d.ends = 0 OR d.ends > ?)"
		extra = []any{now}
	}
	source = strings.Replace(source, "WHERE", fmt.Sprintf("JOIN {p}%s d ON d.post_uid = p.uid WHERE", table), 1)
	summary := models.ItemPriceSummary{}
	err := r.db.QueryRow(itemQuery("SELECT d.currency, COUNT(*), MIN(d.price), AVG(d.price), MAX(d.price) "+source+condition+
		" AND d.price > 0 GROUP BY d.currency ORDER BY COUNT(*) DESC, d.currency LIMIT 1"), append(args, extra...)...).
		Scan(&summary.Currency, &summary.Count, &summary.Min, &summary.Avg, &summary.Max)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &summary, err
}

// 글과 같은 트랜잭션에서 아이템 연결을 바꾼다. 등록된 아이템과 본인이 요청한 아이템만 연결할 수 있고,
// 관리자가 대신 고칠 때 작성자가 요청해 둔 연결이 사라지지 않도록 이미 연결된 아이템은 허용한다.
func savePostItemsTx(tx *sql.Tx, postUid uint, userUid uint, itemUids *[]uint) error {
	if itemUids == nil {
		return nil
	}
	if len(*itemUids) == 0 {
		_, err := tx.Exec(itemQuery("DELETE FROM {p}post_item WHERE post_uid = ?"), postUid)
		return err
	}
	placeholders, args := uidArgs(*itemUids)
	if _, err := tx.Exec(itemQuery("DELETE FROM {p}post_item WHERE post_uid = ? AND item_uid NOT IN ("+placeholders+")"),
		append([]any{postUid}, args...)...); err != nil {
		return err
	}
	_, err := tx.Exec(itemQuery(`INSERT IGNORE INTO {p}post_item (post_uid, item_uid) SELECT ?, uid FROM {p}item
		WHERE uid IN (`+placeholders+`) AND (status = ? OR (status = ? AND requested_by = ?)) ORDER BY uid`),
		append(append([]any{postUid}, args...), models.ITEM_ACTIVE, models.ITEM_REQUESTED, userUid)...)
	return err
}
