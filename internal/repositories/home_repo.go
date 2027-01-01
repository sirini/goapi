package repositories

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// HomeBatchEnricher는 홈 피드 목록의 N+1 쿼리를 배치 IN 조회로 묶어 성능을 높인다.
type HomeBatchEnricher interface {
	GetBoardBasicSettingsBatch(boardUids []uint) (map[uint]models.BoardBasicSettingResult, error)
	GetCategoriesBatch(categoryUids []uint) (map[uint]models.Pair, error)
	GetCoverImagesBatch(postUids []uint) (map[uint]string, error)
	GetCommentCountsBatch(postUids []uint) (map[uint]uint, error)
	GetWritersBatch(userUids []uint) (map[uint]models.BoardWriter, error)
}

type HomeRepository interface {
	AppendItem(rows *sql.Rows) ([]models.HomePostItem, error)
	FindLatestPostsByImageDescription(param models.HomePostParam) ([]models.HomePostItem, error)
	FindLatestPostsByTitleContent(param models.HomePostParam) ([]models.HomePostItem, bool, error)
	FindLatestPostsByUserUidCatUid(param models.HomePostParam) ([]models.HomePostItem, error)
	FindImportedPost(board string, oldId uint, slugKey string) (models.ImportedPostResult, bool)
	HasImportedPosts() bool
	FindLatestPostsByTag(param models.HomePostParam) ([]models.HomePostItem, error)
	GetBoardBasicSettings(boardUid uint) models.BoardBasicSettingResult
	GetBoardIDs() []string
	GetBoardLinks(stmt *sql.Stmt, groupUid uint) ([]models.HomeSidebarBoardResult, error)
	GetGroupBoardLinks() ([]models.HomeSidebarGroupResult, error)
	GetLatestPosts(param models.HomePostParam) ([]models.HomePostItem, error)
	GetSitemap(limit uint) (models.SitemapResult, error)
	InsertVisitorLog(userUid uint)
}

type NuboHomeRepository struct {
	db    *sql.DB
	board BoardRepository
}

// sql.DB, boardRepo 포인터 주입받기
func NewNuboHomeRepository(db *sql.DB, board BoardRepository) *NuboHomeRepository {
	return &NuboHomeRepository{
		db:    db,
		board: board,
	}
}

// 홈화면에 보여줄 게시글 레코드들을 패킹해서 반환
func (r *NuboHomeRepository) AppendItem(rows *sql.Rows) ([]models.HomePostItem, error) {
	items := make([]models.HomePostItem, 0)
	for rows.Next() {
		item := models.HomePostItem{}
		err := rows.Scan(&item.Uid, &item.BoardUid, &item.UserUid, &item.CategoryUid,
			&item.Title, &item.Content, &item.Submitted, &item.Modified, &item.Hit, &item.Status)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 열람자가 목록을 볼 수 있는 게시판으로 조회 범위를 제한한다.
// 본문·이미지 설명 검색은 본문 보기 자격까지 있어야 검색 결과로 내용을 추측할 수 없다.
func visibleBoardClause(param models.HomePostParam, alias string) string {
	condition := param.Viewer.Clause("level_list", "uid")
	if len(param.Keyword) > 0 && (param.Option == models.SEARCH_CONTENT || param.Option == models.SEARCH_IMAGE_DESC) {
		condition += " AND " + param.Viewer.Clause("level_view", "uid")
	}
	return fmt.Sprintf("AND %sboard_uid IN (SELECT uid FROM %s%s WHERE %s)",
		alias, configs.Env.Prefix, models.TABLE_BOARD, condition)
}

// 홈화면에서 게시글에 첨부된 이미지에 대한 AI 분석 내용으로 검색해서 가져오기
func (r *NuboHomeRepository) FindLatestPostsByImageDescription(param models.HomePostParam) ([]models.HomePostItem, error) {
	whereBoard := visibleBoardClause(param, "")
	if param.BoardUid > 0 {
		whereBoard += fmt.Sprintf(" AND board_uid = %d", param.BoardUid)
	}
	option := param.Option.String()
	keyword := "%" + param.Keyword + "%"
	query := fmt.Sprintf(`SELECT p.uid, p.board_uid, p.user_uid, p.category_uid, p.title, p.content, p.submitted, p.modified, p.hit, p.status 
												FROM %s%s p JOIN %s%s d ON p.uid = d.post_uid 
												WHERE p.uid < ? AND p.status = ? %s AND d.%s LIKE ? 
												GROUP BY p.uid ORDER BY p.uid DESC LIMIT ?`,
		configs.Env.Prefix, models.TABLE_POST, configs.Env.Prefix, models.TABLE_IMAGE_DESC, whereBoard, option)

	rows, err := r.db.Query(query, param.SinceUid, models.CONTENT_NORMAL, keyword, param.Bunch)
	if err != nil {
		return nil, err
	}

	defer rows.Close()
	return r.AppendItem(rows)
}

// 홈화면에서 게시글 제목 혹은 내용 일부를 검색해서 가져오기. 오래된 글에서 더 나올 수 있으면 true를 함께 돌려준다.
func (r *NuboHomeRepository) FindLatestPostsByTitleContent(param models.HomePostParam) ([]models.HomePostItem, bool, error) {
	column := "level_list"
	if param.Option.NeedsReading() {
		// 읽을 수 없는 본문을 검색 결과 유무로 추측하지 못하게 한다.
		column = "GREATEST(level_list, level_view)"
	}
	boards, err := visibleBoards(r.db, column, param.Viewer)
	if err != nil {
		return nil, false, err
	}
	uids := slices.Sorted(maps.Keys(boards))
	if param.BoardUid > 0 {
		uids = slices.DeleteFunc(uids, func(uid uint) bool { return uid != param.BoardUid })
	}
	if len(uids) < 1 || param.Bunch < 1 {
		return []models.HomePostItem{}, false, nil
	}
	search := searches.get(searchKey{db: r.db, boards: uidList(uids), option: param.Option, keyword: param.Keyword})
	found, more, ok, err := search.findBelow(param.SinceUid, param.Bunch)
	if err != nil {
		return nil, false, err
	}
	// 찾은 뒤에 지워지거나 옮겨졌을 수 있으므로 상태와 게시판을 다시 본다.
	condition, args := fmt.Sprintf("status = ? AND board_uid IN (%s)", uidList(uids)), []any{models.CONTENT_NORMAL}
	if ok {
		if len(found) == 0 {
			return []models.HomePostItem{}, more, nil
		}
		condition += fmt.Sprintf(" AND uid IN (%s)", uidList(found))
	} else {
		clause, textArgs := textCondition(param.Option, param.Keyword, false)
		condition += " AND uid < ? AND " + clause
		args = append(append(args, param.SinceUid), textArgs...)
	}
	rows, err := r.db.Query(fmt.Sprintf(`SELECT uid, board_uid, user_uid, category_uid, title, content, submitted, modified, hit, status
		FROM %s%s AS p WHERE %s ORDER BY uid DESC LIMIT ?`, configs.Env.Prefix, models.TABLE_POST, condition), append(args, param.Bunch)...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items, err := r.AppendItem(rows)
	return items, more, err
}

// 홈화면에서 사용자 고유 번호 혹은 게시글 카테고리 번호로 검색해서 가져오기
func (r *NuboHomeRepository) FindLatestPostsByUserUidCatUid(param models.HomePostParam) ([]models.HomePostItem, error) {
	whereBoard := visibleBoardClause(param, "")
	if param.BoardUid > 0 {
		whereBoard += fmt.Sprintf(" AND board_uid = %d", param.BoardUid)
	}
	uids := []uint{r.board.GetUidByTable(models.TABLE_USER, param.Keyword)}
	if param.Option == models.SEARCH_CATEGORY {
		if uids = r.board.FindCategoryUids(param.BoardUid, param.Keyword); len(uids) == 0 {
			return []models.HomePostItem{}, nil
		}
	}
	query := fmt.Sprintf(`SELECT uid, board_uid, user_uid, category_uid, title, content, submitted, modified, hit, status
												FROM %s%s WHERE uid < ? AND status = ? %s AND %s IN (%s)
												ORDER BY uid DESC LIMIT ?`,
		configs.Env.Prefix, models.TABLE_POST, whereBoard, param.Option.String(), uidList(uids))

	rows, err := r.db.Query(query, param.SinceUid, models.CONTENT_NORMAL, param.Bunch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return r.AppendItem(rows)
}

// 홈화면에서 태그 이름에 해당하는 최근 게시글들만 가져오기
func (r *NuboHomeRepository) FindLatestPostsByTag(param models.HomePostParam) ([]models.HomePostItem, error) {
	whereBoard := visibleBoardClause(param, "p.")
	if param.BoardUid > 0 {
		whereBoard += fmt.Sprintf(" AND p.board_uid = %d", param.BoardUid)
	}
	tagUidStr, tagCount := r.board.GetTagUids(param.Keyword)
	if tagUidStr == "" {
		return []models.HomePostItem{}, nil
	}
	query := fmt.Sprintf(`SELECT p.uid, p.board_uid, p.user_uid, p.category_uid, 
												p.title, p.content, p.submitted, p.modified, p.hit, p.status 
												FROM %s%s AS p JOIN %s%s AS ph ON p.uid = ph.post_uid 
												WHERE p.status = ? %s AND p.uid < ? AND ph.hashtag_uid IN (%s) 
												GROUP BY ph.post_uid HAVING (COUNT(ph.hashtag_uid) = ?) 
												ORDER BY p.uid DESC LIMIT ?`,
		configs.Env.Prefix, models.TABLE_POST, configs.Env.Prefix, models.TABLE_POST_HASHTAG, whereBoard, tagUidStr)

	rows, err := r.db.Query(query, models.CONTENT_NORMAL, param.SinceUid, tagCount, param.Bunch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return r.AppendItem(rows)
}

// 게시판 기본 설정값 가져오기
func (r *NuboHomeRepository) GetBoardBasicSettings(boardUid uint) models.BoardBasicSettingResult {
	var useCategory uint
	settings := models.BoardBasicSettingResult{}

	query := fmt.Sprintf("SELECT id, type, use_category, level_view, point_view FROM %s%s WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_BOARD)

	r.db.QueryRow(query, boardUid).Scan(&settings.Id, &settings.Type, &useCategory, &settings.LevelView, &settings.PointView)
	settings.UseCategory = useCategory > 0
	return settings
}

// 전체 게시판들의 ID만 가져오기
func (r *NuboHomeRepository) GetBoardIDs() []string {
	var items []string
	query := fmt.Sprintf("SELECT id FROM %s%s", configs.Env.Prefix, models.TABLE_BOARD)

	rows, err := r.db.Query(query)
	if err != nil {
		return nil
	}
	defer rows.Close()

	for rows.Next() {
		var id string
		rows.Scan(&id)
		items = append(items, id)
	}
	if err := rows.Err(); err != nil {
		return items
	}
	return items
}

// 홈화면에서 게시판 목록들 가져오기
func (r *NuboHomeRepository) GetBoardLinks(stmt *sql.Stmt, groupUid uint) ([]models.HomeSidebarBoardResult, error) {
	items := make([]models.HomeSidebarBoardResult, 0)
	rows, err := stmt.Query(groupUid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		board := models.HomeSidebarBoardResult{}
		if err := rows.Scan(&board.Id, &board.Type, &board.Name, &board.Info); err != nil {
			return nil, err
		}
		items = append(items, board)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 홈화면 사이드바에 사용할 그룹 및 하위 게시판 목록들 가져오기. 모두에게 같은 목록이므로 회원 그룹에만 연 게시판은 뺀다.
func (r *NuboHomeRepository) GetGroupBoardLinks() ([]models.HomeSidebarGroupResult, error) {
	items := make([]models.HomeSidebarGroupResult, 0)
	query := fmt.Sprintf("SELECT uid, id FROM %s%s", configs.Env.Prefix, models.TABLE_GROUP)

	rows, err := r.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// 게시판 링크들을 가져오는 쿼리문 준비
	query = fmt.Sprintf("SELECT id, type, name, info FROM %s%s WHERE group_uid = ? AND level_list <> %d",
		configs.Env.Prefix, models.TABLE_BOARD, models.GROUP_ONLY_LEVEL)
	stmtBoard, err := r.db.Prepare(query)
	if err != nil {
		return nil, err
	}
	defer stmtBoard.Close()

	for rows.Next() {
		var groupUid uint
		var groupId string
		if err := rows.Scan(&groupUid, &groupId); err != nil {
			return nil, err
		}
		boards, err := r.GetBoardLinks(stmtBoard, groupUid)
		if err != nil {
			return nil, err
		}

		group := models.HomeSidebarGroupResult{}
		group.Group = groupId
		group.Boards = boards
		items = append(items, group)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 홈화면 최근 게시글들 가져오기
func (r *NuboHomeRepository) GetLatestPosts(param models.HomePostParam) ([]models.HomePostItem, error) {
	return rememberList(r.db, "latest", []any{param.Viewer.Key(), param.BoardUid, param.SinceUid, param.Bunch}, func() ([]models.HomePostItem, error) {
		return r.latestPosts(param, "")
	}, models.TABLE_POST, models.TABLE_POST_HIT, models.TABLE_BOARD)
}

func (r *NuboHomeRepository) latestPosts(param models.HomePostParam, title string) ([]models.HomePostItem, error) {
	boards, err := visibleBoards(r.db, "level_list", param.Viewer)
	if err != nil {
		return nil, err
	}
	if param.BoardUid > 0 {
		board, ok := boards[param.BoardUid]
		if !ok {
			return []models.HomePostItem{}, nil
		}
		boards = map[uint]models.BoardBasicConfig{param.BoardUid: board}
	}
	if len(boards) < 1 {
		return []models.HomePostItem{}, nil
	}
	picked, args := latestPostUidsQuery(boards, param.SinceUid, param.Bunch, title)
	query := fmt.Sprintf(`SELECT p.uid, p.board_uid, p.user_uid, p.category_uid,
												p.title, p.content, p.submitted, p.modified, p.hit, p.status
												FROM (%s) AS picked JOIN %s%s AS p ON p.uid = picked.uid
												ORDER BY p.uid DESC`,
		picked, configs.Env.Prefix, models.TABLE_POST)

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return r.AppendItem(rows)
}

// 로그인하지 않은 방문자가 본문까지 볼 수 있는 게시판과 글만 최근 순으로 가져오기
func (r *NuboHomeRepository) GetSitemap(limit uint) (models.SitemapResult, error) {
	result := models.SitemapResult{Boards: []models.SitemapBoard{}, Posts: []models.SitemapPost{}, Items: []models.SitemapItem{}, Pages: []models.SitemapItem{}}
	public := "b.level_list = 0 AND b.level_view = 0 AND b.point_view >= 0"

	rows, err := r.db.Query(fmt.Sprintf(`SELECT b.uid, b.id, b.name, b.info FROM %s%s b WHERE %s ORDER BY b.uid`,
		configs.Env.Prefix, models.TABLE_BOARD, public))
	if err != nil {
		return result, err
	}
	defer rows.Close()
	boardUids := []uint{}
	for rows.Next() {
		var boardUid uint
		board := models.SitemapBoard{}
		if err := rows.Scan(&boardUid, &board.Id, &board.Name, &board.Info); err != nil {
			return result, err
		}
		boardUids = append(boardUids, boardUid)
		result.Boards = append(result.Boards, board)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}

	// 게시판부터 읽으면 모든 글을 모아 정렬하므로, 글을 새것부터 읽다가 정한 수에서 멈추게 순서를 정해 준다.
	posts, err := r.db.Query(fmt.Sprintf(`SELECT STRAIGHT_JOIN b.id, p.uid, p.title, GREATEST(p.submitted, p.modified)
		FROM %s%s p FORCE INDEX (PRIMARY) JOIN %s%s b ON b.uid = p.board_uid
		WHERE p.status IN (?, ?) AND %s ORDER BY p.uid DESC LIMIT ?`,
		configs.Env.Prefix, models.TABLE_POST, configs.Env.Prefix, models.TABLE_BOARD, public),
		models.CONTENT_NORMAL, models.CONTENT_NOTICE, limit)
	if err != nil {
		return result, err
	}
	defer posts.Close()
	changed := map[string]uint64{}
	for posts.Next() {
		post := models.SitemapPost{}
		if err := posts.Scan(&post.BoardId, &post.Uid, &post.Title, &post.Modified); err != nil {
			return result, err
		}
		changed[post.BoardId] = max(changed[post.BoardId], post.Modified)
		result.Posts = append(result.Posts, post)
	}
	if err := posts.Err(); err != nil {
		return result, err
	}

	// 게시판이 바뀐 때는 위에서 읽은 글로 정한다. 새 글이 뜸해 거기 없는 게시판만 마지막 글을 따로 본다.
	for i := range result.Boards {
		board := &result.Boards[i]
		if board.Modified = changed[board.Id]; board.Modified > 0 || uint(len(result.Posts)) < limit {
			continue
		}
		err := r.db.QueryRow(fmt.Sprintf(`SELECT GREATEST(submitted, modified) FROM %s%s
			WHERE board_uid = ? AND status IN (?, ?) ORDER BY uid DESC LIMIT 1`, configs.Env.Prefix, models.TABLE_POST),
			boardUids[i], models.CONTENT_NORMAL, models.CONTENT_NOTICE).Scan(&board.Modified)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
	}

	items, err := r.db.Query(fmt.Sprintf(`SELECT slug, name, GREATEST(created, modified) FROM %s%s
		WHERE status = ? ORDER BY uid DESC LIMIT ?`, configs.Env.Prefix, models.TABLE_ITEM), models.ITEM_ACTIVE, limit)
	if err != nil {
		return result, err
	}
	defer items.Close()
	for items.Next() {
		item := models.SitemapItem{}
		if err := items.Scan(&item.Slug, &item.Name, &item.Modified); err != nil {
			return result, err
		}
		result.Items = append(result.Items, item)
	}
	if err := items.Err(); err != nil {
		return result, err
	}
	pages, err := (&NuboSiteRepository{db: r.db}).FindPages()
	for _, page := range pages {
		if !page.Hidden {
			result.Pages = append(result.Pages, models.SitemapItem{Slug: page.Slug, Name: page.Title, Modified: page.Modified})
		}
	}
	return result, err
}

// 방문자 기록하기
func (r *NuboHomeRepository) InsertVisitorLog(userUid uint) {
	query := fmt.Sprintf("INSERT INTO %s%s (user_uid, timestamp) VALUES (?, ?)",
		configs.Env.Prefix, models.TABLE_USER_ACCESS)

	r.db.Exec(query, userUid, time.Now().UnixMilli())
}

func uniqueUintArgs(values []uint) (string, []any) {
	seen := make(map[uint]struct{}, len(values))
	args := make([]any, 0, len(values))
	for _, v := range values {
		if v < 1 {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		args = append(args, v)
	}
	if len(args) == 0 {
		return "", nil
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(args)), ","), args
}

func (r *NuboHomeRepository) GetBoardBasicSettingsBatch(boardUids []uint) (map[uint]models.BoardBasicSettingResult, error) {
	return rememberList(r.db, "boards", []any{boardUids}, func() (map[uint]models.BoardBasicSettingResult, error) {
		return r.loadBoardBasicSettingsBatch(boardUids)
	}, models.TABLE_BOARD)
}

func (r *NuboHomeRepository) loadBoardBasicSettingsBatch(boardUids []uint) (map[uint]models.BoardBasicSettingResult, error) {
	result := make(map[uint]models.BoardBasicSettingResult)
	placeholders, args := uniqueUintArgs(boardUids)
	if len(args) == 0 {
		return result, nil
	}
	query := fmt.Sprintf("SELECT uid, id, type, use_category, level_view, point_view FROM %s%s WHERE uid IN (%s)",
		configs.Env.Prefix, models.TABLE_BOARD, placeholders)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var uid, useCategory uint
		var s models.BoardBasicSettingResult
		if err := rows.Scan(&uid, &s.Id, &s.Type, &useCategory, &s.LevelView, &s.PointView); err != nil {
			return result, err
		}
		s.UseCategory = useCategory > 0
		result[uid] = s
	}
	return result, rows.Err()
}

func (r *NuboHomeRepository) GetCategoriesBatch(categoryUids []uint) (map[uint]models.Pair, error) {
	return rememberList(r.db, "categories", []any{categoryUids}, func() (map[uint]models.Pair, error) {
		return r.loadCategoriesBatch(categoryUids)
	}, models.TABLE_BOARD_CAT)
}

func (r *NuboHomeRepository) loadCategoriesBatch(categoryUids []uint) (map[uint]models.Pair, error) {
	result := make(map[uint]models.Pair)
	placeholders, args := uniqueUintArgs(categoryUids)
	if len(args) == 0 {
		return result, nil
	}
	query := fmt.Sprintf("SELECT uid, name FROM %s%s WHERE uid IN (%s)",
		configs.Env.Prefix, models.TABLE_BOARD_CAT, placeholders)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var cat models.Pair
		if err := rows.Scan(&cat.Uid, &cat.Name); err != nil {
			return result, err
		}
		result[cat.Uid] = cat
	}
	return result, rows.Err()
}

func (r *NuboHomeRepository) GetCoverImagesBatch(postUids []uint) (map[uint]string, error) {
	return rememberList(r.db, "covers", []any{postUids}, func() (map[uint]string, error) {
		return r.loadCoverImagesBatch(postUids)
	}, models.TABLE_FILE_THUMB, models.TABLE_POST_META)
}

func (r *NuboHomeRepository) loadCoverImagesBatch(postUids []uint) (map[uint]string, error) {
	result := make(map[uint]string)
	placeholders, args := uniqueUintArgs(postUids)
	if len(args) == 0 {
		return result, nil
	}
	// 글쓴이가 정한 표지를 먼저 읽고, 없는 글은 첫 첨부 사진을 쓴다.
	query := withPrefix(`(SELECT post_uid, cover, 0 AS source, 0 AS uid FROM {p}post_meta WHERE cover <> '' AND post_uid IN (` + placeholders + `))
		UNION ALL (SELECT post_uid, path, 1, uid FROM {p}file_thumbnail WHERE post_uid IN (` + placeholders + `)) ORDER BY source, uid`)
	rows, err := r.db.Query(query, append(args, args...)...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var postUid, source, uid uint
		var path string
		if err := rows.Scan(&postUid, &path, &source, &uid); err != nil {
			return result, err
		}
		if _, exists := result[postUid]; !exists {
			result[postUid] = path
		}
	}
	return result, rows.Err()
}

func (r *NuboHomeRepository) GetCommentCountsBatch(postUids []uint) (map[uint]uint, error) {
	return rememberList(r.db, "comments", []any{postUids}, func() (map[uint]uint, error) {
		return r.loadCommentCountsBatch(postUids)
	}, models.TABLE_COMMENT)
}

func (r *NuboHomeRepository) loadCommentCountsBatch(postUids []uint) (map[uint]uint, error) {
	result := make(map[uint]uint)
	placeholders, args := uniqueUintArgs(postUids)
	if len(args) == 0 {
		return result, nil
	}
	args = append(args, models.CONTENT_REMOVED)
	query := fmt.Sprintf("SELECT post_uid, COUNT(*) FROM %s%s WHERE post_uid IN (%s) AND status != ? GROUP BY post_uid",
		configs.Env.Prefix, models.TABLE_COMMENT, placeholders)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var postUid, count uint
		if err := rows.Scan(&postUid, &count); err != nil {
			return result, err
		}
		result[postUid] = count
	}
	return result, rows.Err()
}

func (r *NuboHomeRepository) GetWritersBatch(userUids []uint) (map[uint]models.BoardWriter, error) {
	return rememberList(r.db, "writers", []any{userUids}, func() (map[uint]models.BoardWriter, error) {
		return r.loadWritersBatch(userUids)
	}, models.TABLE_USER)
}

func (r *NuboHomeRepository) loadWritersBatch(userUids []uint) (map[uint]models.BoardWriter, error) {
	result := make(map[uint]models.BoardWriter)
	placeholders, args := uniqueUintArgs(userUids)
	if len(args) == 0 {
		return result, nil
	}
	query := fmt.Sprintf("SELECT uid, name, profile, signature FROM %s%s WHERE uid IN (%s)",
		configs.Env.Prefix, models.TABLE_USER, placeholders)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var w models.BoardWriter
		if err := rows.Scan(&w.UserUid, &w.Name, &w.Profile, &w.Signature); err != nil {
			return result, err
		}
		result[w.UserUid] = w
	}
	return result, rows.Err()
}

// HasImportedPosts는 다른 프로그램에서 옮겨 온 사이트인지 알려 준다.
func (r *NuboHomeRepository) HasImportedPosts() bool {
	var found bool
	// 읽지 못했으면 옮겨 온 사이트로 보고 평소처럼 찾는다.
	return r.db.QueryRow(withPrefix("SELECT EXISTS(SELECT 1 FROM {p}imported_post)")).Scan(&found) != nil || found
}

// 옮겨 오기 전의 주소로 지금 글을 찾는다. 번호가 없으면 제목으로 된 주소를, 둘 다 없으면 게시판을 찾는다.
// 라이믹스와 워드프레스의 글 번호는 사이트 전체에서 하나뿐이라 게시판 이름 없이 저장했다.
func (r *NuboHomeRepository) FindImportedPost(board string, oldId uint, slugKey string) (models.ImportedPostResult, bool) {
	result := models.ImportedPostResult{}
	column, value := "i.old_id", any(oldId)
	if oldId < 1 {
		if slugKey == "" {
			// 라이믹스에서 옮긴 사이트만 해당한다. NUBO에서 쓸 수 없는 글자는 밑줄로 바꾸어 두었다.
			err := r.db.QueryRow(withPrefix("SELECT id FROM {p}board WHERE id = ? AND EXISTS(SELECT 1 FROM {p}imported_post WHERE board = '')"),
				utils.ImportedBoardID(board)).Scan(&result.BoardId)
			return result, err == nil && board != ""
		}
		column, value = "i.slug_key", slugKey
	}
	if board == models.ImportedCategory {
		err := r.db.QueryRow(withPrefix("SELECT b.id, c.uid FROM {p}imported_post i JOIN {p}board_category c ON c.uid = i.post_uid JOIN {p}board b ON b.uid = c.board_uid WHERE i.board = ? AND "+column+" = ? LIMIT 1"),
			board, value).Scan(&result.BoardId, &result.CategoryUid)
		return result, err == nil
	}
	if board != models.ImportedPage {
		err := r.db.QueryRow(withPrefix("SELECT b.id, p.uid FROM {p}imported_post i JOIN {p}post p ON p.uid = i.post_uid JOIN {p}board b ON b.uid = p.board_uid WHERE i.board IN (?, '') AND "+column+" = ? AND p.status <> ? LIMIT 1"),
			board, value, models.CONTENT_REMOVED).Scan(&result.BoardId, &result.PostUid)
		if err == nil || oldId > 0 {
			return result, err == nil
		}
	}
	// 워드프레스는 글과 페이지의 주소 모양이 같다. 하위 페이지(/회사/연혁)는 앞부분이 게시판 이름으로 들어온다.
	err := r.db.QueryRow(withPrefix("SELECT s.slug FROM {p}imported_post i JOIN {p}site_page s ON s.uid = i.post_uid WHERE i.board = ? AND "+column+" = ? AND s.hidden = 0 LIMIT 1"),
		models.ImportedPage, value).Scan(&result.Page)
	return result, err == nil
}
