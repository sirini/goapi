package repositories

import (
	"database/sql"

	"github.com/sirini/goapi/pkg/models"
)

// 게시판을 가리지 않고 글과 댓글을 새것부터 읽는다. 열람자가 볼 수 없는 것은 빠진다.
type FeedRepository interface {
	FindComments(viewer models.ContentViewer, param models.FeedParam) (models.FeedList, error)
	FindPosts(viewer models.ContentViewer, param models.FeedParam) (models.FeedList, error)
}

type NuboFeedRepository struct{ db *sql.DB }

func NewNuboFeedRepository(db *sql.DB) *NuboFeedRepository { return &NuboFeedRepository{db: db} }

// 한 회원의 것만 볼 때와 전체를 볼 때 쓰는 조건. alias는 글쓴이와 번호가 든 표다.
func feedRange(alias string, viewer models.ContentViewer, param models.FeedParam) (string, []any) {
	where, args := "1 = 1", []any{}
	if param.WriterUid > 0 {
		where, args = where+" AND "+alias+".user_uid = ?", append(args, param.WriterUid)
	}
	if param.Before > 0 {
		where, args = where+" AND "+alias+".uid < ?", append(args, param.Before)
	}
	if viewer.UserUid > 0 {
		where += " AND NOT EXISTS (SELECT 1 FROM {p}user_black_list k WHERE (k.user_uid = ? AND k.black_uid = " + alias + ".user_uid) OR (k.user_uid = " + alias + ".user_uid AND k.black_uid = ?))"
		args = append(args, viewer.UserUid, viewer.UserUid)
	}
	return where, args
}

func feedHint(alias string, param models.FeedParam) string {
	if param.WriterUid > 0 {
		return "/*+ INDEX(" + alias + " user_uid) */"
	}
	return "/*+ INDEX(" + alias + " PRIMARY) */"
}

func (r *NuboFeedRepository) FindPosts(viewer models.ContentViewer, param models.FeedParam) (models.FeedList, error) {
	list := models.FeedList{Items: make([]models.FeedItem, 0)}
	boards, err := visibleBoards(r.db, "level_list", viewer.Level)
	if err != nil || len(boards) < 1 {
		return list, err
	}
	boardIn, boardArgs := boardUidArgs(boards)
	where, args := feedRange("p", viewer, param)
	args = append(append(args, boardArgs...), models.CONTENT_NORMAL, models.CONTENT_NOTICE, models.CONTENT_SECRET, viewer.UserUid, models.FeedPageSize+1)
	return r.read(list, boards, `SELECT f.uid, f.uid, f.board_uid, f.title, '', COALESCE((SELECT path FROM {p}file_thumbnail WHERE post_uid = f.uid ORDER BY uid LIMIT 1), ''),
			f.user_uid, COALESCE(u.name, ''), COALESCE(u.profile, ''), f.status, f.submitted,
			(SELECT COUNT(*) FROM {p}comment WHERE post_uid = f.uid AND status <> -1), (SELECT COUNT(*) FROM {p}post_like WHERE post_uid = f.uid AND liked = 1)
		FROM (SELECT `+feedHint("p", param)+` p.uid, p.board_uid, p.user_uid, p.title, p.status, p.submitted FROM {p}post p
			WHERE `+where+` AND p.board_uid IN (`+boardIn+`) AND (p.status IN (?, ?) OR (p.status = ? AND p.user_uid = ?))
			ORDER BY p.uid DESC LIMIT ?) f LEFT JOIN {p}user u ON u.uid = f.user_uid ORDER BY f.uid DESC`, args)
}

// 댓글은 그 댓글이 달린 글을 읽을 수 있는 열람자에게만 준다. 비밀 댓글은 쓴 회원 자신에게만 준다.
func (r *NuboFeedRepository) FindComments(viewer models.ContentViewer, param models.FeedParam) (models.FeedList, error) {
	list := models.FeedList{Items: make([]models.FeedItem, 0)}
	boards, err := visibleBoards(r.db, "GREATEST(level_list, level_view)", viewer.Level)
	if err != nil || len(boards) < 1 {
		return list, err
	}
	boardIn, boardArgs := boardUidArgs(boards)
	where, args := feedRange("c", viewer, param)
	args = append(args, models.CONTENT_NORMAL, models.CONTENT_SECRET, viewer.UserUid)
	args = append(append(args, boardArgs...), models.CONTENT_NORMAL, models.CONTENT_NOTICE, models.CONTENT_SECRET, viewer.UserUid, models.FeedPageSize+1)
	// STRAIGHT_JOIN으로 새 댓글부터 읽다가 한 쪽을 채우면 멈춘다.
	return r.read(list, boards, `SELECT f.uid, f.post_uid, f.board_uid, f.title, f.content, '', f.user_uid, COALESCE(u.name, ''), COALESCE(u.profile, ''), f.status, f.submitted,
			0, (SELECT COUNT(*) FROM {p}comment_like WHERE comment_uid = f.uid AND liked = 1)
		FROM (SELECT `+feedHint("c", param)+` c.uid, c.post_uid, p.board_uid, p.title, c.content, c.user_uid, c.status, c.submitted
			FROM {p}comment c STRAIGHT_JOIN {p}post p ON p.uid = c.post_uid
			WHERE `+where+` AND (c.status = ? OR (c.status = ? AND c.user_uid = ?)) AND p.board_uid IN (`+boardIn+`)
				AND (p.status IN (?, ?) OR (p.status = ? AND p.user_uid = ?))
			ORDER BY c.uid DESC LIMIT ?) f LEFT JOIN {p}user u ON u.uid = f.user_uid ORDER BY f.uid DESC`, args)
}

func (r *NuboFeedRepository) read(list models.FeedList, boards map[uint]models.BoardBasicConfig, query string, args []any) (models.FeedList, error) {
	rows, err := r.db.Query(withPrefix(query), args...)
	if err != nil {
		return list, err
	}
	defer rows.Close()
	for rows.Next() {
		item, boardUid, status := models.FeedItem{}, uint(0), models.Status(0)
		if err := rows.Scan(&item.Uid, &item.PostUid, &boardUid, &item.Title, &item.Content, &item.Cover, &item.Writer.UserUid, &item.Writer.Name,
			&item.Writer.Profile, &status, &item.Submitted, &item.Comment, &item.Like); err != nil {
			return list, err
		}
		item.Board, item.Secret = boards[boardUid], status == models.CONTENT_SECRET
		list.Items = append(list.Items, item)
	}
	if list.HasNext = len(list.Items) > models.FeedPageSize; list.HasNext {
		list.Items = list.Items[:models.FeedPageSize]
	}
	return list, rows.Err()
}
