package repositories

import (
	"database/sql"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

// 게시글이 많아도 속도가 일정하도록, 본문을 읽지 않고 색인(idx_post_board_list)만으로 글을 고르는 도우미 모음.

// 목록 색인을 쓰라는 힌트. 색인이 아직 없는 DB나 MariaDB에서는 오류 없이 무시된다.
// 힌트가 없으면 글이 많은 게시판에서 MySQL이 본문까지 읽는 색인을 고를 때가 있다.
func boardListHint(alias string) string {
	return fmt.Sprintf("/*+ INDEX(%s idx_post_board_list) */", alias)
}

// 다른 프로세스가 글 상태를 바꿔도 이 시간이 지나면 처음부터 다시 센다.
const postCountLifetime = 5 * time.Minute

type postCountKey struct {
	db       *sql.DB
	boardUid uint
}

// 게시판별 글 수. 새 글은 upTo 이후만 더 세고, 글이 지워지거나 상태·게시판이 바뀌면 버린다.
type postCount struct {
	mu     sync.Mutex
	upTo   uint
	total  uint
	loaded time.Time
	// 마지막으로 셌을 때의 글 테이블 상태. 그 뒤로 쓰기가 없었으면 새 글을 찾지 않아도 된다.
	version uint64
}

type postCounter struct {
	mu     sync.Mutex
	boards map[postCountKey]*postCount
}

var postCounts = &postCounter{boards: make(map[postCountKey]*postCount)}

func (c *postCounter) entry(db *sql.DB, boardUid uint) *postCount {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := postCountKey{db, boardUid}
	if c.boards[key] == nil {
		c.boards[key] = &postCount{}
	}
	return c.boards[key]
}

// 세고 있던 값을 새 항목으로 바꾸므로, 상태가 바뀌기 전에 시작한 집계가 나중에 저장되지 않는다.
func (c *postCounter) reset(db *sql.DB) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key := range c.boards {
		if key.db == db {
			delete(c.boards, key)
		}
	}
}

// 이미 있던 글의 내용, 상태, 게시판이 바뀌었을 때 부른다. 새 글은 알아서 더해진다.
func postsChanged(db *sql.DB) {
	postCounts.reset(db)
	searches.reset(db)
}

// 목록에 보이는 글(일반 글과 비밀글)의 개수
func (c *postCounter) get(db *sql.DB, boardUid uint) uint {
	entry := c.entry(db, boardUid)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if time.Since(entry.loaded) > postCountLifetime {
		entry.upTo, entry.total = 0, 0
	}
	version, tracked := models.TablesVersion(db, models.TABLE_POST)
	if tracked && entry.upTo > 0 && entry.version == version {
		return entry.total
	}
	var added, last uint
	query := fmt.Sprintf(`SELECT %s COUNT(*), COALESCE(MAX(uid), 0) FROM %s%s AS p
		WHERE board_uid = ? AND uid > ? AND status IN (?, ?)`, boardListHint("p"), configs.Env.Prefix, models.TABLE_POST)
	if err := db.QueryRow(query, boardUid, entry.upTo, models.CONTENT_NORMAL, models.CONTENT_SECRET).Scan(&added, &last); err != nil {
		return entry.total
	}
	if entry.upTo == 0 {
		entry.loaded = time.Now()
	}
	entry.total += added
	entry.upTo = max(entry.upTo, last)
	entry.version = version
	return entry.total
}

// 열람자가 목록(level_list) 또는 본문(level_view)을 볼 수 있는 게시판. column은 코드에 적힌 열 이름만 받는다.
func visibleBoards(db *sql.DB, column string, viewer models.ContentViewer) (map[uint]models.BoardBasicConfig, error) {
	var err error
	boards := changes.Setting(fmt.Sprintf("boards:%s:%s", column, viewer.Key()), func() (map[uint]models.BoardBasicConfig, bool) {
		var loaded map[uint]models.BoardBasicConfig
		loaded, err = loadVisibleBoards(db, column, viewer)
		return loaded, err == nil
	})
	return maps.Clone(boards), err
}

func loadVisibleBoards(db *sql.DB, column string, viewer models.ContentViewer) (map[uint]models.BoardBasicConfig, error) {
	rows, err := db.Query(fmt.Sprintf("SELECT uid, id, type, name FROM %s%s WHERE %s",
		configs.Env.Prefix, models.TABLE_BOARD, viewer.Clause(column, "uid")))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	boards := make(map[uint]models.BoardBasicConfig)
	for rows.Next() {
		var uid uint
		board := models.BoardBasicConfig{}
		if err := rows.Scan(&uid, &board.Id, &board.Type, &board.Name); err != nil {
			return nil, err
		}
		boards[uid] = board
	}
	return boards, rows.Err()
}

// 게시판마다 최신 글 번호를 limit개씩만 뽑아 합치는 하위 질의. 전체 글을 정렬하지 않는다.
// title이 있으면 제목에 그 말이 든 글만 고른다.
func latestPostUidsQuery(boards map[uint]models.BoardBasicConfig, sinceUid uint, limit uint, title string) (string, []any) {
	hint, condition := boardListHint("p"), ""
	if title != "" {
		hint, condition = searchHint("p", models.SEARCH_TITLE), "AND title LIKE ?"
	}
	parts := make([]string, 0, len(boards))
	args := make([]any, 0, len(boards)*4+1)
	for boardUid := range boards {
		parts = append(parts, fmt.Sprintf(`(SELECT %s uid FROM %s%s AS p WHERE board_uid = ? AND status = ? AND uid < ? %s
			ORDER BY uid DESC LIMIT ?)`, hint, configs.Env.Prefix, models.TABLE_POST, condition))
		args = append(args, boardUid, models.CONTENT_NORMAL, sinceUid)
		if title != "" {
			args = append(args, "%"+title+"%")
		}
		args = append(args, limit)
	}
	return strings.Join(parts, " UNION ALL ") + " ORDER BY uid DESC LIMIT ?", append(args, limit)
}

// 게시판 번호를 IN 조건에 넣을 자리표시자와 값으로 바꾼다.
func boardUidArgs(boards map[uint]models.BoardBasicConfig) (string, []any) {
	uids := make([]uint, 0, len(boards))
	for uid := range boards {
		uids = append(uids, uid)
	}
	return uniqueUintArgs(uids)
}
