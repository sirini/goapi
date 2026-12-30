package repositories

import (
	"database/sql"
	"errors"

	"github.com/sirini/goapi/pkg/models"
)

var (
	ErrCategoriesChanged = errors.New("the categories were changed by someone else")
	ErrLastCategory      = errors.New("a board needs at least one category")
	ErrNoCategory        = errors.New("this board has no category")
)

// 글 p가 속한 게시판의 첫 분류
const firstCategoryOfPost = "(SELECT c.uid FROM {p}board_category c WHERE c.board_uid = p.board_uid ORDER BY c.sort, c.uid LIMIT 1)"

// GetCategoryUsage는 분류마다 글이 몇 개 있는지 함께 돌려준다.
func (r *NuboAdminRepository) GetCategoryUsage(boardUid uint) ([]models.BoardCategory, error) {
	items := make([]models.BoardCategory, 0)
	rows, err := r.db.Query(withPrefix(`SELECT c.uid, c.name, (SELECT COUNT(*) FROM {p}post p WHERE p.category_uid = c.uid AND p.board_uid = c.board_uid AND p.status <> ?)
		FROM {p}board_category c WHERE c.board_uid = ? ORDER BY c.sort, c.uid`), models.CONTENT_REMOVED, boardUid)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		item := models.BoardCategory{}
		if err := rows.Scan(&item.Uid, &item.Name, &item.Posts); err != nil {
			return items, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// SaveCategories는 분류를 더하고, 이름과 순서를 바꾸고, 지우는 일을 한 번에 한다. 하나라도 안 되면 아무것도 바뀌지 않는다.
// 이름을 바꾼 분류는 번호가 그대로라서 글이 따라온다. 지우는 분류의 글은 고른 분류로 먼저 옮긴다.
func (r *NuboAdminRepository) SaveCategories(boardUid uint, edit models.CategoryEdit) error {
	if len(edit.Items) < 1 {
		return ErrLastCategory
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 글을 쓰는 쪽(postCategoryTx)도 분류를 먼저 잠그므로, 지우는 중인 분류로 글이 올라가지 않는다.
	left, err := lockCategories(tx, boardUid)
	if err != nil {
		return err
	}
	// 지금 있는 분류는 남기거나 지운다고 빠짐없이 적혀 있어야 한다. 다른 창에서 만든 분류를 모르고 지우지 않게 한다.
	take := func(uid uint) bool {
		found := left[uid]
		delete(left, uid)
		return found
	}
	for _, item := range edit.Items {
		if item.Uid > 0 && !take(item.Uid) {
			return ErrCategoriesChanged
		}
	}
	for _, removed := range edit.Removed {
		if !take(removed.Uid) || removed.To < 0 || removed.To >= len(edit.Items) {
			return ErrCategoriesChanged
		}
	}
	if len(left) > 0 {
		return ErrCategoriesChanged
	}

	uids := make([]uint, len(edit.Items))
	for sort, item := range edit.Items {
		uids[sort] = item.Uid
		if item.Uid > 0 {
			if _, err := tx.Exec(withPrefix("UPDATE {p}board_category SET name = ?, sort = ? WHERE uid = ?"), item.Name, sort, item.Uid); err != nil {
				return err
			}
			continue
		}
		result, err := tx.Exec(withPrefix("INSERT INTO {p}board_category (board_uid, name, sort) VALUES (?, ?, ?)"), boardUid, item.Name, sort)
		if err != nil {
			return err
		}
		uid, err := result.LastInsertId()
		if err != nil {
			return err
		}
		uids[sort] = uint(uid)
	}
	for _, removed := range edit.Removed {
		for _, step := range []struct {
			query string
			args  []any
		}{
			{"UPDATE {p}post SET category_uid = ? WHERE category_uid = ? AND board_uid = ?", []any{uids[removed.To], removed.Uid, boardUid}},
			// 예전 웹이 이 분류로 잘못 저장한 다른 게시판의 글은 제 게시판으로 돌려보낸다.
			{"UPDATE {p}post p SET p.category_uid = " + firstCategoryOfPost + " WHERE p.category_uid = ?", []any{removed.Uid}},
			{"DELETE FROM {p}board_category WHERE uid = ?", []any{removed.Uid}},
		} {
			if _, err := tx.Exec(withPrefix(step.query), step.args...); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	postsChanged(r.db)
	return nil
}

func lockCategories(tx *sql.Tx, boardUid uint) (map[uint]bool, error) {
	rows, err := tx.Query(withPrefix("SELECT uid FROM {p}board_category WHERE board_uid = ? FOR UPDATE"), boardUid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	uids := make(map[uint]bool)
	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		uids[uid] = true
	}
	return uids, rows.Err()
}

// 글에 넣을 분류를 정한다. 고른 분류가 이 게시판의 것이 아니면 글이 지금 가진 분류, 그것도 아니면 첫 분류를 쓴다.
// 다른 게시판의 분류가 저장되거나, 이미 지운 분류를 고른 글이 올라가지 않는 일을 막는다. 새 글이면 postUid는 0이다.
func postCategoryTx(tx *sql.Tx, boardUid uint, wanted uint, postUid uint) (uint, error) {
	return pickCategoryTx(tx, `SELECT uid FROM {p}board_category WHERE board_uid = ?
		ORDER BY uid = ? DESC, uid = (SELECT category_uid FROM {p}post WHERE uid = ?) DESC, sort, uid LIMIT 1 LOCK IN SHARE MODE`, boardUid, wanted, postUid)
}

// 다른 게시판으로 옮기는 글의 분류를 정한다. 같은 이름의 분류가 있으면 그대로 이어 가고, 없으면 첫 분류를 쓴다.
func movedCategoryTx(tx *sql.Tx, targetBoardUid uint, postUid uint) (uint, error) {
	return pickCategoryTx(tx, `SELECT uid FROM {p}board_category WHERE board_uid = ?
		ORDER BY name = (SELECT c.name FROM {p}post p JOIN {p}board_category c ON c.uid = p.category_uid WHERE p.uid = ?) DESC, sort, uid LIMIT 1 LOCK IN SHARE MODE`, targetBoardUid, postUid)
}

func pickCategoryTx(tx *sql.Tx, query string, args ...any) (uint, error) {
	var uid uint
	err := tx.QueryRow(withPrefix(query), args...).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNoCategory
	}
	return uid, err
}

// 이름으로 분류를 찾는다. 이름이 같은 것이 있으면 그것만, 없으면 이름에 들어 있는 것을 모두 돌려준다. boardUid가 0이면 모든 게시판에서 찾는다.
func (r *NuboBoardRepository) FindCategoryUids(boardUid uint, name string) []uint {
	uids := make([]uint, 0)
	exact := false
	rows, err := r.db.Query(withPrefix(`SELECT uid, name = ? AS same FROM {p}board_category
		WHERE (? = 0 OR board_uid = ?) AND name LIKE ? ORDER BY same DESC, uid`), name, boardUid, boardUid, "%"+likeEscaper.Replace(name)+"%")
	if err != nil {
		return uids
	}
	defer rows.Close()
	for rows.Next() {
		var uid uint
		var same bool
		if err := rows.Scan(&uid, &same); err != nil {
			return uids
		}
		if exact = exact || same; exact && !same {
			break
		}
		uids = append(uids, uid)
	}
	return uids
}
