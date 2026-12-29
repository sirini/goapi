package models

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/sirini/goapi/internal/configs"
)

// 기억해 둔 행을 버릴 때를 알기 위해 바뀐 횟수를 세는 테이블.
// 쓰는 코드마다 알리게 하면 빠뜨리기 쉬우므로, 모든 쓰기가 지나가는 DB 연결에서 센다.
var tableVersions = map[Table]*writeCount{
	TABLE_USER:         {},
	TABLE_USER_POINT:   {},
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
	TABLE_POST_FIELD:   {},
	TABLE_POLL:         {},
	TABLE_BOARD_FIELD:  {},
}

type writeCount struct {
	all atomic.Uint64
	// 이미 있는 글 여럿에 영향을 줄 수 있는 쓰기. 새 글을 더하거나 글 하나만 바꾼 쓰기는 빠진다.
	wide atomic.Uint64
}

// 글 하나만 바꾼 쓰기의 순번. 어떤 글이 바뀌었는지 알면 다른 글에서 기억한 것은 버리지 않아도 된다.
var postWrites = struct {
	sync.Mutex
	seq, floor uint64
	posts      map[uint]uint64
}{posts: make(map[uint]uint64)}

const maxPostWrites = 10_000

func countPostWrite(postUid uint) {
	postWrites.Lock()
	defer postWrites.Unlock()
	postWrites.seq++
	if len(postWrites.posts) >= maxPostWrites {
		// 오래된 기록을 버리는 대신 모든 글이 방금 바뀐 것으로 본다.
		clear(postWrites.posts)
		postWrites.floor = postWrites.seq
	}
	postWrites.posts[postUid] = postWrites.seq
}

type onlyPostKey struct{}

// OnlyPost는 이 문장이 글 하나에 딸린 내용만 바꾼다고 알려 준다. 쓰기를 실행할 때 넘긴다.
func OnlyPost(postUid uint) context.Context {
	return context.WithValue(context.Background(), onlyPostKey{}, postUid)
}

// 실제 테이블이 아니라 글의 조회 수만 따로 세는 이름. 조회 수가 든 결과를 기억할 때 TABLE_POST와 함께 쓴다.
const TABLE_POST_HIT Table = "post.hit"

// 조회 수만 바꾸는 문장의 앞부분. 다른 열을 함께 바꾸면 안 된다.
const PostHitUpdate = "SET hit = hit + "

// 회원의 포인트만 따로 세는 이름. 글과 댓글을 쓸 때마다 바뀌지만 이름이나 프로필과는 관계없다.
const TABLE_USER_POINT Table = "user.point"

const UserPointUpdate = "SET point = point + "

// 이 서버를 거친 변경이 있을 때마다 값이 커진다. 여러 테이블이면 하나만 바뀌어도 커진다.
// Open으로 연결한 DB가 아니면 변경을 알 수 없으므로 false를 돌려준다.
func TablesVersion(db *sql.DB, tables ...Table) (uint64, bool) {
	return countWrites(db, tables, func(count *writeCount) uint64 { return count.all.Load() })
}

// 글 하나에 딸린 결과를 기억할 때 쓴다. 다른 글에만 있었던 변경으로는 커지지 않는다.
func PostVersion(db *sql.DB, postUid uint, tables ...Table) (uint64, bool) {
	version, ok := countWrites(db, tables, func(count *writeCount) uint64 { return count.wide.Load() })
	postWrites.Lock()
	defer postWrites.Unlock()
	return version + max(postWrites.floor, postWrites.posts[postUid]), ok
}

func countWrites(db *sql.DB, tables []Table, read func(count *writeCount) uint64) (uint64, bool) {
	if db == nil {
		return 0, false
	}
	if _, ok := db.Driver().(trackingDriver); !ok {
		return 0, false
	}
	var version uint64
	for _, table := range tables {
		count, ok := tableVersions[table]
		if !ok {
			return 0, false
		}
		version += read(count)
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
	if strings.HasPrefix(query, "UPDATE "+configs.Env.Prefix+string(TABLE_USER)+" "+UserPointUpdate) {
		return []Table{TABLE_USER_POINT}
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

type tableWrite struct {
	table Table
	// 새 글을 더했다. 이미 있는 글은 그대로다.
	added bool
	// 이 글만 바뀌었다. 0이면 알 수 없다.
	post uint
}

func (w tableWrite) count() {
	tableVersions[w.table].all.Add(1)
	if w.post > 0 {
		countPostWrite(w.post)
	} else if !w.added {
		tableVersions[w.table].wide.Add(1)
	}
}

func tableWrites(ctx context.Context, query string) []tableWrite {
	tables := touchedTables(query)
	if len(tables) == 0 {
		return nil
	}
	post, _ := ctx.Value(onlyPostKey{}).(uint)
	addsPost := strings.HasPrefix(query, "INSERT INTO "+configs.Env.Prefix+string(TABLE_POST)+" ") && !strings.Contains(query, "ON DUPLICATE")
	writes := make([]tableWrite, len(tables))
	for i, table := range tables {
		writes[i] = tableWrite{table: table, added: addsPost && table == TABLE_POST, post: post}
	}
	return writes
}

// 쓰기가 끝난 뒤에 센다. 묶음(트랜잭션) 안에서는 다른 연결이 아직 이전 값을 보므로 끝날 때 한 번 더 센다.
func (c *statementConn) wrote(writes []tableWrite, result driver.Result, err error) {
	if err == nil && result != nil {
		// 실제로 바뀐 행이 없으면 기억한 것도 그대로 맞다. 실패로 보고된 쓰기는 서버에서 반영됐을 수 있어 센다.
		if changed, err := result.RowsAffected(); err == nil && changed == 0 {
			return
		}
	}
	for _, write := range writes {
		write.count()
	}
	if c.inTx {
		c.touched = append(c.touched, writes...)
	}
}

func (c *statementConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	writes := tableWrites(ctx, query)
	result, err := c.mysqlConn.ExecContext(ctx, query, args)
	c.wrote(writes, result, err)
	return result, err
}

func (c *statementConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	stmt, err := c.mysqlConn.PrepareContext(ctx, query)
	if err != nil || isSelect(query) {
		return stmt, err
	}
	if writes := tableWrites(ctx, query); len(writes) > 0 {
		return &writingStmt{Stmt: stmt, conn: c, writes: writes}, nil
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
	t.conn.wrote(t.conn.touched, nil, nil)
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
	writes []tableWrite
}

func (s *writingStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	result, err := s.Stmt.(driver.StmtExecContext).ExecContext(ctx, args)
	s.conn.wrote(s.writes, result, err)
	return result, err
}

func (s *writingStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, args)
}

func (s *writingStmt) CheckNamedValue(value *driver.NamedValue) error {
	return s.conn.CheckNamedValue(value)
}
