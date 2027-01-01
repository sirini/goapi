package repositories

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

func TestUserListFilterUsesPlaceholders(t *testing.T) {
	query, args := userListFilter(models.AdminUserParam{
		AdminLatestParam: models.AdminLatestParam{Option: models.SEARCH_USER_NAME, Keyword: "%' OR 1=1 --"},
		IsBlocked:        true,
	})

	if query != "id != '' AND blocked = ? AND name LIKE ?" {
		t.Fatalf("unexpected filter query: %s", query)
	}
	want := []any{true, "%%' OR 1=1 --%"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("unexpected filter args: %#v", args)
	}
}

func TestBoardRemovalStatementsUseForeignKeySafeOrder(t *testing.T) {
	positions := map[string]int{}
	for i, query := range boardRemovalStatements(configs.Env.Prefix) {
		for _, table := range []string{"file_thumbnail", "file", "comment_like", "comment", "post", "point_history", "board_category", "board"} {
			if strings.Contains(query, "DELETE FROM "+configs.Env.Prefix+table+" ") {
				positions[table] = i
			}
		}
		if strings.Count(query, "?") != 1 {
			t.Fatalf("statement %d does not bind exactly the board uid: %s", i, query)
		}
	}
	assertBefore := func(parent, child string) {
		t.Helper()
		if positions[child] >= positions[parent] {
			t.Fatalf("%s must be deleted before %s: %#v", child, parent, positions)
		}
	}
	assertBefore("file", "file_thumbnail")
	assertBefore("comment", "comment_like")
	assertBefore("post", "comment")
	assertBefore("board_category", "post")
	assertBefore("board", "point_history")
	assertBefore("board", "board_category")
}

func TestUserListFilterAppliesLevelAndActiveStatus(t *testing.T) {
	query, args := userListFilter(models.AdminUserParam{
		AdminLatestParam: models.AdminLatestParam{Option: models.SEARCH_USER_LEVEL, Keyword: "7"},
	})

	if query != "id != '' AND blocked = ? AND level = ?" {
		t.Fatalf("unexpected filter query: %s", query)
	}
	want := []any{false, "7"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("unexpected filter args: %#v", args)
	}
}
