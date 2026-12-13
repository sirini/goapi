package repositories

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestBoardViewGetTagsUsesSingleJoinQuery(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := NewNuboBoardViewRepository(db, NewNuboBoardRepository(db))
	mock.ExpectQuery(`SELECT h\.uid, h\.name\s+FROM .*post_hashtag AS ph\s+JOIN .*hashtag AS h ON h\.uid = ph\.hashtag_uid\s+WHERE ph\.post_uid = \?`).
		WithArgs(uint(42)).
		WillReturnRows(sqlmock.NewRows([]string{"uid", "name"}).
			AddRow(1, "사진").
			AddRow(2, "여행"))

	tags := repo.GetTags(42)
	if len(tags) != 2 || tags[0].Name != "사진" || tags[1].Name != "여행" {
		t.Fatalf("unexpected tags: %+v", tags)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
