package repositories

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// 조회·추천·댓글이 많은 순으로 늘어놓은 글 번호. 큰 게시판에서는 세는 데 시간이 걸리므로 한 번 세어 두고 함께 쓴다.
// 앞의 maxRankedPosts개만 순서를 매기고, 나머지와 아직 0인 글은 그 뒤에 최신순으로 잇는다.
const maxRankedPosts = 10_000

var (
	// 이 시간이 지나면 가진 것을 먼저 주고 뒤에서 다시 센다.
	rankLifetime = time.Minute
	// 이보다 오래되면 기다려서 새로 센다.
	rankPatience = 10 * time.Minute
)

const maxRanks = 300

type rankKey struct {
	db          *sql.DB
	boardUid    uint
	categoryUid uint
	sort        models.BoardListSort
}

type postRank struct {
	mu         sync.Mutex
	uids       []uint
	loaded     time.Time
	refreshing bool
}

type postRanker struct {
	mu  sync.Mutex
	all map[rankKey]*postRank
}

var postRanks = &postRanker{all: make(map[rankKey]*postRank)}

func (r *postRanker) get(key rankKey) ([]uint, error) {
	r.mu.Lock()
	rank := r.all[key]
	if rank == nil {
		if len(r.all) >= maxRanks {
			clear(r.all)
		}
		rank = &postRank{}
		r.all[key] = rank
	}
	r.mu.Unlock()

	rank.mu.Lock()
	defer rank.mu.Unlock()
	age := time.Since(rank.loaded)
	if rank.loaded.IsZero() || age > rankPatience {
		uids, err := loadRank(key)
		if err != nil {
			return nil, err
		}
		rank.uids, rank.loaded = uids, time.Now()
	} else if age > rankLifetime && !rank.refreshing {
		rank.refreshing = true
		go func() {
			uids, err := loadRank(key)
			rank.mu.Lock()
			defer rank.mu.Unlock()
			rank.refreshing = false
			if err == nil {
				rank.uids, rank.loaded = uids, time.Now()
			}
		}()
	}
	return rank.uids, nil
}

func loadRank(key rankKey) ([]uint, error) {
	prefix := configs.Env.Prefix
	category, args := "", []any{key.boardUid, models.CONTENT_NORMAL, models.CONTENT_SECRET}
	if key.categoryUid > 0 {
		category, args = " AND p.category_uid = ?", append(args, key.categoryUid)
	}
	var query string
	switch key.sort {
	case models.BOARD_SORT_VIEWS:
		query = fmt.Sprintf(`SELECT p.uid FROM %s%s AS p WHERE p.board_uid = ? AND p.status IN (?, ?)%s AND p.hit > 0
			ORDER BY p.hit DESC, p.uid DESC LIMIT %d`, prefix, models.TABLE_POST, category, maxRankedPosts)
	case models.BOARD_SORT_LIKES, models.BOARD_SORT_COMMENTS:
		table, counted := models.TABLE_POST_LIKE, "x.liked = 1"
		if key.sort == models.BOARD_SORT_COMMENTS {
			table, counted = models.TABLE_COMMENT, fmt.Sprintf("x.status <> %d", models.CONTENT_REMOVED)
		}
		// 많은 것부터 추린 뒤에 글을 읽는다. 지운 글이 섞여 있을 수 있어 넉넉히 고른다. 분류는 글을 읽어야 알므로 추리지 않는다.
		top := ""
		if key.categoryUid == 0 {
			top = fmt.Sprintf(" ORDER BY total DESC, uid DESC LIMIT %d", 2*maxRankedPosts)
		}
		query = fmt.Sprintf(`SELECT p.uid FROM (
				SELECT x.post_uid AS uid, COUNT(*) AS total FROM %s%s AS x WHERE x.board_uid = ? AND %s GROUP BY x.post_uid%s
			) AS n JOIN %s%s AS p ON p.uid = n.uid
			WHERE p.board_uid = ? AND p.status IN (?, ?)%s ORDER BY n.total DESC, p.uid DESC LIMIT %d`,
			prefix, table, counted, top, prefix, models.TABLE_POST, category, maxRankedPosts)
		args = append([]any{key.boardUid}, args...)
	default:
		return nil, fmt.Errorf("unknown sort %q", key.sort)
	}
	rows, err := key.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	return scanUids(rows)
}

func scanUids(rows *sql.Rows) ([]uint, error) {
	defer rows.Close()
	uids := make([]uint, 0)
	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		uids = append(uids, uid)
	}
	return uids, rows.Err()
}

// 고른 순서로 늘어놓은 목록에서 한 쪽에 보일 글 번호
func (r *NuboBoardRepository) sortedPostUids(param models.BoardListParam, limit uint, offset uint) ([]uint, error) {
	ranked, err := postRanks.get(rankKey{db: r.db, boardUid: param.BoardUid, categoryUid: param.CategoryUid, sort: param.Sort})
	if err != nil {
		return nil, err
	}
	count := uint(len(ranked))
	first := min(offset, count)
	uids := slices.Clone(ranked[first:min(first+limit, count)])
	missing := limit - uint(len(uids))
	if missing == 0 {
		return uids, nil
	}
	conditions, args, ok := r.listConditions(param)
	if !ok {
		return uids, nil
	}
	if count > 0 {
		conditions += " AND p.uid NOT IN (" + uidList(ranked) + ")"
	}
	rows, err := r.db.Query(fmt.Sprintf("SELECT %s p.uid FROM %s%s AS p WHERE %s ORDER BY p.uid DESC LIMIT ? OFFSET ?",
		plainListHint(param), configs.Env.Prefix, models.TABLE_POST, conditions), append(args, missing, max(offset, count)-count)...)
	if err != nil {
		return nil, err
	}
	rest, err := scanUids(rows)
	return append(uids, rest...), err
}

// 분류를 고른 목록은 분류 색인을, 아니면 게시판 색인을 쓴다.
func plainListHint(param models.BoardListParam) string {
	if param.CategoryUid > 0 {
		return "/*+ INDEX(p idx_post_category_list) */"
	}
	return boardListHint("p")
}

// 글을 주어진 번호 순서대로 늘어놓는다.
func orderByUids(items []models.BoardListItem, uids []uint) {
	places := make(map[uint]int, len(uids))
	for i, uid := range uids {
		places[uid] = i
	}
	slices.SortStableFunc(items, func(a, b models.BoardListItem) int { return cmp.Compare(places[a.Uid], places[b.Uid]) })
}

// 이 글을 가운데 둔 앞뒤 글을 최신순으로 total개까지. 한쪽이 모자라면 다른 쪽을 더 준다. 공지는 넣지 않는다.
func (r *NuboBoardRepository) GetNearbyPosts(boardUid uint, postUid uint, total uint) ([]models.BoardListItem, error) {
	items, err := rememberList(r.db, "nearby", []any{boardUid, postUid, total}, func() ([]models.BoardListItem, error) {
		table := fmt.Sprintf("%s%s", configs.Env.Prefix, models.TABLE_POST)
		side := func(compare string, order string) ([]uint, error) {
			rows, err := r.db.Query(fmt.Sprintf(
				"SELECT %s uid FROM %s AS p WHERE board_uid = ? AND uid %s ? AND status IN (?, ?) ORDER BY uid %s LIMIT ?",
				boardListHint("p"), table, compare, order), boardUid, postUid, models.CONTENT_NORMAL, models.CONTENT_SECRET, total)
			if err != nil {
				return nil, err
			}
			return scanUids(rows)
		}
		newer, err := side(">", "ASC")
		if err != nil {
			return nil, err
		}
		older, err := side("<=", "DESC")
		if err != nil {
			return nil, err
		}
		above := min(uint(len(newer)), total/2)
		if below := uint(len(older)); above+below < total {
			above = min(uint(len(newer)), total-below)
		}
		uids := append(newer[:above], older[:min(uint(len(older)), total-above)]...)
		if len(uids) == 0 {
			return []models.BoardListItem{}, nil
		}
		return r.scanListItems(listItemsQuery(fmt.Sprintf("SELECT uid FROM %s WHERE uid IN (%s)", table, uidList(uids)), "p.uid DESC"),
			[]any{models.CONTENT_REMOVED})
	}, listTables...)
	return slices.Clone(items), err
}

// 사진이 있는지, 사진이 아닌 첨부 파일이 있는지 표시한다. 본문에 넣은 사진도 센다.
func markAttachments(db *sql.DB, items []models.BoardListItem) error {
	if len(items) == 0 {
		return nil
	}
	places, uids := make(map[uint]int, len(items)), make([]uint, len(items))
	for i := range items {
		places[items[i].Uid], uids[i] = i, items[i].Uid
		items[i].HasImage = items[i].Cover != "" || strings.Contains(items[i].Content, "<img ")
	}
	rows, err := db.Query(fmt.Sprintf("SELECT post_uid, name FROM %s%s WHERE post_uid IN (%s)", configs.Env.Prefix, models.TABLE_FILE, uidList(uids)))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var postUid uint
		var name string
		if err := rows.Scan(&postUid, &name); err != nil {
			return err
		}
		item := &items[places[postUid]]
		if utils.IsImage(name) {
			item.HasImage = true
		} else {
			item.HasFile = true
		}
	}
	return rows.Err()
}
