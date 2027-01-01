package repositories

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sirini/goapi/pkg/models"
)

// 목록·공지·상세·댓글 읽기는 리액션 기록이 없는 사용자(와 0 uid의 비로그인 사용자)도
// COALESCE된 0을 받아 행을 온전히 스캔해야 한다. 인자 개수·순서 회귀도 함께 고정한다.

func rowsForPosts() *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"uid", "user_uid", "category_uid", "title", "content", "submitted", "modified", "hit", "status",
		"name", "profile", "category_name", "cover", "summary", "comment_count",
	}).AddRow(
		uint(11), uint(3), uint(2), "제목", "내용", int64(100), int64(100), uint(5), models.CONTENT_NORMAL,
		"작성자", "프로필", "분류", "", "", uint(4),
	)
}

// 취소한 기록(reaction_type 0)은 어디에도 세지 않는다.
func expectReactions(mock sqlmock.Sqlmock, column string, userUid uint, uid uint, own ...any) {
	rows := sqlmock.NewRows([]string{column, "reaction_type", "liked", "count", "own"}).
		AddRow(uid, uint8(models.REACTION_LIKE), 1, uint(3), uint(0)).
		AddRow(uid, uint8(models.REACTION_BEST), 0, uint(2), uint(0)).
		AddRow(uid, uint8(models.REACTION_HMM), 0, uint(1), uint(0)).
		AddRow(uid, uint8(models.REACTION_NONE), 0, uint(4), uint(1))
	if len(own) > 0 {
		rows.AddRow(uid, own[0], own[1], uint(1), uint(1))
	}
	mock.ExpectQuery(`(?s)SUM\(user_uid = \?\).*GROUP BY `+column).WithArgs(userUid, uid).WillReturnRows(rows)
}

func assertPostReactionItem(t *testing.T, item models.BoardListItem) {
	t.Helper()
	if item.Reactions.Like != 3 || item.Reactions.Best != 2 ||
		item.Reactions.Facepalm != 0 || item.Reactions.Hmm != 1 {
		t.Fatalf("unexpected reactions: %+v", item.Reactions)
	}
	if item.MyReaction != nil {
		t.Fatalf("myReaction = %q, want nil for user without reaction rows", *item.MyReaction)
	}
	if item.Uid != 11 || item.Comment != 4 || item.Like != 3 || item.Liked {
		t.Fatalf("unexpected item: %+v", item)
	}
}

// 목록에 사진·첨부 표시를 붙이려고 파일 이름을 읽는다.
func expectAttachments(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`SELECT post_uid, name FROM \S+file WHERE post_uid IN \(11\)`).
		WillReturnRows(sqlmock.NewRows([]string{"post_uid", "name"}).AddRow(11, "photo.jpg"))
}

func TestFindPostsScansReactionsForUserWithoutReactionRows(t *testing.T) {
	withBoardRepositoryTestPrefix(t)
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewNuboBoardRepository(db)

	mock.ExpectQuery(`(?s)AS sub ON p\.uid = sub\.uid.*ORDER BY p\.uid DESC`).
		WithArgs(
			models.CONTENT_REMOVED,
			uint(7),
			models.CONTENT_NORMAL, models.CONTENT_SECRET,
			uint(12), uint(0),
		).
		WillReturnRows(rowsForPosts())
	expectAttachments(mock)
	expectReactions(mock, "post_uid", 9, 11)

	items, err := repo.FindPosts(models.BoardListParam{
		BoardUid: 7, UserUid: 9, Limit: 12, Page: 1,
	})
	if err != nil {
		t.Fatalf("FindPosts() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("FindPosts() returned %d items, want 1", len(items))
	}
	assertPostReactionItem(t, items[0])
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFindPostsScansReactionsForAnonymousVisitor(t *testing.T) {
	withBoardRepositoryTestPrefix(t)
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewNuboBoardRepository(db)

	mock.ExpectQuery(`(?s)AS sub ON p\.uid = sub\.uid.*ORDER BY p\.uid DESC`).
		WithArgs(
			models.CONTENT_REMOVED,
			uint(7),
			models.CONTENT_NORMAL, models.CONTENT_SECRET,
			uint(12), uint(0),
		).
		WillReturnRows(rowsForPosts())
	expectAttachments(mock)
	expectReactions(mock, "post_uid", 0, 11)

	items, err := repo.FindPosts(models.BoardListParam{
		BoardUid: 7, UserUid: 0, Limit: 12, Page: 1,
	})
	if err != nil {
		t.Fatalf("FindPosts() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("FindPosts() returned %d items, want 1", len(items))
	}
	assertPostReactionItem(t, items[0])
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGetNoticePostsScansReactionsForUserWithoutReactionRows(t *testing.T) {
	withBoardRepositoryTestPrefix(t)
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewNuboBoardRepository(db)

	mock.ExpectQuery(`(?s)board_uid = \? AND status = \?`).
		WithArgs(
			models.CONTENT_REMOVED,
			uint(7),
			models.CONTENT_NOTICE,
		).
		WillReturnRows(rowsForPosts())
	expectAttachments(mock)
	expectReactions(mock, "post_uid", 9, 11)

	items, err := repo.GetNoticePosts(7, 9)
	if err != nil {
		t.Fatalf("GetNoticePosts() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("GetNoticePosts() returned %d items, want 1", len(items))
	}
	assertPostReactionItem(t, items[0])
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGetPostItemScansReactionsForUserWithoutReactionRows(t *testing.T) {
	withBoardRepositoryTestPrefix(t)
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewNuboBoardViewRepository(db, NewNuboBoardRepository(db))

	mock.ExpectQuery(`(?s)WHERE p\.uid = \? AND p\.status != \?`).
		WithArgs(
			models.CONTENT_REMOVED,
			uint(11),
			models.CONTENT_REMOVED,
		).
		WillReturnRows(sqlmock.NewRows([]string{
			"uid", "board_uid", "user_uid", "category_uid", "title", "content", "submitted", "modified", "hit", "status", "comments_closed",
			"name", "profile", "category_name", "cover", "summary", "comment_count", "files", "tags", "items", "fields", "poll",
		}).AddRow(
			uint(11), uint(7), uint(3), uint(2), "제목", "내용", int64(100), int64(100), uint(5), models.CONTENT_NORMAL, 0,
			"작성자", "프로필", "분류", "", "", uint(4), 1, 0, 0, 0, 0,
		))
	expectReactions(mock, "post_uid", 9, 11)

	item, err := repo.GetPostItem(11, 9)
	if err != nil {
		t.Fatalf("GetPostItem() error = %v", err)
	}
	if item.BoardUid != 7 || item.Lacks != (models.PostLacks{Tags: true, Items: true, Fields: true, Poll: true}) {
		t.Fatalf("board or attachment flags are wrong: %+v", item)
	}
	assertPostReactionItem(t, item)
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGetCommentsScansReactionsForUserWithoutReactionRows(t *testing.T) {
	withBoardRepositoryTestPrefix(t)
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewNuboCommentRepository(db, NewNuboBoardRepository(db))

	mock.ExpectQuery(`(?s)WHERE c\.post_uid = \? AND c\.status IN \(\?, \?\).*ORDER BY c\.reply_uid ASC, c\.uid ASC`).
		WithArgs(uint(5), models.CONTENT_NORMAL, models.CONTENT_SECRET, uint(20), uint(0)).
		WillReturnRows(sqlmock.NewRows([]string{
			"uid", "reply_uid", "parent_uid", "depth", "user_uid", "content", "submitted", "modified", "status", "name", "profile",
		}).AddRow(uint(21), uint(21), uint(0), uint(0), uint(3), "댓글", int64(100), int64(100), models.CONTENT_NORMAL, "작성자", "프로필"))
	expectReactions(mock, "comment_uid", 9, 21, uint8(models.REACTION_LIKE), 1)

	items, err := repo.GetComments(models.CommentListParam{PostUid: 5, UserUid: 9, Limit: 20, Page: 1})
	if err != nil {
		t.Fatalf("GetComments() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("GetComments() returned %d items, want 1", len(items))
	}
	item := items[0]
	if item.Reactions.Like != 4 || item.Reactions.Best != 2 || item.Reactions.Facepalm != 0 || item.Reactions.Hmm != 1 {
		t.Fatalf("unexpected reactions: %+v", item.Reactions)
	}
	if item.Like != 4 || !item.Liked || item.MyReaction == nil || *item.MyReaction != models.REACTION_LIKE.APIValue() {
		t.Fatalf("own reaction is missing: %+v", item)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
