package repositories

import (
	"database/sql"
	"strings"

	"github.com/sirini/goapi/pkg/models"
)

// 글 하나의 표지를 고르는 식. 글쓴이가 정한 것이 먼저이고 없으면 첫 첨부 사진이다. post는 글 번호를 가리키는 열이다.
func coverOf(post string) string {
	return withPrefix(`COALESCE((SELECT NULLIF(cover, '') FROM {p}post_meta WHERE post_uid = ` + post + `),
		(SELECT path FROM {p}file_thumbnail WHERE post_uid = ` + post + ` ORDER BY uid LIMIT 1), '')`)
}

func summaryOf(post string) string {
	return withPrefix(`COALESCE((SELECT summary FROM {p}post_meta WHERE post_uid = ` + post + `), '')`)
}

func savePostMetaTx(tx *sql.Tx, postUid uint, meta *models.PostMeta) error {
	if meta == nil {
		return nil
	}
	query, args := "DELETE FROM {p}post_meta WHERE post_uid = ?", []any{postUid}
	if meta.Summary != "" || meta.Cover != "" {
		query = `INSERT INTO {p}post_meta (post_uid, summary, cover) VALUES (?, ?, ?)
			ON DUPLICATE KEY UPDATE summary = VALUES(summary), cover = VALUES(cover)`
		args = append(args, meta.Summary, meta.Cover)
	}
	_, err := tx.ExecContext(models.OnlyPost(postUid), withPrefix(query), args...)
	return err
}

// 태그가 많이 겹치는 순서로, 같으면 최근 글부터 준다. 비밀글과 지운 글은 넣지 않는다.
// 아주 많이 쓰인 태그가 있어도 느려지지 않게 태그마다 최근 글 몇 백 개 안에서만 찾는다.
func (r *NuboBoardViewRepository) FindSimilarPosts(boardUid uint, postUid uint, tagUids []uint, limit uint) ([]models.SimilarPost, error) {
	if len(tagUids) < 1 || limit < 1 {
		return nil, nil
	}
	return rememberList(r.db, "similar", []any{boardUid, postUid, tagUids, limit}, func() ([]models.SimilarPost, error) {
		parts, args := make([]string, 0, len(tagUids)), make([]any, 0, len(tagUids)*3+6)
		for _, uid := range tagUids {
			parts = append(parts, "(SELECT post_uid FROM {p}post_hashtag WHERE hashtag_uid = ? AND board_uid = ? AND post_uid <> ? ORDER BY post_uid DESC LIMIT 300)")
			args = append(args, uid, boardUid, postUid)
		}
		args = append(args, boardUid, models.CONTENT_NORMAL, models.CONTENT_NOTICE, limit)
		rows, err := r.db.Query(withPrefix(`SELECT p.uid, p.title, `+coverOf("p.uid")+`, p.submitted
			FROM (SELECT post_uid, COUNT(*) AS shared FROM (`+strings.Join(parts, " UNION ALL ")+`) t GROUP BY post_uid) s
			JOIN {p}post p ON p.uid = s.post_uid
			WHERE p.board_uid = ? AND p.status IN (?, ?) ORDER BY s.shared DESC, p.uid DESC LIMIT ?`), args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		posts := make([]models.SimilarPost, 0, limit)
		for rows.Next() {
			post := models.SimilarPost{}
			if err := rows.Scan(&post.Uid, &post.Title, &post.Cover, &post.Submitted); err != nil {
				return nil, err
			}
			posts = append(posts, post)
		}
		return posts, rows.Err()
	}, models.TABLE_POST, models.TABLE_POST_HASHTAG, models.TABLE_POST_META, models.TABLE_FILE_THUMB)
}
