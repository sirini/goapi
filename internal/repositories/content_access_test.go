package repositories

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sirini/goapi/pkg/models"
)

// 비밀글의 제목·본문을 가려도 검색 건수로 내용을 추측할 수 있으면 안 된다.
func TestContentSearchExcludesUnreadableSecretPosts(t *testing.T) {
	withBoardRepositoryTestPrefix(t)
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewNuboBoardRepository(db)

	for _, option := range []models.Search{models.SEARCH_TITLE, models.SEARCH_CONTENT, models.SEARCH_IMAGE_DESC} {
		mock.ExpectQuery(`p\.status = \? OR \(p\.status = \? AND p\.user_uid = \?\)`).
			WithArgs(uint(7), models.CONTENT_NORMAL, models.CONTENT_SECRET, uint(0), "%비밀%").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		repo.GetTotalCount(models.BoardListParam{BoardUid: 7, Option: option, Keyword: "비밀"})
	}
	mock.ExpectQuery(`p\.status IN \(\?, \?\)`).
		WithArgs(uint(7), models.CONTENT_NORMAL, models.CONTENT_SECRET, "%비밀%").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	if got := repo.GetTotalCount(models.BoardListParam{
		BoardUid: 7, Option: models.SEARCH_TITLE, Keyword: "비밀", SearchAllSecrets: true,
	}); got != 1 {
		t.Fatalf("board admin count = %d", got)
	}
	// 지원하지 않는 검색 옵션은 SQL을 실행하지 않는다.
	if got := repo.GetTotalCount(models.BoardListParam{BoardUid: 7, Option: models.SEARCH_USER_ID, Keyword: "x"}); got != 0 {
		t.Fatalf("unsupported option count = %d", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNeededLevelFailsClosed(t *testing.T) {
	withBoardRepositoryTestPrefix(t)
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewNuboBoardViewRepository(db, NewNuboBoardRepository(db))

	mock.ExpectQuery(`SELECT level_list, 0 FROM nubo_board`).WithArgs(uint(7)).
		WillReturnRows(sqlmock.NewRows([]string{"level", "point"}).AddRow(3, 0))
	if level, _ := repo.GetNeededLevelPoint(7, models.BOARD_ACTION_LIST); level != 3 {
		t.Fatalf("list level = %d", level)
	}
	mock.ExpectQuery(`SELECT level_view, point_view FROM nubo_board`).WillReturnError(errors.New("connection lost"))
	if level, _ := repo.GetNeededLevelPoint(7, models.BOARD_ACTION_VIEW); level < 1000 {
		t.Fatalf("database failure opened the board: level = %d", level)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAnonymousIsNeverAdminOrWriter(t *testing.T) {
	withBoardRepositoryTestPrefix(t)
	db, _, err := sqlmock.New() // 예상하지 못한 쿼리는 실패하고 0을 남긴다.
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if NewNuboAuthRepository(db).CheckPermissionByUid(0, 999) {
		t.Fatal("anonymous visitor matched an empty administrator uid")
	}
	if NewNuboBoardViewRepository(db, NewNuboBoardRepository(db)).IsWriter(models.TABLE_POST, 999, 0) {
		t.Fatal("anonymous visitor matched an empty writer uid")
	}
}
