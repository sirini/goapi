package models

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"sync/atomic"

	"github.com/sirini/goapi/internal/configs"
)

// 기억해 둔 행을 버릴 때를 알기 위해 바뀐 횟수를 세는 테이블.
// 쓰는 코드마다 알리게 하면 빠뜨리기 쉬우므로, 모든 쓰기가 지나가는 DB 연결에서 센다.
var tableVersions = map[Table]*atomic.Uint64{
	TABLE_USER:         {},
	TABLE_USER_BLOCK:   {},
	TABLE_USER_BADGE:   {},
	TABLE_BADGE:        {},
	TABLE_NOTI:         {},
	TABLE_POST:         {},
	TABLE_POST_HIT:     {},
	TABLE_POST_LIKE:    {},
	TABLE_COMMENT:      {},
	TABLE_COMMENT_LIKE: {},
	TABLE_FILE:         {},
	TABLE_POST_HASHTAG: {},
	TABLE_POST_ITEM:    {},
	TABLE_FILE_THUMB:   {},
	TABLE_BOARD:        {},
	TABLE_BOARD_CAT:    {},
	TABLE_SPOTLIGHT:    {},
}

// 실제 테이블이 아니라 글의 조회 수만 따로 세는 이름. 조회 수가 든 결과를 기억할 때 TABLE_POST와 함께 쓴다.
const TABLE_POST_HIT Table = "post.hit"

// 조회 수만 바꾸는 문장의 앞부분. 다른 열을 함께 바꾸면 안 된다.
const PostHitUpdate = "SET hit = hit + "

// 이 서버를 거친 변경이 있을 때마다 값이 커진다. 여러 테이블이면 하나만 바뀌어도 커진다.
// Open으로 연결한 DB가 아니면 변경을 알 수 없으므로 false를 돌려준다.
func TablesVersion(db *sql.DB, tables ...Table) (uint64, bool) {
	if db == nil {
		return 0, false
	}
	if _, ok := db.Driver().(trackingDriver); !ok {
		return 0, false
	}
	var version uint64
	for _, table := range tables {
		counter, ok := tableVersions[table]
		if !ok {
			return 0, false
		}
		version += counter.Load()
	}
	return version, true
}

type trackingDriver struct{ driver.Driver }

func (c statementConnector) Driver() driver.Driver { return trackingDriver{c.Connector.Driver()} }

// 문장에 이름이 나온 테이블. 읽기만 한 테이블이 섞여도 괜찮다. 한 번 더 읽을 뿐이다.
func touchedTables(query string) []Table {
	// 조회 수는 몇 초마다 바뀐다. 조회 수를 보여주지 않는 결과까지 버리지 않게 따로 센다.
	if strings.HasPrefix(query, "UPDATE "+configs.Env.Prefix+string(TABLE_POST)+" "+PostHitUpdate) {
		return []Table{TABLE_POST_HIT}
	}
	var touched []Table
	for table := range tableVersions {
		name := configs.Env.Prefix + string(table)
		for rest := query; ; {
			at := strings.Index(rest, name)
			if at < 0 {
				break
			}
			before, after := at == 0 || !isNameByte(rest[at-1]), at+len(name) == len(rest) || !isNameByte(rest[at+len(name)])
			if before && after {
				touched = append(touched, table)
				break
			}
			rest = rest[at+len(name):]
		}
	}
	return touched
}

func isNameByte(value byte) bool {
	return value == '_' || value >= '0' && value <= '9' || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

// 쓰기가 끝난 뒤에 센다. 묶음(트랜잭션) 안에서는 다른 연결이 아직 이전 값을 보므로 끝날 때 한 번 더 센다.
func (c *statementConn) wrote(tables []Table) {
	for _, table := range tables {
		tableVersions[table].Add(1)
	}
	if c.inTx {
		c.touched = append(c.touched, tables...)
	}
}

func (c *statementConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	tables := touchedTables(query)
	// 실패로 보고된 쓰기도 서버에서는 반영됐을 수 있다.
	defer c.wrote(tables)
	return c.mysqlConn.ExecContext(ctx, query, args)
}

func (c *statementConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	stmt, err := c.mysqlConn.PrepareContext(ctx, query)
	if err != nil || isSelect(query) {
		return stmt, err
	}
	if tables := touchedTables(query); len(tables) > 0 {
		return &writingStmt{Stmt: stmt, conn: c, tables: tables}, nil
	}
	return stmt, nil
}

func (c *statementConn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

func (c *statementConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	tx, err := c.mysqlConn.BeginTx(ctx, options)
	if err != nil {
		return nil, err
	}
	c.inTx, c.touched = true, nil
	return trackingTx{tx, c}, nil
}

type trackingTx struct {
	driver.Tx
	conn *statementConn
}

func (t trackingTx) finish() {
	t.conn.inTx = false
	t.conn.wrote(t.conn.touched)
	t.conn.touched = nil
}

func (t trackingTx) Commit() error {
	defer t.finish()
	return t.Tx.Commit()
}

func (t trackingTx) Rollback() error {
	defer t.finish()
	return t.Tx.Rollback()
}

// 직접 준비한 쓰기 문장. 실행할 때마다 센다.
type writingStmt struct {
	driver.Stmt
	conn   *statementConn
	tables []Table
}

func (s *writingStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	defer s.conn.wrote(s.tables)
	return s.Stmt.(driver.StmtExecContext).ExecContext(ctx, args)
}

func (s *writingStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, args)
}

func (s *writingStmt) CheckNamedValue(value *driver.NamedValue) error {
	return s.conn.CheckNamedValue(value)
}
