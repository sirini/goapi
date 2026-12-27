// 실제 MySQL이 필요한 통합 테스트가 함께 쓰는 도우미. 테스트 코드에서만 import한다.
package testdb

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

const databaseName = "goapi_community_test"

// Open은 새 데이터베이스에 전체 스키마를 설치해 돌려주고, 테스트가 끝나면 그 데이터베이스만 지운다.
// 패키지별 테스트가 동시에 실행돼도 서로 영향을 주지 않는다.
// NUBO_COMMUNITY_TEST_DSN='root@tcp(127.0.0.1:13399)/goapi_community_test' go test ./...
func Open(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dsn := os.Getenv("NUBO_COMMUNITY_TEST_DSN")
	if dsn == "" {
		t.Skip("set NUBO_COMMUNITY_TEST_DSN for the disposable MySQL integration database")
	}
	parsed, err := mysql.ParseDSN(dsn)
	if err != nil || parsed.DBName != databaseName {
		t.Fatalf("integration DSN must use the dedicated %s database", databaseName)
	}
	server := *parsed
	server.DBName = ""
	admin, err := sql.Open("mysql", server.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%s_%d_%d", databaseName, os.Getpid(), time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE " + name + " CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci"); err != nil {
		t.Fatal(err)
	}
	parsed.DBName = name
	// 실제 서버와 같은 연결을 쓰되, 준비한 조회문을 거치는 길이 시험되도록 처음부터 준비한다.
	parsed.InterpolateParams = true
	connector, err := models.NewStatementConnector(parsed.FormatDSN(), 1)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(connector)
	const prefix = "nubo_"
	previous := configs.Env.Prefix
	configs.Env.Prefix = prefix
	t.Cleanup(func() {
		configs.Env.Prefix = previous
		_ = db.Close()
		if _, err := admin.Exec("DROP DATABASE " + name); err != nil {
			t.Errorf("drop %s: %v", name, err)
		}
		_ = admin.Close()
	})
	if err := configs.BootstrapDatabase(db, prefix, configs.AdminInfo{Id: "admin@example.com", Pw: "password"}); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	return db, prefix
}

// Exec는 {p}를 테이블 접두사로 바꿔 실행하고 마지막 INSERT 번호를 돌려준다.
func Exec(t *testing.T, db *sql.DB, prefix string, query string, args ...any) uint {
	t.Helper()
	result, err := db.Exec(Q(prefix, query), args...)
	if err != nil {
		t.Fatalf("fixture SQL %q: %v", query, err)
	}
	id, _ := result.LastInsertId()
	return uint(id)
}

// Count는 정수 하나를 돌려주는 조회를 실행한다.
func Count(t *testing.T, db *sql.DB, prefix string, query string, args ...any) int {
	t.Helper()
	var count int
	if err := db.QueryRow(Q(prefix, query), args...).Scan(&count); err != nil {
		t.Fatalf("count SQL %q: %v", query, err)
	}
	return count
}

// Q는 {p}를 테이블 접두사로 바꾼다.
func Q(prefix string, query string) string { return strings.ReplaceAll(query, "{p}", prefix) }

// User는 일반 회원을 추가한다.
func User(t *testing.T, db *sql.DB, prefix string, name string, level int, signup uint64) uint {
	t.Helper()
	return Exec(t, db, prefix, `INSERT INTO {p}user (id, name, password, profile, level, point, signature, signup, signin, blocked)
		VALUES (?, ?, 'x', '', ?, 1000, '', ?, 0, 0)`, name+"@example.test", name, level, signup)
}

// Board는 지정한 종류의 게시판과 분류 하나를 추가하고 두 번호를 돌려준다.
func Board(t *testing.T, db *sql.DB, prefix string, id string, boardType int) (uint, uint) {
	t.Helper()
	boardUid := Exec(t, db, prefix, `INSERT INTO {p}board (id, group_uid, admin_uid, type, name, info, row_count, width, use_category,
		level_list, level_view, level_write, level_comment, level_download, point_view, point_write, point_comment, point_download)
		SELECT ?, group_uid, 1, ?, ?, '', 20, 1000, 1, 0, 0, 1, 1, 1, 0, 0, 0, 0 FROM {p}board ORDER BY uid LIMIT 1`, id, boardType, id)
	categoryUid := Exec(t, db, prefix, `INSERT INTO {p}board_category (board_uid, name) VALUES (?, 'open')`, boardUid)
	return boardUid, categoryUid
}
