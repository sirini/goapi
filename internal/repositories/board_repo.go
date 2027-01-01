package repositories

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

type BoardRepository interface {
	CheckLikedPost(postUid uint, userUid uint) bool
	CheckLikedComment(commentUid uint, userUid uint) bool
	GetBoardConfig(boardUid uint) models.BoardConfig
	GetBoardUidById(id string) uint
	GetBoardCategories(boardUid uint) []models.Pair
	GetCategoryByUid(categoryUid uint) models.Pair
	GetCoverImage(postUid uint) string
	GetCommentCount(postUid uint) uint
	GetLikeCount(postUid uint) uint
	GetCommentReactionCounts(commentUid uint) (models.ReactionCounts, error)
	GetCommentUserReaction(commentUid uint, userUid uint) models.ReactionType
	GetPostReactionCounts(postUid uint) (models.ReactionCounts, error)
	GetPostReactionSummaries(postUids []uint, userUid uint) (map[uint]models.ReactionState, error)
	GetPostUserReaction(postUid uint, userUid uint) models.ReactionType
	GetNoticePosts(boardUid uint, actionUserUid uint) ([]models.BoardListItem, error)
	GetMaxUid(table models.Table) uint
	GetNearbyPosts(boardUid uint, postUid uint, total uint) ([]models.BoardListItem, error)
	GetRecentTags(boardUid uint, viewer models.ContentViewer, limit uint) ([]models.BoardTag, error)
	GetStudio(param models.BoardStudioParam) (models.BoardStudioResult, error)
	GetTagUids(names string) (string, int)
	FindCategoryUids(boardUid uint, name string) []uint
	GetUidByTable(table models.Table, name string) uint
	GetWriterInfo(userUid uint) models.BoardWriter
	GetTotalCount(param models.BoardListParam) uint
	FindPosts(param models.BoardListParam) ([]models.BoardListItem, error)
	FindPostsSoFar(param models.BoardListParam) ([]models.BoardListItem, bool, error)
}

type NuboBoardRepository struct {
	db *sql.DB
}

// sql.DB 포인터 주입받기
func NewNuboBoardRepository(db *sql.DB) *NuboBoardRepository {
	return &NuboBoardRepository{db: db}
}

// 반복문 내에서 사용할 게시글에 좋아요 클릭 여부 확인하기
func (r *NuboBoardRepository) CheckLikedPostForLoop(stmt *sql.Stmt, postUid uint, userUid uint) bool {
	if userUid < 1 {
		return false
	}
	var liked uint8
	stmt.QueryRow(postUid, userUid, 1).Scan(&liked)
	return liked > 0
}

// 게시글에 좋아요를 클릭했었는지 확인하기
func (r *NuboBoardRepository) CheckLikedPost(postUid uint, userUid uint) bool {
	if userUid < 1 {
		return false
	}
	query := fmt.Sprintf("SELECT liked FROM %s%s WHERE post_uid = ? AND user_uid = ? AND liked = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_POST_LIKE)

	var liked uint8
	r.db.QueryRow(query, postUid, userUid, 1).Scan(&liked)
	return liked > 0
}

// 댓글에 좋아요를 클릭했었는지 확인하기
func (r *NuboBoardRepository) CheckLikedComment(commentUid uint, userUid uint) bool {
	if userUid < 1 {
		return false
	}
	query := fmt.Sprintf("SELECT liked FROM %s%s WHERE comment_uid = ? AND user_uid = ? AND liked = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_COMMENT_LIKE)

	var liked uint8
	r.db.QueryRow(query, commentUid, userUid, 1).Scan(&liked)
	return liked > 0
}

// 게시판 설정값 가져오기
func (r *NuboBoardRepository) GetBoardConfig(boardUid uint) models.BoardConfig {
	config := changes.Setting(fmt.Sprintf("board:%d", boardUid), func() (models.BoardConfig, bool) {
		return r.loadBoardConfig(boardUid)
	})
	config.Category = slices.Clone(config.Category)
	return config
}

func (r *NuboBoardRepository) loadBoardConfig(boardUid uint) (models.BoardConfig, bool) {
	config := models.BoardConfig{}
	query := fmt.Sprintf(`SELECT id, group_uid, admin_uid, type, skin_key, name, info, row_count, width, use_category,
												level_list, level_view, level_write, level_comment, level_download,
												point_view, point_write, point_comment, point_download 
												FROM %s%s WHERE uid = ? LIMIT 1`, configs.Env.Prefix, models.TABLE_BOARD)

	var useCategory uint8
	err := r.db.QueryRow(query, boardUid).Scan(&config.Id, &config.GroupUid, &config.Admin.Board, &config.Type, &config.SkinKey, &config.Name, &config.Info,
		&config.RowCount, &config.Width, &useCategory, &config.Level.List, &config.Level.View,
		&config.Level.Write, &config.Level.Comment, &config.Level.Download, &config.Point.View,
		&config.Point.Write, &config.Point.Comment, &config.Point.Download)
	config.Uid = boardUid
	config.UseCategory = useCategory > 0
	config.Category = r.GetBoardCategories(boardUid)
	config.Admin.Group = r.GetGroupAdminUid(boardUid)
	if err != nil {
		return config, false
	}
	// 규칙을 읽지 못한 설정은 저장해 두지 않고 다음에 다시 읽는다.
	rule, err := loadBoardRule(r.db, boardUid)
	config.Rule, config.Header, config.Footer = rule.Rule, rule.Header, rule.Footer
	if err != nil {
		return config, false
	}
	writerUid, err := anonymousWriterOf(r.db, boardUid)
	// 확인하지 못했으면 익명 게시판으로 보고 기록을 남기지 않는다.
	config.Anonymous = writerUid > 0 || err != nil
	return config, err == nil
}

// 게시판 아이디로 게시판 고유 번호 가져오기
func (r *NuboBoardRepository) GetBoardUidById(id string) uint {
	return changes.Setting("board-id:"+id, func() (uint, bool) {
		var uid uint
		query := fmt.Sprintf("SELECT uid FROM %s%s WHERE id = ? LIMIT 1", configs.Env.Prefix, models.TABLE_BOARD)
		err := r.db.QueryRow(query, id).Scan(&uid)
		return uid, err == nil
	})
}

// 지정된 게시판에서 사용중인 카테고리 목록들 반환
func (r *NuboBoardRepository) GetBoardCategories(boardUid uint) []models.Pair {
	items := make([]models.Pair, 0)
	query := fmt.Sprintf("SELECT uid, name FROM %s%s WHERE board_uid = ? ORDER BY sort, uid", configs.Env.Prefix, models.TABLE_BOARD_CAT)

	rows, err := r.db.Query(query, boardUid)
	if err != nil {
		return items
	}
	defer rows.Close()

	for rows.Next() {
		item := models.Pair{}
		err := rows.Scan(&item.Uid, &item.Name)
		if err != nil {
			return items
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return items
	}
	return items
}

// 카테고리 이름 가져오기
func (r *NuboBoardRepository) GetCategoryByUid(categoryUid uint) models.Pair {
	cat := models.Pair{}
	query := fmt.Sprintf("SELECT uid, name FROM %s%s WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_BOARD_CAT)

	r.db.QueryRow(query, categoryUid).Scan(&cat.Uid, &cat.Name)
	return cat
}

// 반복문에서 사용하는 썸네일 이미지 가져오기
func (r *NuboBoardRepository) GetCoverImage(postUid uint) string {
	query := fmt.Sprintf("SELECT path FROM %s%s WHERE post_uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_FILE_THUMB)

	var path string
	r.db.QueryRow(query, postUid).Scan(&path)
	return path
}

// 댓글 개수 가져오기
func (r *NuboBoardRepository) GetCommentCount(postUid uint) uint {
	var count uint
	query := fmt.Sprintf("SELECT COUNT(*) AS total FROM %s%s WHERE post_uid = ? AND status != ?", configs.Env.Prefix, models.TABLE_COMMENT)

	r.db.QueryRow(query, postUid, models.CONTENT_REMOVED).Scan(&count)
	return count
}

// 게시판이 속한 그룹의 관리자 고유 번호값 가져오기
func (r *NuboBoardRepository) GetGroupAdminUid(boardUid uint) uint {
	var adminUid uint
	query := fmt.Sprintf(`SELECT g.admin_uid FROM %s%s AS g JOIN %s%s AS b 
												ON g.uid = b.group_uid WHERE b.uid = ? LIMIT 1`,
		configs.Env.Prefix, models.TABLE_GROUP, configs.Env.Prefix, models.TABLE_BOARD)

	r.db.QueryRow(query, boardUid).Scan(&adminUid)
	return adminUid
}

// 좋아요 개수 가져오기
func (r *NuboBoardRepository) GetLikeCount(postUid uint) uint {
	var count uint
	query := fmt.Sprintf("SELECT COUNT(*) AS total FROM %s%s WHERE post_uid = ? AND liked = ?", configs.Env.Prefix, models.TABLE_POST_LIKE)

	r.db.QueryRow(query, postUid, 1).Scan(&count)
	return count
}

// 종류별 리액션 집계를 하나의 쿼리로 가져온다.
func (r *NuboBoardRepository) GetPostReactionCounts(postUid uint) (models.ReactionCounts, error) {
	return r.scanReactionCounts(fmt.Sprintf(
		"SELECT reaction_type, COUNT(*) FROM %s%s WHERE post_uid = ? AND reaction_type > 0 GROUP BY reaction_type",
		configs.Env.Prefix, models.TABLE_POST_LIKE), postUid)
}

func (r *NuboBoardRepository) GetCommentReactionCounts(commentUid uint) (models.ReactionCounts, error) {
	return r.scanReactionCounts(fmt.Sprintf(
		"SELECT reaction_type, COUNT(*) FROM %s%s WHERE comment_uid = ? AND reaction_type > 0 GROUP BY reaction_type",
		configs.Env.Prefix, models.TABLE_COMMENT_LIKE), commentUid)
}

func (r *NuboBoardRepository) scanReactionCounts(query string, targetUid uint) (models.ReactionCounts, error) {
	counts := models.NewReactionCounts()
	rows, err := r.db.Query(query, targetUid)
	if err != nil {
		return counts, err
	}
	defer rows.Close()
	for rows.Next() {
		var code uint8
		var count uint
		if err := rows.Scan(&code, &count); err != nil {
			return counts, err
		}
		counts[models.ReactionType(code)] = count
	}
	if err := rows.Err(); err != nil {
		return counts, err
	}
	return counts, nil
}

// 홈·스튜디오 같은 목록 화면을 위해 대상 uid 묶음의 종류별 집계와 내 선택을 한 번에 조회한다.
func (r *NuboBoardRepository) GetPostReactionSummaries(postUids []uint, userUid uint) (map[uint]models.ReactionState, error) {
	summaries := make(map[uint]models.ReactionState, len(postUids))
	if len(postUids) == 0 {
		return summaries, fmt.Errorf("posts not found")
	}
	for _, postUid := range postUids {
		summaries[postUid] = models.ReactionState{}
	}
	found, err := postReactions(r.db, postUids, userUid)
	if err != nil {
		return nil, err
	}
	for postUid, summary := range found {
		summaries[postUid] = models.ReactionState{Reactions: summary.counts, MyReaction: summary.mine}
	}
	return summaries, nil
}

func (r *NuboBoardRepository) GetPostUserReaction(postUid uint, userUid uint) models.ReactionType {
	return r.scanUserReaction(fmt.Sprintf(
		"SELECT reaction_type FROM %s%s WHERE post_uid = ? AND user_uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_POST_LIKE), postUid, userUid)
}

func (r *NuboBoardRepository) GetCommentUserReaction(commentUid uint, userUid uint) models.ReactionType {
	return r.scanUserReaction(fmt.Sprintf(
		"SELECT reaction_type FROM %s%s WHERE comment_uid = ? AND user_uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_COMMENT_LIKE), commentUid, userUid)
}

func (r *NuboBoardRepository) scanUserReaction(query string, targetUid uint, userUid uint) models.ReactionType {
	var code uint8
	r.db.QueryRow(query, targetUid, userUid).Scan(&code)
	return models.ReactionType(code)
}

func reactionState(counts models.ReactionCounts, current models.ReactionType) models.ReactionState {
	state := models.ReactionState{
		Reactions: counts.DTO(),
	}
	if current != models.REACTION_NONE {
		reaction := current.APIValue()
		state.MyReaction = &reaction
	}
	return state
}

// 최근 사용된 해시태그 가져오기
func (r *NuboBoardRepository) GetRecentTags(boardUid uint, viewer models.ContentViewer, limit uint) ([]models.BoardTag, error) {
	items := make([]models.BoardTag, 0)
	query := fmt.Sprintf(`SELECT h.uid AS hashtag_uid, h.name AS hashtag_name, IFNULL(MAX(p.post_uid), 0) AS latest_post 
												FROM %s%s p 
												JOIN %s%s h ON p.hashtag_uid = h.uid 
												JOIN %s%s post ON post.uid = p.post_uid 
												JOIN %s%s b ON b.uid = post.board_uid 
												WHERE post.board_uid = ? AND post.status IN (?, ?) AND %s 
												GROUP BY h.uid, h.name 
												ORDER BY latest_post 
												DESC limit ?`,
		configs.Env.Prefix, models.TABLE_POST_HASHTAG, configs.Env.Prefix, models.TABLE_HASHTAG,
		configs.Env.Prefix, models.TABLE_POST, configs.Env.Prefix, models.TABLE_BOARD, viewer.Clause("b.level_list", "b.uid"))
	rows, err := r.db.Query(query, boardUid, models.CONTENT_NORMAL, models.CONTENT_NOTICE, limit)
	if err != nil {
		return items, err
	}
	defer rows.Close()

	for rows.Next() {
		item := models.BoardTag{}
		err = rows.Scan(&item.Uid, &item.Name, &item.PostUid)
		if err != nil {
			return items, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 게시판 or 댓글의 현재 uid 값 반환하기
func (r *NuboBoardRepository) GetMaxUid(table models.Table) uint {
	uid, _ := rememberList(r.db, "last "+string(table), nil, func() (uint, error) {
		var last uint
		query := fmt.Sprintf("SELECT IFNULL(MAX(uid), 0) FROM %s%s", configs.Env.Prefix, table)
		err := r.db.QueryRow(query).Scan(&last)
		return last, err
	}, table)
	return uid
}

// 스페이스로 구분된 태그 이름들을 가져와서 태그 고유번호 문자열로 변환
func (r *NuboBoardRepository) GetTagUids(keyword string) (string, int) {
	tags := strings.Fields(keyword)
	var strUids []string

	query := fmt.Sprintf("SELECT uid FROM %s%s WHERE name = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_HASHTAG)
	stmt, err := r.db.Prepare(query)
	if err != nil {
		return "", 0
	}
	defer stmt.Close()

	for _, tag := range tags {
		tag = strings.TrimPrefix(tag, "#")
		if tag == "" {
			continue
		}
		var uid uint
		if err := stmt.QueryRow(tag).Scan(&uid); err != nil {
			continue
		}
		strUids = append(strUids, fmt.Sprintf("'%d'", uid))
	}
	result := strings.Join(strUids, ",")
	return result, len(strUids)
}

// 이름으로 고유 번호 가져오기 (회원 번호 혹은 카테고리 번호 등)
func (r *NuboBoardRepository) GetUidByTable(table models.Table, name string) uint {
	var uid uint
	value := "%" + name + "%"
	query := fmt.Sprintf("SELECT uid FROM %s%s WHERE name LIKE ? ORDER BY uid DESC LIMIT 1", configs.Env.Prefix, table)

	r.db.QueryRow(query, value).Scan(&uid)
	return uid
}

// (댓)글 작성자 기본 정보 가져오기
func (r *NuboBoardRepository) GetWriterInfo(userUid uint) models.BoardWriter {
	writer := models.BoardWriter{}
	query := fmt.Sprintf("SELECT name, profile, signature FROM %s%s WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_USER)

	writer.UserUid = userUid
	r.db.QueryRow(query, userUid).Scan(&writer.Name, &writer.Profile, &writer.Signature)
	return writer
}

// 공지글 목록 가져오기
func (r *NuboBoardRepository) GetNoticePosts(boardUid uint, actionUserUid uint) ([]models.BoardListItem, error) {
	saved, err := rememberList(r.db, "notices", []any{boardUid}, func() ([]models.BoardListItem, error) {
		return r.loadNoticePosts(boardUid)
	}, listTables...)
	if err != nil {
		return nil, err
	}
	items := slices.Clone(saved)
	return items, attachPostReactions(r.db, items, actionUserUid)
}

// 목록에 나오는 글의 제목, 작성자, 분류, 표지, 댓글 수를 읽는 테이블
var listTables = []models.Table{models.TABLE_POST, models.TABLE_POST_HIT, models.TABLE_COMMENT, models.TABLE_FILE, models.TABLE_FILE_THUMB, models.TABLE_USER, models.TABLE_BOARD_CAT}

func (r *NuboBoardRepository) loadNoticePosts(boardUid uint) ([]models.BoardListItem, error) {
	items := make([]models.BoardListItem, 0)
	prefix := configs.Env.Prefix

	query := fmt.Sprintf(`SELECT 
			p.uid, p.user_uid, p.category_uid, p.title, p.content, p.submitted, p.modified, p.hit, p.status,
			u.name, u.profile,
			c.name,
			COALESCE((SELECT path FROM %s%s WHERE post_uid = p.uid LIMIT 1), ''),
			(SELECT COUNT(*) FROM %s%s WHERE post_uid = p.uid AND status != ?)
		FROM %s%s AS p
		JOIN (
			SELECT uid FROM %s%s WHERE board_uid = ? AND status = ?
			ORDER BY uid DESC
		) AS sub ON p.uid = sub.uid
		LEFT JOIN %s%s AS u ON p.user_uid = u.uid
		LEFT JOIN %s%s AS c ON p.category_uid = c.uid`,
		prefix, models.TABLE_FILE_THUMB,
		prefix, models.TABLE_COMMENT,
		prefix, models.TABLE_POST,
		prefix, models.TABLE_POST,
		prefix, models.TABLE_USER,
		prefix, models.TABLE_BOARD_CAT,
	)

	rows, err := r.db.Query(query, models.CONTENT_REMOVED, boardUid, models.CONTENT_NOTICE)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		item := models.BoardListItem{}
		err = rows.Scan(
			&item.Uid, &item.Writer.UserUid, &item.Category.Uid, &item.Title, &item.Content,
			&item.Submitted, &item.Modified, &item.Hit, &item.Status,
			&item.Writer.Name, &item.Writer.Profile,
			&item.Category.Name,
			&item.Cover,
			&item.Comment,
		)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return items, markAttachments(r.db, items)
}

// 검색 조건에 따른 총 게시글 수 반환
func (r *NuboBoardRepository) GetTotalCount(param models.BoardListParam) uint {
	if param.OwnOnly {
		return r.countOwnPosts(param)
	}
	if len(param.Keyword) == 0 && !param.Trade.Active() {
		if param.CategoryUid > 0 {
			count, _ := rememberList(r.db, "category count", []any{param.BoardUid, param.CategoryUid}, func() (uint, error) {
				conditions, args, _ := r.listConditions(models.BoardListParam{BoardUid: param.BoardUid, CategoryUid: param.CategoryUid})
				var count uint
				err := r.db.QueryRow(fmt.Sprintf("SELECT %s COUNT(*) FROM %s%s AS p WHERE %s",
					plainListHint(param), configs.Env.Prefix, models.TABLE_POST, conditions), args...).Scan(&count)
				return count, err
			}, models.TABLE_POST)
			return count
		}
		return postCounts.get(r.db, param.BoardUid)
	}
	if isTextSearch(param) {
		return r.countTextSearch(param)
	}
	var count uint
	conditions, args, ok := r.listConditions(param)
	if !ok {
		return 0
	}
	query := fmt.Sprintf("SELECT COUNT(*) FROM %s%s AS p WHERE %s",
		configs.Env.Prefix, models.TABLE_POST, conditions)
	if err := r.db.QueryRow(query, args...).Scan(&count); err != nil {
		return 0
	}
	return count
}

// 목록과 총 개수가 같은 조건을 쓰도록 WHERE 절을 만든다. 결과가 있을 수 없는 검색이면 false를 돌려준다.
func (r *NuboBoardRepository) listConditions(param models.BoardListParam) (string, []any, bool) {
	prefix := configs.Env.Prefix
	statusClause, statusArgs := searchableStatus(param, "p.")
	whereClauses := []string{"p.board_uid = ?", statusClause}
	args := append([]any{param.BoardUid}, statusArgs...)
	if param.CategoryUid > 0 {
		whereClauses = append(whereClauses, "p.category_uid = ?")
		args = append(args, param.CategoryUid)
	}

	if len(param.Keyword) > 0 {
		switch param.Option {
		case models.SEARCH_IMAGE_DESC:
			whereClauses = append(whereClauses, fmt.Sprintf(`EXISTS (
				SELECT 1 FROM %s%s AS d 
				WHERE d.post_uid = p.uid AND d.%s LIKE ?
			)`, prefix, models.TABLE_IMAGE_DESC, param.Option.String()))
			args = append(args, "%"+param.Keyword+"%")

		case models.SEARCH_TAG:
			tagUidStr, _ := r.GetTagUids(param.Keyword)
			if tagUidStr == "" {
				return "", nil, false
			}
			whereClauses = append(whereClauses, fmt.Sprintf(`EXISTS (
				SELECT 1 FROM %s%s AS ph
				WHERE ph.post_uid = p.uid AND ph.hashtag_uid IN (%s)
			)`, prefix, models.TABLE_POST_HASHTAG, tagUidStr))

		case models.SEARCH_CATEGORY:
			uids := r.FindCategoryUids(param.BoardUid, param.Keyword)
			if len(uids) == 0 {
				return "", nil, false
			}
			whereClauses = append(whereClauses, "p.category_uid IN ("+uidList(uids)+")")

		case models.SEARCH_WRITER:
			uid := r.GetUidByTable(models.TABLE_USER, param.Keyword)
			whereClauses = append(whereClauses, fmt.Sprintf("p.%s = ?", param.Option.String()))
			args = append(args, uid)

		case models.SEARCH_TITLE, models.SEARCH_CONTENT, models.SEARCH_TITLE_CONTENT, models.SEARCH_COMMENT:
			clause, textArgs := textCondition(param.Option, param.Keyword, param.SearchAllSecrets)
			whereClauses = append(whereClauses, clause)
			args = append(args, textArgs...)

		default:
			return "", nil, false
		}
	}
	if clause, tradeArgs := tradeConditions(param.Trade); clause != "" {
		whereClauses = append(whereClauses, fmt.Sprintf(
			"EXISTS (SELECT 1 FROM %s%s AS t WHERE t.post_uid = p.uid AND %s)", prefix, models.TABLE_TRADE, clause))
		args = append(args, tradeArgs...)
	}
	return strings.Join(whereClauses, " AND "), args, true
}

// 거래 목록 필터를 SQL 조건으로 바꾼다. 거래 방법은 택배와 직거래를 모두 받는 글도 함께 찾는다.
func tradeConditions(filter *models.TradeFilter) (string, []any) {
	if !filter.Active() {
		return "", nil
	}
	clauses := make([]string, 0)
	args := make([]any, 0)
	add := func(clause string, values ...any) {
		clauses = append(clauses, clause)
		args = append(args, values...)
	}
	if filter.Status != nil {
		add("t.status = ?", *filter.Status)
	}
	if filter.OpenOnly {
		add("t.status IN (?, ?)", models.TRADE_AVAILABLE, models.TRADE_RESERVED)
	}
	if filter.MinPrice != nil {
		add("t.price >= ?", *filter.MinPrice)
	}
	if filter.MaxPrice != nil {
		add("t.price <= ?", *filter.MaxPrice)
	}
	if filter.Condition != nil {
		add("t.product_condition = ?", *filter.Condition)
	}
	if filter.Shipping != nil {
		add("t.shipping_type IN (?, ?)", *filter.Shipping, models.TRADE_SHIPPING_BOTH)
	}
	if filter.Location != "" {
		add("t.location LIKE ?", "%"+likeEscaper.Replace(filter.Location)+"%")
	}
	return strings.Join(clauses, " AND "), args
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// 게시글 내용으로 검색할 때는 열람할 수 없는 비밀글을 제외한다.
// 제목을 가리더라도 검색 결과 유무만으로 비밀글의 내용을 추측할 수 있기 때문이다.
func searchableStatus(param models.BoardListParam, alias string) (string, []any) {
	if param.OwnOnly {
		if param.UserUid < 1 {
			return "1 = 0", nil
		}
		return fmt.Sprintf("%[1]sstatus IN (?, ?) AND %[1]suser_uid = ?", alias), []any{models.CONTENT_NORMAL, models.CONTENT_SECRET, param.UserUid}
	}
	inspectsContent := len(param.Keyword) > 0 &&
		param.Option != models.SEARCH_WRITER && param.Option != models.SEARCH_CATEGORY
	// 거래 필터와 가격순 정렬도 결과 유무와 순서로 비밀글의 가격을 드러낼 수 있다.
	inspectsContent = inspectsContent || param.Trade.Active()
	if !inspectsContent || param.SearchAllSecrets {
		return alias + "status IN (?, ?)", []any{models.CONTENT_NORMAL, models.CONTENT_SECRET}
	}
	return fmt.Sprintf("(%sstatus = ? OR (%sstatus = ? AND %suser_uid = ?))", alias, alias, alias),
		[]any{models.CONTENT_NORMAL, models.CONTENT_SECRET, param.UserUid}
}

// 이만큼 건너뛰어야 하는 쪽부터 뒤에서 세는 것이 나은지 따진다.
var farPageOffset uint = 5000

// 게시글 목록 가져오기
func (r *NuboBoardRepository) FindPosts(param models.BoardListParam) ([]models.BoardListItem, error) {
	items, _, err := r.FindPostsSoFar(param)
	return items, err
}

// 오래 걸리는 제목·본문 검색은 찾은 만큼만 돌려주고, 더 나올 수 있으면 true를 함께 돌려준다.
func (r *NuboBoardRepository) FindPostsSoFar(param models.BoardListParam) ([]models.BoardListItem, bool, error) {
	if param.OwnOnly {
		items, err := r.findOwnPosts(param)
		return items, false, err
	}
	searching := false
	items := make([]models.BoardListItem, 0)
	normalLimit := param.Limit
	if param.NoticeCount < param.Limit {
		normalLimit -= param.NoticeCount
	}
	offset := (max(param.Page, 1) - 1) * normalLimit

	var subQuery string
	args := []any{param.BoardUid}
	prefix := configs.Env.Prefix
	statusAlias := ""
	if len(param.Keyword) > 0 && (param.Option == models.SEARCH_IMAGE_DESC || param.Option == models.SEARCH_TAG) {
		statusAlias = "p2."
	}
	statusClause, statusArgs := searchableStatus(param, statusAlias)
	order := "p.uid DESC"
	var ordered []uint

	if param.Trade.Active() {
		conditions, conditionArgs, ok := r.listConditions(param)
		if !ok {
			return items, searching, nil
		}
		sort := ""
		switch param.Trade.Sort {
		case models.TRADE_SORT_PRICE_ASC:
			sort = "currency, price, "
		case models.TRADE_SORT_PRICE_DESC:
			sort = "currency, price DESC, "
		}
		order = strings.ReplaceAll(strings.ReplaceAll(sort, "currency", "sub.currency"), "price", "sub.price") + order
		subQuery = fmt.Sprintf(`
            SELECT p.uid, tr.currency, tr.price FROM %s%s AS p
            JOIN %s%s AS tr ON tr.post_uid = p.uid
            WHERE %s ORDER BY %sp.uid DESC LIMIT ? OFFSET ?`,
			prefix, models.TABLE_POST, prefix, models.TABLE_TRADE, conditions, sort)
		args = append(conditionArgs, normalLimit, offset)
	} else if len(param.Keyword) == 0 && param.Sort != models.BOARD_SORT_RECENT {
		var err error
		if ordered, err = r.sortedPostUids(param, normalLimit, offset); err != nil || len(ordered) == 0 {
			return items, searching, err
		}
		// 순서를 매긴 뒤에 지워졌을 수 있으므로 상태를 다시 본다.
		subQuery = fmt.Sprintf("SELECT uid FROM %s%s WHERE board_uid = ? AND %s AND uid IN (%s)",
			prefix, models.TABLE_POST, statusClause, uidList(ordered))
		args = append(args, statusArgs...)
	} else if param.CategoryUid > 0 && !isTextSearch(param) {
		conditions, conditionArgs, ok := r.listConditions(param)
		if !ok {
			return items, searching, nil
		}
		subQuery = fmt.Sprintf("SELECT %s p.uid FROM %s%s AS p WHERE %s ORDER BY p.uid DESC LIMIT ? OFFSET ?",
			plainListHint(param), prefix, models.TABLE_POST, conditions)
		args = append(conditionArgs, normalLimit, offset)
	} else if len(param.Keyword) > 0 {
		switch param.Option {
		case models.SEARCH_IMAGE_DESC:
			subQuery = fmt.Sprintf(`
            SELECT DISTINCT d.post_uid as uid FROM %s%s AS d
            JOIN %s%s AS p2 ON d.post_uid = p2.uid
            WHERE p2.board_uid = ? AND %s AND d.%s LIKE ?
            ORDER BY d.post_uid DESC LIMIT ? OFFSET ?`,
				prefix, models.TABLE_IMAGE_DESC,
				prefix, models.TABLE_POST,
				statusClause, param.Option.String())
			args = append(args, statusArgs...)
			args = append(args, "%"+param.Keyword+"%", normalLimit, offset)

		case models.SEARCH_TAG:
			tagUids, _ := r.GetTagUids(param.Keyword)
			if tagUids == "" {
				return items, searching, nil
			}
			subQuery = fmt.Sprintf(`
            SELECT DISTINCT ph.post_uid as uid FROM %s%s AS ph
            JOIN %s%s AS p2 ON ph.post_uid = p2.uid
            WHERE ph.board_uid = ? AND %s AND ph.hashtag_uid IN (%s)
            ORDER BY ph.post_uid DESC LIMIT ? OFFSET ?`,
				prefix, models.TABLE_POST_HASHTAG,
				prefix, models.TABLE_POST,
				statusClause, tagUids)
			args = append(args, statusArgs...)
			args = append(args, normalLimit, offset)

		case models.SEARCH_CATEGORY:
			uids := r.FindCategoryUids(param.BoardUid, param.Keyword)
			if len(uids) == 0 {
				return items, searching, nil
			}
			subQuery = fmt.Sprintf(`SELECT uid FROM %s%s WHERE board_uid = ? AND %s AND category_uid IN (%s)
				ORDER BY uid DESC LIMIT ? OFFSET ?`, prefix, models.TABLE_POST, statusClause, uidList(uids))
			args = append(args, statusArgs...)
			args = append(args, normalLimit, offset)

		case models.SEARCH_WRITER:
			whereCol := param.Option.String() + " ="
			searchValue := r.GetUidByTable(models.TABLE_USER, param.Keyword)
			subQuery = fmt.Sprintf(`
            SELECT uid FROM %s%s 
            WHERE board_uid = ? AND %s AND %s ?
            ORDER BY uid DESC LIMIT ? OFFSET ?`,
				prefix, models.TABLE_POST, statusClause, whereCol)
			args = append(args, statusArgs...)
			args = append(args, searchValue, normalLimit, offset)

		case models.SEARCH_TITLE, models.SEARCH_CONTENT, models.SEARCH_TITLE_CONTENT, models.SEARCH_COMMENT:
			uids, more, ok, err := r.findTextSearch(param, normalLimit, offset)
			if err != nil {
				return nil, false, err
			}
			searching = more
			if ok {
				if len(uids) == 0 {
					return items, searching, nil
				}
				// 찾은 뒤에 지워지거나 비밀글이 되었을 수 있으므로 상태를 다시 본다.
				subQuery = fmt.Sprintf("SELECT uid FROM %s%s WHERE board_uid = ? AND %s AND uid IN (%s)",
					prefix, models.TABLE_POST, statusClause, uidList(uids))
				args = append(args, statusArgs...)
				break
			}
			conditions, conditionArgs, _ := r.listConditions(param)
			subQuery = fmt.Sprintf("SELECT p.uid FROM %s%s AS p WHERE %s ORDER BY p.uid DESC LIMIT ? OFFSET ?",
				prefix, models.TABLE_POST, conditions)
			args = append(conditionArgs, normalLimit, offset)

		default:
			return items, searching, nil
		}
	} else {
		direction, limit := "DESC", normalLimit
		// 뒤쪽 쪽은 가장 오래된 글부터 세어 건너뛰는 양을 절반 이하로 줄인다.
		if offset >= farPageOffset {
			total := postCounts.get(r.db, param.BoardUid)
			if offset >= total {
				return items, searching, nil
			}
			if offset > total/2 {
				direction, limit = "ASC", min(normalLimit, total-offset)
				offset = total - offset - limit
			}
		}
		subQuery = fmt.Sprintf(`
            SELECT %s uid FROM %s%s AS b
            WHERE board_uid = ? AND %s
            ORDER BY uid %s LIMIT ? OFFSET ?`,
			boardListHint("b"), prefix, models.TABLE_POST, statusClause, direction)
		args = append(args, statusArgs...)
		args = append(args, limit, offset)
	}

	finalQuery := listItemsQuery(subQuery, order)
	finalArgs := []any{models.CONTENT_REMOVED}
	finalArgs = append(finalArgs, args...)

	load := func() ([]models.BoardListItem, error) { return r.scanListItems(finalQuery, finalArgs) }
	var err error
	if len(param.Keyword) == 0 && !param.Trade.Active() {
		// 검색하지 않은 목록은 보는 사람과 관계없이 같다. 리액션만 따로 붙인다.
		items, err = rememberList(r.db, "list "+subQuery, args, load, listTables...)
		items = slices.Clone(items)
	} else {
		items, err = load()
	}
	if err != nil {
		return nil, false, err
	}
	if ordered != nil {
		orderByUids(items, ordered)
	}
	return items, searching, attachPostReactions(r.db, items, param.UserUid)
}

// 글 번호를 고르는 질의(subQuery)에 목록에 보일 내용을 붙인다. 첫 인자는 세지 않을 댓글 상태다.
func listItemsQuery(subQuery string, order string) string {
	prefix := configs.Env.Prefix
	return fmt.Sprintf(`SELECT 
            p.uid, p.user_uid, p.category_uid, p.title, p.content, p.submitted, p.modified, p.hit, p.status,
            u.name, u.profile,
            c.name,
						COALESCE((SELECT path FROM %s%s WHERE post_uid = p.uid LIMIT 1), ''),
            (SELECT COUNT(*) FROM %s%s WHERE post_uid = p.uid AND status != ?)
        FROM %s%s AS p
        JOIN (%s) AS sub ON p.uid = sub.uid
        LEFT JOIN %s%s AS u ON p.user_uid = u.uid
        LEFT JOIN %s%s AS c ON p.category_uid = c.uid
        ORDER BY %s`,
		prefix, models.TABLE_FILE_THUMB,
		prefix, models.TABLE_COMMENT,
		prefix, models.TABLE_POST,
		subQuery,
		prefix, models.TABLE_USER,
		prefix, models.TABLE_BOARD_CAT,
		order,
	)
}

func (r *NuboBoardRepository) scanListItems(query string, args []any) ([]models.BoardListItem, error) {
	items := make([]models.BoardListItem, 0)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		item := models.BoardListItem{}
		err := rows.Scan(
			&item.Uid, &item.Writer.UserUid, &item.Category.Uid, &item.Title, &item.Content,
			&item.Submitted, &item.Modified, &item.Hit, &item.Status,
			&item.Writer.Name, &item.Writer.Profile,
			&item.Category.Name,
			&item.Cover,
			&item.Comment,
		)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return items, markAttachments(r.db, items)
}

func userReactionPointer(code uint8) *models.Reaction {
	reaction := models.ReactionType(code)
	if reaction == models.REACTION_NONE {
		return nil
	}
	value := reaction.APIValue()
	return &value
}
