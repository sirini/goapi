package repositories

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/sirini/goapi/pkg/models"
)

var ErrPhotoGone = errors.New("photo not found")

// 본문에 넣으려고 올린 사진을 모아 보는 곳. 모두 그 회원 자신의 사진만 다룬다.
type PhotoRepository interface {
	FindPhotos(param models.PhotoListParam) (models.PhotoList, error)
	FindUsage(userUid uint, uid uint) (models.PhotoUsage, error)
	SaveText(param models.PhotoTextParam) error
}

type NuboPhotoRepository struct{ db *sql.DB }

func NewNuboPhotoRepository(db *sql.DB) *NuboPhotoRepository { return &NuboPhotoRepository{db: db} }

// 익명 게시판의 사진은 누가 올렸는지 남기지 않는다. 게시판을 익명으로 바꾸기 전에 올린 사진도 보여 주지 않는다.
const ownPhotos = `i.user_uid = ? AND NOT EXISTS (SELECT 1 FROM {p}anonymous_board a WHERE a.board_uid = i.board_uid)`

var likeText = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

func (r *NuboPhotoRepository) FindPhotos(param models.PhotoListParam) (models.PhotoList, error) {
	list := models.PhotoList{Photos: make([]models.Photo, 0)}
	if err := r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}image i WHERE "+ownPhotos), param.UserUid).Scan(&list.Total); err != nil || list.Total == 0 {
		return list, err
	}
	query, args := ownPhotos, []any{param.UserUid}
	if param.Before > 0 {
		query, args = query+" AND i.uid < ?", append(args, param.Before)
	}
	if param.Keyword != "" {
		like := "%" + likeText.Replace(param.Keyword) + "%"
		query, args = query+" AND (i.name LIKE ? OR i.alt LIKE ?)", append(args, like, like)
	}
	rows, err := r.db.Query(withPrefix(`SELECT i.uid, i.path, i.name, i.alt, i.width, i.height, i.timestamp, b.id, b.name
		FROM {p}image i JOIN {p}board b ON b.uid = i.board_uid WHERE `+query+" ORDER BY i.uid DESC LIMIT ?"), append(args, param.Limit+1)...)
	if err != nil {
		return list, err
	}
	defer rows.Close()
	for rows.Next() {
		photo := models.Photo{}
		if err := rows.Scan(&photo.Uid, &photo.Path, &photo.Name, &photo.Alt, &photo.Width, &photo.Height, &photo.Created, &photo.BoardId, &photo.BoardName); err != nil {
			return list, err
		}
		list.Photos = append(list.Photos, photo)
	}
	if uint(len(list.Photos)) > param.Limit {
		list.Photos, list.More = list.Photos[:param.Limit], true
	}
	return list, rows.Err()
}

func (r *NuboPhotoRepository) SaveText(param models.PhotoTextParam) error {
	var found bool
	if err := r.db.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}image i WHERE i.uid = ? AND "+ownPhotos+")"), param.Uid, param.UserUid).Scan(&found); err != nil {
		return err
	}
	if !found {
		return ErrPhotoGone
	}
	_, err := r.db.Exec(withPrefix("UPDATE {p}image SET name = ?, alt = ? WHERE uid = ?"), param.Name, param.Alt, param.Uid)
	return err
}

// 글을 고칠 때마다 적어 두지 않고 물을 때 본문에서 찾는다. 적어 둔 것이 실제와 어긋날 일이 없고, 지우거나 자세히 볼 때만 묻는다.
func (r *NuboPhotoRepository) FindUsage(userUid uint, uid uint) (models.PhotoUsage, error) {
	usage := models.PhotoUsage{Posts: make([]models.PhotoPost, 0)}
	var path string
	err := r.db.QueryRow(withPrefix("SELECT i.path FROM {p}image i WHERE i.uid = ? AND "+ownPhotos), uid, userUid).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrPhotoGone
	}
	if err != nil {
		return usage, err
	}
	like := "%" + likeText.Replace(path) + "%"
	rows, err := r.db.Query(withPrefix(`SELECT p.uid, p.title, b.id FROM {p}post p JOIN {p}board b ON b.uid = p.board_uid
		WHERE p.user_uid = ? AND p.status <> ?
			AND (p.content LIKE ? OR EXISTS(SELECT 1 FROM {p}post_meta m WHERE m.post_uid = p.uid AND m.cover = ?))
		ORDER BY p.uid DESC LIMIT ?`), userUid, models.CONTENT_REMOVED, like, path, models.MaxPhotoPosts)
	if err != nil {
		return usage, err
	}
	defer rows.Close()
	for rows.Next() {
		post := models.PhotoPost{}
		if err := rows.Scan(&post.Uid, &post.Title, &post.BoardId); err != nil {
			return usage, err
		}
		usage.Posts = append(usage.Posts, post)
	}
	if err := rows.Err(); err != nil {
		return usage, err
	}
	err = r.db.QueryRow(withPrefix("SELECT COUNT(*) FROM {p}post_draft WHERE user_uid = ? AND data LIKE ?"), userUid, like).Scan(&usage.Drafts)
	return usage, err
}

var bodyPhotoPath = regexp.MustCompile(`/upload/images/[0-9A-Za-z/._-]+`)

// keepSharedPhotosTx는 지울 게시판에서 올렸지만 올린 사람이 다른 게시판의 글에서도 쓰는 사진을 그 게시판으로 옮긴다.
// 그러지 않으면 게시판 하나를 지울 때 남은 글의 그림이 깨진다.
func keepSharedPhotosTx(tx *sql.Tx, boardUid uint) error {
	var found bool
	if err := tx.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}image WHERE board_uid = ?)"), boardUid).Scan(&found); err != nil || !found {
		return err
	}
	// 글이 많은 사이트에서도 사진을 올린 사람의 글만 읽는다.
	used := make(map[string]uint)
	for table, column := range map[string]string{"post": "content", "post_draft": "data"} {
		query := fmt.Sprintf(`SELECT t.board_uid, t.%s FROM {p}%s t
			JOIN (SELECT DISTINCT user_uid FROM {p}image WHERE board_uid = ?) u ON u.user_uid = t.user_uid
			WHERE t.board_uid <> ? AND t.%s LIKE ?`, column, table, column)
		if err := collectPhotoPaths(tx, withPrefix(query), boardUid, used); err != nil {
			return err
		}
	}
	if err := collectPhotoPaths(tx, withPrefix(`SELECT t.board_uid, m.cover FROM {p}post t
		JOIN (SELECT DISTINCT user_uid FROM {p}image WHERE board_uid = ?) u ON u.user_uid = t.user_uid
		JOIN {p}post_meta m ON m.post_uid = t.uid
		WHERE t.board_uid <> ? AND m.cover LIKE ?`), boardUid, used); err != nil {
		return err
	}
	if len(used) == 0 {
		return nil
	}
	rows, err := tx.Query(withPrefix("SELECT uid, path FROM {p}image WHERE board_uid = ?"), boardUid)
	if err != nil {
		return err
	}
	defer rows.Close()
	moves := make(map[uint]uint)
	for rows.Next() {
		var uid uint
		var path string
		if err := rows.Scan(&uid, &path); err != nil {
			return err
		}
		if target, ok := used[path]; ok {
			moves[uid] = target
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_ = rows.Close()
	for uid, target := range moves {
		if _, err := tx.Exec(withPrefix("UPDATE {p}image SET board_uid = ? WHERE uid = ?"), target, uid); err != nil {
			return err
		}
	}
	return nil
}

func collectPhotoPaths(tx *sql.Tx, query string, boardUid uint, used map[string]uint) error {
	rows, err := tx.Query(query, boardUid, boardUid, "%/upload/images/%")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var target uint
		var text string
		if err := rows.Scan(&target, &text); err != nil {
			return err
		}
		for _, path := range bodyPhotoPath.FindAllString(text, -1) {
			used[path] = target
		}
	}
	return rows.Err()
}
