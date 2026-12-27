package repositories

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

// 글 하나 또는 댓글 하나의 리액션 집계와 내 선택
type reactionSummary struct {
	counts models.ReactionCountsDTO
	like   uint
	liked  bool
	mine   *models.Reaction
}

// 여러 글(댓글)의 리액션을 종류별로 묶어 한 번에 센다. 기록이 없는 대상은 결과에 없고, 이때 빈 값을 쓰면 된다.
// 종류가 스무 가지라 대상마다 하위 질의로 세면 질의를 해석하는 비용만으로도 본문 조회보다 느려진다.
func loadReactionSummaries(db *sql.DB, table models.Table, targetCol string, uids []uint, userUid uint) (map[uint]reactionSummary, error) {
	summaries := make(map[uint]reactionSummary, len(uids))
	if len(uids) == 0 {
		return summaries, nil
	}
	args := make([]any, 0, len(uids)+1)
	args = append(args, userUid)
	for _, uid := range uids {
		args = append(args, uid)
	}
	rows, err := db.Query(fmt.Sprintf(`SELECT %s, reaction_type, liked, COUNT(*), SUM(user_uid = ?)
		FROM %s%s WHERE %s IN (?%s) GROUP BY %s, reaction_type, liked`,
		targetCol, configs.Env.Prefix, table, targetCol, strings.Repeat(",?", len(uids)-1), targetCol), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var target, count, own uint
		var code uint8
		var liked bool
		if err := rows.Scan(&target, &code, &liked, &count, &own); err != nil {
			return nil, err
		}
		summary := summaries[target]
		if liked {
			summary.like += count
		}
		reaction := models.ReactionType(code)
		summary.counts.Add(reaction, count)
		if own > 0 && userUid > 0 {
			summary.liked = liked
			summary.mine = userReactionPointer(code)
		}
		summaries[target] = summary
	}
	return summaries, rows.Err()
}

// 글 목록에 리액션을 채운다.
func attachPostReactions(db *sql.DB, items []models.BoardListItem, userUid uint) error {
	uids := make([]uint, len(items))
	for i := range items {
		uids[i] = items[i].Uid
	}
	summaries, err := loadReactionSummaries(db, models.TABLE_POST_LIKE, "post_uid", uids, userUid)
	if err != nil {
		return err
	}
	for i := range items {
		summary := summaries[items[i].Uid]
		items[i].Like, items[i].Liked = summary.like, summary.liked
		items[i].Reactions, items[i].MyReaction = summary.counts, summary.mine
	}
	return nil
}

// 대상 SQL 묶음(예: post_uid IN (...))에 쓰는 종류별 집계 SUM 목록을 만든다.
func reactionSumColumns(table models.Table, targetCol string) string {
	fragments := make([]string, 0, len(models.ReactionCodeList))
	for _, code := range models.ReactionCodeList {
		fragments = append(fragments, fmt.Sprintf("SUM(%s = %d)", targetCol, code))
	}
	return strings.Join(fragments, ", ")
}
