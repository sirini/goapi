package repositories

import (
	"database/sql"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type BoardViewRepository interface {
	AreUsersBlocked(userUid uint, otherUid uint) bool
	CheckBannedByWriter(postUid uint, viewerUid uint) bool
	CountDownload(fileUid uint)
	GetAllBoards() []models.BoardItem
	GetAttachments(postUid uint) ([]models.BoardAttachment, error)
	GetAttachedImages(postUid uint) ([]models.BoardAttachedImage, error)
	GetBasicBoardConfig(boardUid uint) models.BoardBasicConfig
	GetDownloadInfo(fileUid uint) models.BoardViewDownloadResult
	GetExif(fileUid uint) models.BoardExif
	GetNeededLevelPoint(boardUid uint, action models.BoardAction) (int, int)
	GetNeighborPostUids(boardUid uint, postUid uint) (uint, uint)
	GetPostItem(postUid uint, actionUserUid uint) (models.BoardListItem, error)
	GetPostReactionState(postUid uint, userUid uint) (models.ReactionState, error)
	FindSimilarPosts(boardUid uint, postUid uint, tagUids []uint, limit uint) ([]models.SimilarPost, error)
	GetTags(postUid uint) []models.Pair
	GetTagName(hashtagUid uint) string
	GetThumbnailImage(fileUid uint) models.BoardThumbnail
	GetWriterLatestComment(writerUid uint, viewer models.ContentViewer, limit uint) ([]models.BoardWriterLatestComment, error)
	GetWriterLatestPost(writerUid uint, viewer models.ContentViewer, limit uint) ([]models.BoardWriterLatestPost, error)
	InsertLikePost(param models.BoardViewLikeParam)
	SetPostReaction(param models.BoardReactionParam) (bool, error)
	GetPostUserReaction(postUid uint, userUid uint) models.ReactionType
	IsLikedPost(postUid uint, actionUserUid uint) bool
	IsFileInBoard(fileUid uint, boardUid uint) bool
	IsFileInPost(fileUid uint, postUid uint, boardUid uint) bool
	IsPostInBoard(postUid uint, boardUid uint) bool
	GetFilePostUid(fileUid uint, boardUid uint) uint
	GetFileOwnership(fileUid uint) (uint, uint)
	BoardExists(boardUid uint) bool
	IsWriter(table models.Table, targetUid uint, userUid uint) bool
	RemoveAttachments(postUid uint) []string
	RemoveAttachedFile(fileUid uint, filePath string) []string
	RemoveComments(postUid uint)
	RemoveExif(fileUid uint)
	RemoveImageDescription(fileUid uint)
	RemovePost(postUid uint) error
	RemovePostTags(postUid uint)
	RemoveThumbnails(fileUid uint) []string
	UpdatePostHit(postUid uint)
	MovePost(targetBoardUid uint, postUid uint) error
}

func (r *NuboBoardViewRepository) BoardExists(boardUid uint) bool {
	var exists bool
	query := fmt.Sprintf("SELECT EXISTS(SELECT 1 FROM %s%s WHERE uid = ?)", configs.Env.Prefix, models.TABLE_BOARD)
	if err := r.db.QueryRow(query, boardUid).Scan(&exists); err != nil {
		return false
	}
	return exists
}

func (r *NuboBoardViewRepository) GetFilePostUid(fileUid uint, boardUid uint) uint {
	var postUid uint
	query := fmt.Sprintf("SELECT post_uid FROM %s%s WHERE uid = ? AND board_uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_FILE)
	r.db.QueryRow(query, fileUid, boardUid).Scan(&postUid)
	return postUid
}

func (r *NuboBoardViewRepository) GetFileOwnership(fileUid uint) (uint, uint) {
	var boardUid, postUid uint
	query := fmt.Sprintf("SELECT board_uid, post_uid FROM %s%s WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_FILE)
	r.db.QueryRow(query, fileUid).Scan(&boardUid, &postUid)
	return boardUid, postUid
}

func (r *NuboBoardViewRepository) IsPostInBoard(postUid uint, boardUid uint) bool {
	var exists bool
	query := fmt.Sprintf("SELECT EXISTS(SELECT 1 FROM %s%s WHERE uid = ? AND board_uid = ?)",
		configs.Env.Prefix, models.TABLE_POST)
	if err := r.db.QueryRow(query, postUid, boardUid).Scan(&exists); err != nil {
		return false
	}
	return exists
}

func (r *NuboBoardViewRepository) IsFileInBoard(fileUid uint, boardUid uint) bool {
	var exists bool
	query := fmt.Sprintf("SELECT EXISTS(SELECT 1 FROM %s%s WHERE uid = ? AND board_uid = ?)",
		configs.Env.Prefix, models.TABLE_FILE)
	if err := r.db.QueryRow(query, fileUid, boardUid).Scan(&exists); err != nil {
		return false
	}
	return exists
}

func (r *NuboBoardViewRepository) IsFileInPost(fileUid uint, postUid uint, boardUid uint) bool {
	var exists bool
	query := fmt.Sprintf("SELECT EXISTS(SELECT 1 FROM %s%s WHERE uid = ? AND post_uid = ? AND board_uid = ?)",
		configs.Env.Prefix, models.TABLE_FILE)
	if err := r.db.QueryRow(query, fileUid, postUid, boardUid).Scan(&exists); err != nil {
		return false
	}
	return exists
}

type NuboBoardViewRepository struct {
	db    *sql.DB
	board BoardRepository
}

// sql.DB, board 포인터 주입받기
func NewNuboBoardViewRepository(db *sql.DB, board BoardRepository) *NuboBoardViewRepository {
	return &NuboBoardViewRepository{db: db, board: board}
}

// 글 작성자와 열람자 사이에 어느 방향이든 차단 관계가 있는지 확인하기
func (r *NuboBoardViewRepository) CheckBannedByWriter(postUid uint, viewerUid uint) bool {
	if viewerUid < 1 {
		return false // 비회원은 차단 관계가 없다.
	}
	var writerUid uint
	query := fmt.Sprintf("SELECT user_uid FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_POST)
	r.db.QueryRow(query, postUid).Scan(&writerUid)
	if writerUid < 1 {
		return false
	}

	return r.AreUsersBlocked(writerUid, viewerUid)
}

// 두 회원 중 한쪽이라도 상대를 차단했는지 확인
func (r *NuboBoardViewRepository) AreUsersBlocked(userUid uint, otherUid uint) bool {
	if userUid < 1 || otherUid < 1 {
		return false
	}
	first, second := min(userUid, otherUid), max(userUid, otherUid)
	return remember(rowKey{db: r.db, kind: "blocked", a: first, b: second}, quietRowLifetime, func() (bool, bool) {
		var exists bool
		query := fmt.Sprintf(`SELECT EXISTS(
			SELECT 1 FROM %s%s
			WHERE (user_uid = ? AND black_uid = ?) OR (user_uid = ? AND black_uid = ?)
		)`, configs.Env.Prefix, models.TABLE_USER_BLOCK)
		err := r.db.QueryRow(query, first, second, second, first).Scan(&exists)
		return exists, err == nil
	}, models.TABLE_USER_BLOCK)
}

// 게시판 목록들 가져오기 (게시글 이동 시 필요)
func (r *NuboBoardViewRepository) GetAllBoards() []models.BoardItem {
	items := make([]models.BoardItem, 0)
	query := fmt.Sprintf("SELECT uid, id, type, name, info FROM %s%s ORDER BY uid", configs.Env.Prefix, models.TABLE_BOARD)
	rows, err := r.db.Query(query)
	if err != nil {
		return items
	}
	defer rows.Close()

	for rows.Next() {
		item := models.BoardItem{}
		if err := rows.Scan(&item.Uid, &item.Id, &item.Type, &item.Name, &item.Info); err != nil {
			return items
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return items
	}
	return items
}

// 게시글에 첨부된 파일 목록들 가져오기
func (r *NuboBoardViewRepository) GetAttachments(postUid uint) ([]models.BoardAttachment, error) {
	items := make([]models.BoardAttachment, 0)
	query := fmt.Sprintf("SELECT uid, name, path, downloads FROM %s%s WHERE post_uid = ?", configs.Env.Prefix, models.TABLE_FILE)
	rows, err := r.db.Query(query, postUid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var path string
		item := models.BoardAttachment{}
		err = rows.Scan(&item.Uid, &item.Name, &path, &item.Downloads)
		if err != nil {
			return nil, err
		}
		item.Size = utils.GetFileSize(path)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 게시글에 첨부된 이미지들 가져오기
var allowedImageExtensions = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".gif":  true,
	".bmp":  true,
	".tiff": true,
	".webp": true,
}

// 게시글에 첨부된 이미지들을 썸네일·EXIF·AI 설명과 함께 단일 LEFT JOIN으로 조회한다.
func (r *NuboBoardViewRepository) GetAttachedImages(postUid uint) ([]models.BoardAttachedImage, error) {
	items := make([]models.BoardAttachedImage, 0)
	prefix := configs.Env.Prefix
	query := fmt.Sprintf(`SELECT
		f.uid, f.path,
		COALESCE(ft.path, ''), COALESCE(ft.full_path, ''),
		COALESCE(e.make, ''), COALESCE(e.model, ''), COALESCE(e.aperture, 0),
		COALESCE(e.iso, 0), COALESCE(e.focal_length, 0), COALESCE(e.exposure, 0),
		COALESCE(e.width, 0), COALESCE(e.height, 0), COALESCE(e.date, 0),
		COALESCE(d.description, ''), COALESCE(d.written, 0)
		FROM %s%s AS f
		LEFT JOIN %s%s AS ft ON ft.file_uid = f.uid
		LEFT JOIN %s%s AS e ON e.file_uid = f.uid
		LEFT JOIN %s%s AS d ON d.file_uid = f.uid
		WHERE f.post_uid = ?
		ORDER BY f.uid ASC`,
		prefix, models.TABLE_FILE,
		prefix, models.TABLE_FILE_THUMB,
		prefix, models.TABLE_EXIF,
		prefix, models.TABLE_IMAGE_DESC)
	rows, err := r.db.Query(query, postUid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	seen := make(map[uint]struct{})
	for rows.Next() {
		var item models.BoardAttachedImage
		err = rows.Scan(
			&item.File.Uid, &item.File.Path,
			&item.Thumbnail.Small, &item.Thumbnail.Large,
			&item.Exif.Make, &item.Exif.Model, &item.Exif.Aperture,
			&item.Exif.ISO, &item.Exif.FocalLength, &item.Exif.Exposure,
			&item.Exif.Width, &item.Exif.Height, &item.Exif.Date,
			&item.Description, &item.Written,
		)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[item.File.Uid]; dup {
			continue
		}
		seen[item.File.Uid] = struct{}{}

		lowerExt := strings.ToLower(filepath.Ext(item.File.Path))
		if !allowedImageExtensions[lowerExt] {
			continue
		}
		if utils.GetFileSize(item.File.Path) < 1 {
			continue
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 게시판 기본 설정값들만 가져오기
func (r *NuboBoardViewRepository) GetBasicBoardConfig(boardUid uint) models.BoardBasicConfig {
	result := models.BoardBasicConfig{}
	query := fmt.Sprintf("SELECT id, type, name FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_BOARD)
	r.db.QueryRow(query, boardUid).Scan(&result.Id, &result.Type, &result.Name)
	return result
}

// 첨부파일 다운로드에 필요한 정보 가져오기
func (r *NuboBoardViewRepository) GetDownloadInfo(fileUid uint) models.BoardViewDownloadResult {
	var result models.BoardViewDownloadResult
	query := fmt.Sprintf("SELECT name, path FROM %s%s WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_FILE)

	r.db.QueryRow(query, fileUid).Scan(&result.Name, &result.Path)
	return result
}

// 첨부파일을 내려받은 횟수 올리기
func (r *NuboBoardViewRepository) CountDownload(fileUid uint) {
	if _, err := r.db.Exec(withPrefix("UPDATE {p}file SET downloads = downloads + 1 WHERE uid = ?"), fileUid); err != nil {
		log.Printf("board: failed to count a download of file %d: %v", fileUid, err)
	}
}

// EXIF 정보 가져오기
func (r *NuboBoardViewRepository) GetExif(fileUid uint) models.BoardExif {
	exif := models.BoardExif{}
	query := fmt.Sprintf(`SELECT make, model, aperture, iso, focal_length, exposure, width, height, date 
												FROM %s%s WHERE file_uid = ? LIMIT 1`, configs.Env.Prefix, models.TABLE_EXIF)

	r.db.QueryRow(query, fileUid).Scan(&exif.Make, &exif.Model, &exif.Aperture, &exif.ISO, &exif.FocalLength, &exif.Exposure, &exif.Width, &exif.Height, &exif.Date)
	return exif
}

// 생성된 이미지 설명글 가져오기
func (r *NuboBoardViewRepository) GetImageDescription(fileUid uint) string {
	var description string
	query := fmt.Sprintf("SELECT description FROM %s%s WHERE file_uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_IMAGE_DESC)

	r.db.QueryRow(query, fileUid).Scan(&description)
	return description
}

// Action에 필요한 포인트 양 확인하기
func (r *NuboBoardViewRepository) GetNeededLevelPoint(boardUid uint, action models.BoardAction) (int, int) {
	need := changes.Setting(fmt.Sprintf("board-need:%d:%s", boardUid, action.String()), func() ([2]int, bool) {
		level, point, err := r.loadNeededLevelPoint(boardUid, action)
		return [2]int{level, point}, err == nil
	})
	return need[0], need[1]
}

func (r *NuboBoardViewRepository) loadNeededLevelPoint(boardUid uint, action models.BoardAction) (int, int, error) {
	var level, point int
	act := action.String()
	pointColumn := "point_" + act
	if action == models.BOARD_ACTION_LIST {
		// 목록 보기는 레벨만 설정할 수 있어 point_list 컬럼이 없다.
		pointColumn = "0"
	}
	query := fmt.Sprintf("SELECT level_%s, %s FROM %s%s WHERE uid = ? LIMIT 1",
		act, pointColumn, configs.Env.Prefix, models.TABLE_BOARD)

	if err := r.db.QueryRow(query, boardUid).Scan(&level, &point); err != nil {
		// 권한 설정을 읽지 못했을 때 레벨 0(누구나 가능)으로 처리하지 않는다.
		return math.MaxInt32, 0, err
	}
	return level, point, nil
}

// 같은 게시판의 이전 글과 다음 글 번호 가져오기. 없으면 0
func (r *NuboBoardViewRepository) GetNeighborPostUids(boardUid uint, postUid uint) (uint, uint) {
	type neighbors struct{ prev, next uint }
	found := remember(rowKey{db: r.db, kind: "neighbors", a: boardUid, b: postUid}, quietRowLifetime, func() (neighbors, bool) {
		prev, next, err := r.findNeighborPostUids(boardUid, postUid)
		return neighbors{prev, next}, err == nil
	}, models.TABLE_POST)
	return found.prev, found.next
}

func (r *NuboBoardViewRepository) findNeighborPostUids(boardUid uint, postUid uint) (uint, uint, error) {
	var prevUid, nextUid uint
	table := fmt.Sprintf("%s%s", configs.Env.Prefix, models.TABLE_POST)
	query := fmt.Sprintf(`SELECT
			COALESCE((SELECT %s uid FROM %s AS p WHERE board_uid = ? AND status != ? AND uid < ? ORDER BY uid DESC LIMIT 1), 0),
			COALESCE((SELECT %s uid FROM %s AS p WHERE board_uid = ? AND status != ? AND uid > ? ORDER BY uid ASC LIMIT 1), 0)`,
		boardListHint("p"), table, boardListHint("p"), table)
	err := r.db.QueryRow(query, boardUid, models.CONTENT_REMOVED, postUid, boardUid, models.CONTENT_REMOVED, postUid).Scan(&prevUid, &nextUid)
	return prevUid, nextUid, err
}

// 게시글 보기 시 글 내용 가져오기
func (r *NuboBoardViewRepository) GetPostItem(postUid uint, actionUserUid uint) (models.BoardListItem, error) {
	item, err := rememberPost(r.db, "post", postUid, nil, func() (models.BoardListItem, error) { return r.loadPostItem(postUid) },
		append(slices.Clone(listTables), models.TABLE_FILE, models.TABLE_POST_HASHTAG, models.TABLE_POST_ITEM, models.TABLE_POST_FIELD, models.TABLE_POLL)...)
	if err != nil {
		return item, err
	}
	items := []models.BoardListItem{item}
	err = attachPostReactions(r.db, items, actionUserUid)
	return items[0], err
}

func (r *NuboBoardViewRepository) loadPostItem(postUid uint) (models.BoardListItem, error) {
	item := models.BoardListItem{}
	prefix := configs.Env.Prefix
	var hasFiles, hasTags, hasItems, hasFields, hasPoll bool

	// 첨부, 태그, 물건이 있는지 함께 확인해 두면 없는 글에서는 질의 네 개를 아낀다.
	query := fmt.Sprintf(`SELECT p.uid, p.board_uid, p.user_uid, p.category_uid, p.title, p.content, p.submitted, p.modified, p.hit, p.status, p.comments_closed,
			u.name, u.profile,
			c.name,
			%s, %s,
			(SELECT COUNT(*) FROM %s%s WHERE post_uid = p.uid AND status != ?),
			EXISTS(SELECT 1 FROM %s%s WHERE post_uid = p.uid),
			EXISTS(SELECT 1 FROM %s%s WHERE post_uid = p.uid),
			EXISTS(SELECT 1 FROM %spost_item WHERE post_uid = p.uid),
			EXISTS(SELECT 1 FROM %spost_field WHERE post_uid = p.uid),
			EXISTS(SELECT 1 FROM %spoll WHERE post_uid = p.uid)
		FROM %s%s AS p
		LEFT JOIN %s%s AS u ON p.user_uid = u.uid
		LEFT JOIN %s%s AS c ON p.category_uid = c.uid
		WHERE p.uid = ? AND p.status != ?`,
		coverOf("p.uid"), summaryOf("p.uid"),
		prefix, models.TABLE_COMMENT,
		prefix, models.TABLE_FILE,
		prefix, models.TABLE_POST_HASHTAG,
		prefix, prefix, prefix,
		prefix, models.TABLE_POST,
		prefix, models.TABLE_USER,
		prefix, models.TABLE_BOARD_CAT,
	)
	if err := r.db.QueryRow(query, models.CONTENT_REMOVED, postUid, models.CONTENT_REMOVED).Scan(
		&item.Uid, &item.BoardUid, &item.Writer.UserUid, &item.Category.Uid,
		&item.Title, &item.Content, &item.Submitted, &item.Modified, &item.Hit, &item.Status, &item.CommentsClosed,
		&item.Writer.Name, &item.Writer.Profile,
		&item.Category.Name,
		&item.Cover, &item.Summary,
		&item.Comment,
		&hasFiles, &hasTags, &hasItems, &hasFields, &hasPoll,
	); err != nil {
		return item, err
	}
	item.Lacks = models.PostLacks{Files: !hasFiles, Tags: !hasTags, Items: !hasItems, Fields: !hasFields, Poll: !hasPoll}
	return item, nil
}

// 상세와 성공 쓰기 응답에서 재사용할 종류별 리액션 상태 가져오기
func (r *NuboBoardViewRepository) GetPostUserReaction(postUid uint, userUid uint) models.ReactionType {
	return r.board.GetPostUserReaction(postUid, userUid)
}

func (r *NuboBoardViewRepository) GetPostReactionState(postUid uint, userUid uint) (models.ReactionState, error) {
	count, err := r.board.GetPostReactionCounts(postUid)
	if err != nil {
		return models.ReactionState{}, err
	}
	reaction := r.board.GetPostUserReaction(postUid, userUid)
	return reactionState(count, reaction), nil
}

// 게시글에 등록된 해시태그들을 단일 JOIN 쿼리로 가져온다.
func (r *NuboBoardViewRepository) GetTags(postUid uint) []models.Pair {
	items := make([]models.Pair, 0)
	prefix := configs.Env.Prefix
	query := fmt.Sprintf(`SELECT h.uid, h.name
		FROM %s%s AS ph
		JOIN %s%s AS h ON h.uid = ph.hashtag_uid
		WHERE ph.post_uid = ?`,
		prefix, models.TABLE_POST_HASHTAG,
		prefix, models.TABLE_HASHTAG)
	rows, err := r.db.Query(query, postUid)
	if err != nil {
		return items
	}
	defer rows.Close()

	for rows.Next() {
		var item models.Pair
		if err := rows.Scan(&item.Uid, &item.Name); err != nil {
			return items
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return items
	}
	return items
}

// 해시태그명 가져오기
func (r *NuboBoardViewRepository) GetTagName(hashtagUid uint) string {
	var name string
	query := fmt.Sprintf("SELECT name FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_HASHTAG)
	r.db.QueryRow(query, hashtagUid).Scan(&name)
	return name
}

// 썸네일 이미지 가져오기
func (r *NuboBoardViewRepository) GetThumbnailImage(fileUid uint) models.BoardThumbnail {
	thumb := models.BoardThumbnail{}
	query := fmt.Sprintf("SELECT path, full_path FROM %s%s WHERE file_uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_FILE_THUMB)

	r.db.QueryRow(query, fileUid).Scan(&thumb.Small, &thumb.Large)
	return thumb
}

// 게시글 작성자의 최근 댓글들 가져오기
func (r *NuboBoardViewRepository) GetWriterLatestComment(writerUid uint, viewer models.ContentViewer, limit uint) ([]models.BoardWriterLatestComment, error) {
	// 열람자는 볼 수 있는 게시판과 작성자 본인인지만 결과에 영향을 준다.
	own := viewer.UserUid == writerUid
	return rememberList(r.db, "writer comments", []any{writerUid, viewer.Key(), own, limit}, func() ([]models.BoardWriterLatestComment, error) {
		return r.loadWriterLatestComment(writerUid, viewer, limit)
	}, models.TABLE_POST, models.TABLE_COMMENT, models.TABLE_COMMENT_LIKE, models.TABLE_BOARD)
}

func (r *NuboBoardViewRepository) loadWriterLatestComment(writerUid uint, viewer models.ContentViewer, limit uint) ([]models.BoardWriterLatestComment, error) {
	items := make([]models.BoardWriterLatestComment, 0)
	boards, err := visibleBoards(r.db, "level_view", viewer)
	if err != nil || len(boards) < 1 || limit < 1 {
		return items, err
	}
	prefix := configs.Env.Prefix
	boardIn, boardArgs := boardUidArgs(boards)
	// 댓글은 부모 게시글을 읽을 수 있는 열람자에게만 보여준다.
	// STRAIGHT_JOIN으로 작성자의 최신 댓글부터 읽어, 댓글이 많은 회원도 limit개를 찾으면 멈춘다.
	query := fmt.Sprintf(`SELECT /*+ INDEX(c user_uid) INDEX(p PRIMARY) */ c.uid, p.board_uid, c.post_uid, c.content, c.submitted,
			(SELECT COUNT(*) FROM %s%s WHERE comment_uid = c.uid AND liked = 1)
		FROM %s%s AS c
		STRAIGHT_JOIN %s%s AS p ON p.uid = c.post_uid
		WHERE c.user_uid = ? AND c.status = ? AND p.board_uid IN (%s)
			AND (p.status IN (?, ?) OR (p.status = ? AND p.user_uid = ?))
		ORDER BY c.uid DESC LIMIT ?`,
		prefix, models.TABLE_COMMENT_LIKE, prefix, models.TABLE_COMMENT, prefix, models.TABLE_POST, boardIn)

	args := append([]any{writerUid, models.CONTENT_NORMAL}, boardArgs...)
	args = append(args, models.CONTENT_NORMAL, models.CONTENT_NOTICE, models.CONTENT_SECRET, viewer.UserUid, limit)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		item := models.BoardWriterLatestComment{}
		var uid, boardUid uint
		if err := rows.Scan(&uid, &boardUid, &item.PostUid, &item.Content, &item.Submitted, &item.Like); err != nil {
			return nil, err
		}
		item.Board = boards[boardUid]
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 게시글 작성자의 최근 포스트들 가져오기
func (r *NuboBoardViewRepository) GetWriterLatestPost(writerUid uint, viewer models.ContentViewer, limit uint) ([]models.BoardWriterLatestPost, error) {
	// 열람자는 볼 수 있는 게시판과 작성자 본인인지만 결과에 영향을 준다.
	own := viewer.UserUid == writerUid
	return rememberList(r.db, "writer posts", []any{writerUid, viewer.Key(), own, limit}, func() ([]models.BoardWriterLatestPost, error) {
		return r.loadWriterLatestPost(writerUid, viewer, limit)
	}, models.TABLE_POST, models.TABLE_COMMENT, models.TABLE_POST_LIKE, models.TABLE_BOARD)
}

func (r *NuboBoardViewRepository) loadWriterLatestPost(writerUid uint, viewer models.ContentViewer, limit uint) ([]models.BoardWriterLatestPost, error) {
	items := make([]models.BoardWriterLatestPost, 0)
	boards, err := visibleBoards(r.db, "level_list", viewer)
	if err != nil || len(boards) < 1 || limit < 1 {
		return items, err
	}
	prefix := configs.Env.Prefix
	boardIn, boardArgs := boardUidArgs(boards)
	query := fmt.Sprintf(`SELECT /*+ INDEX(p user_uid) */ p.uid, p.board_uid, p.title, p.submitted,
			(SELECT COUNT(*) FROM %s%s WHERE post_uid = p.uid AND status != ?),
			(SELECT COUNT(*) FROM %s%s WHERE post_uid = p.uid AND liked = 1)
		FROM %s%s AS p
		WHERE p.user_uid = ? AND p.board_uid IN (%s)
			AND (p.status IN (?, ?) OR (p.status = ? AND p.user_uid = ?))
		ORDER BY p.uid DESC LIMIT ?`,
		prefix, models.TABLE_COMMENT, prefix, models.TABLE_POST_LIKE, prefix, models.TABLE_POST, boardIn)

	args := append([]any{models.CONTENT_REMOVED, writerUid}, boardArgs...)
	args = append(args, models.CONTENT_NORMAL, models.CONTENT_NOTICE, models.CONTENT_SECRET, viewer.UserUid, limit)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		item := models.BoardWriterLatestPost{}
		var boardUid uint
		if err := rows.Scan(&item.PostUid, &boardUid, &item.Title, &item.Submitted, &item.Comment, &item.Like); err != nil {
			return nil, err
		}
		item.Board = boards[boardUid]
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 게시글에 대해 좋아요를 클릭한 적 있는지 확인
func (r *NuboBoardViewRepository) IsLikedPost(postUid uint, actionUserUid uint) bool {
	// 리액션 원본에서 liked는 좋아요 전용 투영값이다. 행 존재가 아니라 liked=1을 본다.
	return r.board.GetPostUserReaction(postUid, actionUserUid) == models.REACTION_LIKE
}

// 게시글 혹은 댓글 작성자인지 확인
func (r *NuboBoardViewRepository) IsWriter(table models.Table, targetUid uint, userUid uint) bool {
	if userUid < 1 {
		return false
	}
	var uid uint
	query := fmt.Sprintf("SELECT user_uid FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, table)
	r.db.QueryRow(query, targetUid).Scan(&uid)
	return uid == userUid
}

// 게시글에 대한 좋아요를 추가하기
func (r *NuboBoardViewRepository) InsertLikePost(param models.BoardViewLikeParam) {
	_, _ = r.SetPostReaction(models.BoardReactionParam{
		BoardUid: param.BoardUid, PostUid: param.PostUid, UserUid: param.UserUid,
		Reaction:     reactionCodeFromLiked(param.Liked).APIValue(),
		ReactionCode: reactionCodeFromLiked(param.Liked),
	})
}

// 첨부파일 및 썸네일들 삭제하기
func (r *NuboBoardViewRepository) RemoveAttachments(postUid uint) []string {
	var items []string
	query := fmt.Sprintf("SELECT uid, path FROM %s%s WHERE post_uid = ?", configs.Env.Prefix, models.TABLE_FILE)
	rows, err := r.db.Query(query, postUid)
	if err != nil {
		return items
	}
	defer rows.Close()

	for rows.Next() {
		var fileUid uint
		var filePath string
		rows.Scan(&fileUid, &filePath)
		attachs := r.RemoveAttachedFile(fileUid, filePath)
		items = append(items, attachs...)
	}
	if err := rows.Err(); err != nil {
		return items
	}
	return items
}

// 첨부파일 삭제
func (r *NuboBoardViewRepository) RemoveAttachedFile(fileUid uint, filePath string) []string {
	var removes []string
	removes = append(removes, filePath)

	isImg := utils.IsImage(filePath)
	if isImg {
		thumbs := r.RemoveThumbnails(fileUid)
		removes = append(removes, thumbs...)

		r.RemoveImageDescription(fileUid)
		r.RemoveExif(fileUid)
	}
	query := fmt.Sprintf("DELETE FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_FILE)
	r.db.Exec(query, fileUid)
	return removes
}

// 게시글에 등록된 댓글들 삭제 처리하기
func (r *NuboBoardViewRepository) RemoveComments(postUid uint) {
	query := fmt.Sprintf("UPDATE %s%s SET status = ? WHERE post_uid = ?", configs.Env.Prefix, models.TABLE_COMMENT)
	r.db.Exec(query, models.CONTENT_REMOVED, postUid)
}

// EXIF 삭제
func (r *NuboBoardViewRepository) RemoveExif(fileUid uint) {
	query := fmt.Sprintf("DELETE FROM %s%s WHERE file_uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_EXIF)
	r.db.Exec(query, fileUid)
}

// AI로 생성한 이미지 설명글 삭제
func (r *NuboBoardViewRepository) RemoveImageDescription(fileUid uint) {
	query := fmt.Sprintf("DELETE FROM %s%s WHERE file_uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_IMAGE_DESC)
	r.db.Exec(query, fileUid)
}

// 게시글 삭제 상태로 변경하기
func (r *NuboBoardViewRepository) RemovePost(postUid uint) error {
	query := fmt.Sprintf("UPDATE %s%s SET status = ? WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_POST)
	_, err := r.db.Exec(query, models.CONTENT_REMOVED, postUid)
	postsChanged(r.db)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(withPrefix("DELETE FROM {p}post_revision WHERE post_uid = ?"), postUid)
	return err
}

// 게시글에 등록된 태그 제거하기
func (r *NuboBoardViewRepository) RemovePostTags(postUid uint) {
	query := fmt.Sprintf("SELECT hashtag_uid FROM %s%s WHERE post_uid = ?",
		configs.Env.Prefix, models.TABLE_POST_HASHTAG)

	rows, err := r.db.Query(query, postUid)
	if err != nil {
		return
	}
	defer rows.Close()

	query = fmt.Sprintf("UPDATE %s%s SET used = used - 1 WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_HASHTAG)
	stmtUpdate, err := r.db.Prepare(query)
	if err != nil {
		return
	}
	defer stmtUpdate.Close()

	for rows.Next() {
		hashtagUid := 0
		rows.Scan(&hashtagUid)
		stmtUpdate.Exec(hashtagUid)
	}
	if err := rows.Err(); err != nil {
		return
	}

	query = fmt.Sprintf("DELETE FROM %s%s WHERE post_uid = ?", configs.Env.Prefix, models.TABLE_POST_HASHTAG)
	r.db.Exec(query, postUid)
}

// 썸네일 삭제하기
func (r *NuboBoardViewRepository) RemoveThumbnails(fileUid uint) []string {
	var uid uint
	var path, fullPath string
	var removes []string
	query := fmt.Sprintf("SELECT uid, path, full_path FROM %s%s WHERE file_uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_FILE_THUMB)

	r.db.QueryRow(query, fileUid).Scan(&uid, &path, &fullPath)
	removes = []string{path, fullPath}

	query = fmt.Sprintf("DELETE FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_FILE_THUMB)
	r.db.Exec(query, uid)
	return removes
}

// 게시글에 대한 좋아요를 변경하기
// 사용자당 한 행을 유지하며 liked와 reaction_type를 한 트랜잭션으로 동기화한다.
func (r *NuboBoardViewRepository) SetPostReaction(param models.BoardReactionParam) (bool, error) {
	code := uint8(param.ReactionCode)
	liked := 0
	if code == 1 {
		liked = 1
	}
	tx, err := r.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s%s (board_uid, post_uid, user_uid, liked, reaction_type, timestamp)
		VALUES (?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE liked = VALUES(liked), reaction_type = VALUES(reaction_type), timestamp = IF(reaction_type <> VALUES(reaction_type) OR liked <> VALUES(liked), VALUES(timestamp), timestamp)`,
		configs.Env.Prefix, models.TABLE_POST_LIKE),
		param.BoardUid, param.PostUid, param.UserUid, liked, code, time.Now().UnixMilli())
	if err != nil {
		return false, err
	}
	// affected: 0 = 무변경(같은 상태 재설정), 1 = 새 행, 2 = 기존 행 변경
	affected, _ := result.RowsAffected()
	changed := affected != 0
	return changed, tx.Commit()
}

func reactionCodeFromLiked(liked bool) models.ReactionType {
	if liked {
		return models.REACTION_LIKE
	}
	return models.REACTION_NONE
}

// 조회수 업데이트 하기
func (r *NuboBoardViewRepository) UpdatePostHit(postUid uint) {
	if buffer := hitBufferOf(r.db); buffer != nil {
		buffer.add(postUid)
		return
	}
	query := fmt.Sprintf("UPDATE %s%s %s1 WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_POST, models.PostHitUpdate)
	r.db.Exec(query, postUid)
}

// 게시글과 종속 레코드의 소속 게시판을 하나의 트랜잭션에서 변경한다.
func (r *NuboBoardViewRepository) MovePost(targetBoardUid uint, postUid uint) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	targetCategoryUid, err := movedCategoryTx(tx, targetBoardUid, postUid)
	if err != nil {
		return err
	}

	tables := []models.Table{models.TABLE_FILE, models.TABLE_COMMENT, models.TABLE_POST_HASHTAG, models.TABLE_POST_LIKE}
	for _, table := range tables {
		query := fmt.Sprintf("UPDATE %s%s SET board_uid = ? WHERE post_uid = ?", configs.Env.Prefix, table)
		if _, err := tx.Exec(query, targetBoardUid, postUid); err != nil {
			return err
		}
	}
	query := fmt.Sprintf(`UPDATE %s%s AS cl
		JOIN %s%s AS c ON c.uid = cl.comment_uid
		SET cl.board_uid = ? WHERE c.post_uid = ?`,
		configs.Env.Prefix, models.TABLE_COMMENT_LIKE, configs.Env.Prefix, models.TABLE_COMMENT)
	if _, err := tx.Exec(query, targetBoardUid, postUid); err != nil {
		return err
	}
	// 자리를 옮긴 것은 글을 고친 것이 아니므로 수정 시각은 그대로 둔다.
	// 비밀글만 두는 게시판으로 가면 비밀글이 된다.
	query = withPrefix("UPDATE {p}post SET board_uid = ?, category_uid = ?, status = IF(status = ? AND " + secretBoard + ", ?, status) WHERE uid = ? LIMIT 1")
	if _, err := tx.Exec(query, targetBoardUid, targetCategoryUid, models.CONTENT_NORMAL, targetBoardUid, models.CONTENT_SECRET, postUid); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	postsChanged(r.db)
	return nil
}
