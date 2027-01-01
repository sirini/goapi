package repositories

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type BoardEditRepository interface {
	CheckWriterForBlog(boardUid uint, actionUserUid uint) (bool, error)
	FindAttachedPathByUid(fileUid uint) (string, error)
	FindAttachedThumbnailImageByUid(fileUid uint) (string, error)
	FindTagUidByName(name string) uint
	GetInsertedImages(param models.EditorInsertImageParam) ([]models.Pair, error)
	GetMaxImageUid(boardUid uint, actionUserUid uint) (uint, error)
	GetSuggestionTags(input string, bunch uint) ([]models.EditorTagItem, error)
	GetSuggestionTitles(input string, viewer models.ContentViewer, bunch uint) ([]string, error)
	GetTotalImageCount(boardUid uint, actionUserUid uint) (uint, error)
	InsertExif(fileUid uint, postUid uint, exif models.BoardExif) error
	InsertFile(param models.EditorSaveFileParam) (uint, error)
	InsertFileThumbnail(param models.EditorSaveThumbnailParam) error
	InsertImageDescription(fileUid uint, postUid uint, description string) error
	InsertImagePaths(boardUid uint, userUid uint, photos []models.InsertedPhoto, anonymous bool) error
	InsertPost(param models.EditorWriteParam, point models.UpdatePointParam) (uint, error)
	InsertPostHashtag(boardUid uint, postUid uint, hashtagUid uint) error
	InsertTag(boardUid uint, postUid uint, tag string) (uint, error)
	RemoveInsertedImage(imageUid uint, actionUserUid uint) (string, error)
	UpdatePost(param models.EditorModifyParam) error
	UpdateTag(hashtagUid uint) error
}

type NuboBoardEditRepository struct {
	db    *sql.DB
	board BoardRepository
}

// sql.DB, board 포인터 주입받기
func NewNuboBoardEditRepository(db *sql.DB, board BoardRepository) *NuboBoardEditRepository {
	return &NuboBoardEditRepository{db: db, board: board}
}

// 블로그에 글을 남기는 경우에는 작성자가 블로그 주인(=게시판 관리자)인지 확인
func (r *NuboBoardEditRepository) CheckWriterForBlog(boardUid uint, actionUserUid uint) (bool, error) {
	var adminUid uint
	var boardType uint8
	query := fmt.Sprintf("SELECT admin_uid, type FROM %s%s WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_BOARD)
	err := r.db.QueryRow(query, boardUid).Scan(&adminUid, &boardType)
	return boardType != uint8(models.BOARD_BLOG) || actionUserUid == adminUid, err
}

// 게시글 수정에서 삭제할 파일의 경로 가져오기
func (r *NuboBoardEditRepository) FindAttachedPathByUid(fileUid uint) (string, error) {
	var path string
	query := fmt.Sprintf("SELECT path FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_FILE)
	err := r.db.QueryRow(query, fileUid).Scan(&path)
	return path, err
}

// 게시글 수정에서 미리보기할 이미지의 썸네일 경로 가져오기
func (r *NuboBoardEditRepository) FindAttachedThumbnailImageByUid(fileUid uint) (string, error) {
	var path string
	query := fmt.Sprintf("SELECT path FROM %s%s WHERE file_uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_FILE_THUMB)
	err := r.db.QueryRow(query, fileUid).Scan(&path)
	return path, err
}

// 태그명에 해당하는 고유 번호 반환하기
func (r *NuboBoardEditRepository) FindTagUidByName(name string) uint {
	var uid uint
	query := fmt.Sprintf("SELECT uid FROM %s%s WHERE name = ? LIMIT 1", configs.Env.Prefix, models.TABLE_HASHTAG)
	r.db.QueryRow(query, name).Scan(&uid) // 기존 태그 없으면 무시
	return uid
}

// 게시글에 삽입했던 이미지들 가져오기
func (r *NuboBoardEditRepository) GetInsertedImages(param models.EditorInsertImageParam) ([]models.Pair, error) {
	items := make([]models.Pair, 0)
	if param.LastUid < 1 {
		maxUid, err := r.GetMaxImageUid(param.BoardUid, param.UserUid)
		if err != nil {
			return nil, err
		}
		param.LastUid = maxUid + 1
	}
	query := fmt.Sprintf(`SELECT uid, path FROM %s%s WHERE uid < ? AND board_uid = ? AND user_uid = ? 
												ORDER BY uid DESC LIMIT ?`, configs.Env.Prefix, models.TABLE_IMAGE)

	rows, err := r.db.Query(query, param.LastUid, param.BoardUid, param.UserUid, param.Bunch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		image := models.Pair{}
		rows.Scan(&image.Uid, &image.Name)
		items = append(items, image)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 내가 올린 이미지들의 가장 최근 고유 번호 반환
func (r *NuboBoardEditRepository) GetMaxImageUid(boardUid uint, actionUserUid uint) (uint, error) {
	var uid uint
	query := fmt.Sprintf("SELECT IFNULL(MAX(uid), 0) FROM %s%s WHERE board_uid = ? AND user_uid = ?",
		configs.Env.Prefix, models.TABLE_IMAGE)

	err := r.db.QueryRow(query, boardUid, actionUserUid).Scan(&uid)
	return uid, err
}

// 유사 제목들 가져오기
func (r *NuboBoardEditRepository) GetSuggestionTitles(input string, viewer models.ContentViewer, bunch uint) ([]string, error) {
	items := make([]string, 0)
	query := fmt.Sprintf(`SELECT p.title FROM %s%s AS p
		JOIN %s%s AS b ON b.uid = p.board_uid
		WHERE p.title LIKE ? AND p.status IN (?, ?) AND %s LIMIT ?`,
		configs.Env.Prefix, models.TABLE_POST, configs.Env.Prefix, models.TABLE_BOARD, viewer.Clause("b.level_list", "b.uid"))
	rows, err := r.db.Query(query, "%"+input+"%", models.CONTENT_NORMAL, models.CONTENT_NOTICE, bunch)
	if err != nil {
		return items, err
	}
	defer rows.Close()

	for rows.Next() {
		var item string
		rows.Scan(&item)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 태그 추천하기 목록 가져오기
func (r *NuboBoardEditRepository) GetSuggestionTags(input string, bunch uint) ([]models.EditorTagItem, error) {
	items := make([]models.EditorTagItem, 0)
	query := fmt.Sprintf("SELECT uid, name, used FROM %s%s WHERE name LIKE ? LIMIT ?",
		configs.Env.Prefix, models.TABLE_HASHTAG)

	rows, err := r.db.Query(query, "%"+input+"%", bunch)
	if err != nil {
		return items, err
	}
	defer rows.Close()

	for rows.Next() {
		item := models.EditorTagItem{}
		rows.Scan(&item.Uid, &item.Name, &item.Count)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// 내가 올린 이미지 총 개수 반환
func (r *NuboBoardEditRepository) GetTotalImageCount(boardUid uint, actionUserUid uint) (uint, error) {
	var count uint
	query := fmt.Sprintf("SELECT COUNT(*) FROM %s%s WHERE board_uid = ? AND user_uid = ?",
		configs.Env.Prefix, models.TABLE_IMAGE)
	err := r.db.QueryRow(query, boardUid, actionUserUid).Scan(&count)
	return count, err
}

// EXIF 정보 저장하기
func (r *NuboBoardEditRepository) InsertExif(fileUid uint, postUid uint, exif models.BoardExif) error {
	query := fmt.Sprintf(`INSERT INTO %s%s (
		file_uid, post_uid, make, model, aperture, iso, focal_length, exposure, width, height, date) 
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, configs.Env.Prefix, models.TABLE_EXIF)

	_, err := r.db.Exec(query, fileUid, postUid,
		exif.Make, exif.Model, exif.Aperture, exif.ISO, exif.FocalLength,
		exif.Exposure, exif.Width, exif.Height, exif.Date)
	return err
}

// 첨부파일 경로 저장하기
func (r *NuboBoardEditRepository) InsertFile(param models.EditorSaveFileParam) (uint, error) {
	query := fmt.Sprintf(`INSERT INTO %s%s (board_uid, post_uid, name, path, timestamp) 
												VALUES (?, ?, ?, ?, ?)`, configs.Env.Prefix, models.TABLE_FILE)
	result, err := r.db.Exec(query, param.BoardUid, param.PostUid, param.Name, param.Path, models.WrittenAt(time.Now(), param.Anonymous))
	if err != nil {
		return models.FAILED, err
	}
	insertId, err := result.LastInsertId()
	if err != nil {
		return models.FAILED, err
	}
	return uint(insertId), nil
}

// 썸네일 경로 저장하기
func (r *NuboBoardEditRepository) InsertFileThumbnail(param models.EditorSaveThumbnailParam) error {
	query := fmt.Sprintf("INSERT INTO %s%s (file_uid, post_uid, path, full_path) VALUES (?, ?, ?, ?)",
		configs.Env.Prefix, models.TABLE_FILE_THUMB)
	_, err := r.db.Exec(query, param.FileUid, param.PostUid, param.Small, param.Large)
	return err
}

// 이미지 설명글 저장하기 (OpenAI API 사용 시에만 가능)
func (r *NuboBoardEditRepository) InsertImageDescription(fileUid uint, postUid uint, description string) error {
	query := fmt.Sprintf("INSERT INTO %s%s (file_uid, post_uid, description) VALUES (?, ?, ?)",
		configs.Env.Prefix, models.TABLE_IMAGE_DESC)
	_, err := r.db.Exec(query, fileUid, postUid, description)
	return err
}

// 게시글에 삽입한 이미지 정보들을 한 번에 저장하기
func (r *NuboBoardEditRepository) InsertImagePaths(boardUid uint, userUid uint, photos []models.InsertedPhoto, anonymous bool) error {
	query := fmt.Sprintf("INSERT INTO %s%s (board_uid, user_uid, path, timestamp, name, width, height) VALUES ",
		configs.Env.Prefix, models.TABLE_IMAGE)

	values := make([]any, 0)
	now := models.WrittenAt(time.Now(), anonymous)

	for _, photo := range photos {
		name := photo.Name
		if anonymous {
			// 파일 이름에는 쓴 사람이 드러나기 쉽다.
			name = ""
		}
		query += "(?, ?, ?, ?, ?, ?, ?),"
		values = append(values, boardUid, userUid, photo.Path, now, name, photo.Width, photo.Height)
	}

	query = query[:len(query)-1]
	_, err := r.db.Exec(query, values...)
	return err
}

// 새 게시글 작성하기
func (r *NuboBoardEditRepository) InsertPost(param models.EditorWriteParam, point models.UpdatePointParam) (uint, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return models.FAILED, err
	}
	defer tx.Rollback()
	if err := applyPointChangeTx(tx, point); err != nil {
		return models.FAILED, err
	}
	categoryUid, err := postCategoryTx(tx, param.BoardUid, param.CategoryUid, 0)
	if err != nil {
		return models.FAILED, err
	}

	query := fmt.Sprintf(`INSERT INTO %s%s 
												(board_uid, user_uid, category_uid, title, content, submitted, modified, hit, status) 
												VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, configs.Env.Prefix, models.TABLE_POST)

	status := utils.GetContentStatus(param.IsNotice, param.IsSecret)
	result, err := tx.Exec(
		query,
		param.BoardUid,
		param.UserUid,
		categoryUid,
		param.Title,
		param.Content,
		models.WrittenAt(time.Now(), param.Anonymous),
		0,
		0,
		status,
	)
	if err != nil {
		return models.FAILED, err
	}

	insertId, err := result.LastInsertId()
	if err != nil {
		return models.FAILED, err
	}
	if param.Anonymous {
		if err := savePostKeyTx(tx, uint(insertId), param.AnonymousKey); err != nil {
			return models.FAILED, err
		}
	} else if !param.IsNotice {
		// 글을 쓰는 사이에 게시판이 익명으로 바뀌었으면 회원 번호를 남기지 않는다.
		if writerUid, err := anonymousWriterOf(tx, param.BoardUid); err != nil || writerUid > 0 {
			return models.FAILED, errors.Join(ErrAnonymousBoard, err)
		}
	}
	if err := saveDealTx(tx, uint(insertId), param.Deal); err != nil {
		return models.FAILED, err
	}
	if err := savePostItemsTx(tx, uint(insertId), param.UserUid, param.ItemUids); err != nil {
		return models.FAILED, err
	}
	if err := saveCommentsClosedTx(tx, uint(insertId), param.CommentsClosed); err != nil {
		return models.FAILED, err
	}
	if err := savePostExtrasTx(tx, uint(insertId), param.Fields, param.Poll); err != nil {
		return models.FAILED, err
	}
	if err := savePostMetaTx(tx, uint(insertId), param.Meta); err != nil {
		return models.FAILED, err
	}
	if err := tx.Commit(); err != nil {
		return models.FAILED, err
	}
	return uint(insertId), nil
}

// 해시태그와 게시글 번호 연결 정보 저장하기
func (r *NuboBoardEditRepository) InsertPostHashtag(boardUid uint, postUid uint, hashtagUid uint) error {
	query := fmt.Sprintf("INSERT INTO %s%s (board_uid, post_uid, hashtag_uid) VALUES (?, ?, ?)",
		configs.Env.Prefix, models.TABLE_POST_HASHTAG)
	_, err := r.db.Exec(query, boardUid, postUid, hashtagUid)
	return err
}

// 신규 태그 저장하기
func (r *NuboBoardEditRepository) InsertTag(boardUid uint, postUid uint, tag string) (uint, error) {
	query := fmt.Sprintf("INSERT INTO %s%s (name, used, timestamp) VALUES (?, ?, ?)",
		configs.Env.Prefix, models.TABLE_HASHTAG)

	// 태그가 처음 쓰인 시각으로 익명 글을 쓴 시각을 알 수 없게 한 시간 단위로만 남긴다.
	result, err := r.db.Exec(query, tag, 1, models.WrittenAt(time.Now(), true))
	if err != nil {
		return models.FAILED, err
	}

	hashtagUid, err := result.LastInsertId()
	if err != nil {
		return models.FAILED, err
	}
	return uint(hashtagUid), nil
}

// 게시글에 삽입한 이미지 삭제하기
func (r *NuboBoardEditRepository) RemoveInsertedImage(imageUid uint, actionUserUid uint) (string, error) {
	query := fmt.Sprintf("SELECT user_uid, path FROM %s%s WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_IMAGE)

	var userUid uint
	var path string
	err := r.db.QueryRow(query, imageUid).Scan(&userUid, &path)
	if err != nil {
		return "", err
	}

	if actionUserUid != userUid {
		return "", fmt.Errorf("unauthorized access, only writer can remove an image")
	}

	query = fmt.Sprintf("DELETE FROM %s%s WHERE uid = ? LIMIT 1", configs.Env.Prefix, models.TABLE_IMAGE)
	_, err = r.db.Exec(query, imageUid)
	return path, err
}

// 댓글을 닫거나 다시 연다. nil이면 그대로 둔다.
func saveCommentsClosedTx(tx *sql.Tx, postUid uint, closed *bool) error {
	if closed == nil {
		return nil
	}
	_, err := tx.ExecContext(models.OnlyPost(postUid), withPrefix("UPDATE {p}post SET comments_closed = ? WHERE uid = ?"), *closed, postUid)
	return err
}

// 기존 게시글 수정하기
func (r *NuboBoardEditRepository) UpdatePost(param models.EditorModifyParam) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	categoryUid, err := postCategoryTx(tx, param.BoardUid, param.CategoryUid, param.PostUid)
	if err != nil {
		return err
	}
	// 고치기 전의 글과 고친 시각은 익명 글에는 남기지 않는다.
	if !param.Anonymous {
		if err := keepRevisionTx(tx, param.PostUid, param.UserUid, param.Title, param.Content); err != nil {
			return err
		}
	}
	query := fmt.Sprintf(`UPDATE %s%s SET category_uid = ?, title = ?, content = ?, modified = ?, status = ? 
												WHERE uid = ? LIMIT 1`, configs.Env.Prefix, models.TABLE_POST)

	status := utils.GetContentStatus(param.IsNotice, param.IsSecret)
	_, err = tx.Exec(
		query,
		categoryUid,
		param.Title,
		param.Content,
		models.WrittenAt(time.Now(), param.Anonymous),
		status,
		param.PostUid,
	)
	if err != nil {
		return err
	}
	if err := saveDealTx(tx, param.PostUid, param.Deal); err != nil {
		return err
	}
	if err := savePostItemsTx(tx, param.PostUid, param.UserUid, param.ItemUids); err != nil {
		return err
	}
	if err := saveCommentsClosedTx(tx, param.PostUid, param.CommentsClosed); err != nil {
		return err
	}
	if err := savePostExtrasTx(tx, param.PostUid, param.Fields, param.Poll); err != nil {
		return err
	}
	if err := savePostMetaTx(tx, param.PostUid, param.Meta); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// 공지로 올리거나 내리면 목록에 세는 글이 달라진다.
	postsChanged(r.db)
	return nil
}

// 기존 태그 사용 횟수 올리고 태그와 게시글 번호 연결하기
func (r *NuboBoardEditRepository) UpdateTag(hashtagUid uint) error {
	query := fmt.Sprintf("UPDATE %s%s SET used = used + 1 WHERE uid = ? LIMIT 1",
		configs.Env.Prefix, models.TABLE_HASHTAG)
	_, err := r.db.Exec(query, hashtagUid)
	return err
}
