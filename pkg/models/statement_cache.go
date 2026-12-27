package models

import (
	"container/list"
	"context"
	"database/sql/driver"
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"
)

const (
	// 연결마다 준비해 두는 조회문 수. MySQL 서버 전체의 한도는 기본 16,382개다.
	maxPreparedPerConn = 64
	// 한 번 쓰고 마는 조회문까지 준비하면 오히려 느리므로 같은 연결에서 두 번째 쓸 때 준비한다.
	defaultPrepareAt = 2
	maxSeenPerConn   = 256
)

var errNoPreparedQuery = errors.New("prepared query is not available")

// 자주 쓰는 SELECT를 연결마다 준비해 두고 다시 쓴다. MySQL이 같은 문장을 매번 해석하지 않는다.
// 준비하지 못하면 원래 방식(값을 끼워 넣은 문장을 한 번에 보내기)으로 조회한다.
type statementConnector struct {
	driver.Connector
	prepareAt int
}

// NewStatementConnector의 prepareAt은 같은 연결에서 같은 문장을 몇 번째 쓸 때 준비할지 정한다(1이면 처음부터).
func NewStatementConnector(dsn string, prepareAt int) (driver.Connector, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	return statementConnector{connector, prepareAt}, nil
}

func (c statementConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	inner, ok := conn.(mysqlConn)
	if !ok {
		return conn, nil
	}
	return newStatementConn(inner, c.prepareAt), nil
}

// go-sql-driver의 연결이 제공하는 기능. 하나라도 빠지면 database/sql의 동작이 달라지므로 모두 그대로 넘긴다.
type mysqlConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.NamedValueChecker
	driver.Pinger
	driver.QueryerContext
	driver.SessionResetter
	driver.Validator
}

type preparedStatement struct {
	query string
	stmt  driver.Stmt
}

// database/sql은 한 연결을 한 번에 하나의 작업에만 쓰므로 잠금이 필요 없다.
type statementConn struct {
	mysqlConn
	prepared map[string]*list.Element
	recent   *list.List
	seen     map[string]int
	// 이 횟수째 쓸 때 준비한다
	prepareAt int
	inTx      bool
	touched   []tableWrite
}

func newStatementConn(inner mysqlConn, prepareAt int) *statementConn {
	return &statementConn{
		mysqlConn: inner, prepareAt: prepareAt,
		prepared: map[string]*list.Element{}, recent: list.New(), seen: map[string]int{},
	}
}

func (c *statementConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if len(args) > 0 && isSelect(query) {
		rows, err := c.queryPrepared(ctx, query, args)
		if !errors.Is(err, errNoPreparedQuery) {
			return rows, err
		}
	}
	return c.mysqlConn.QueryContext(ctx, query, args)
}

func (c *statementConn) queryPrepared(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	element, ok := c.prepared[query]
	if !ok {
		if used := c.seen[query] + 1; used < c.prepareAt {
			if len(c.seen) >= maxSeenPerConn {
				clear(c.seen)
			}
			c.seen[query] = used
			return nil, errNoPreparedQuery
		}
		stmt, err := c.PrepareContext(ctx, query)
		if err != nil {
			// 서버의 준비 한도를 넘었거나 준비할 수 없는 문장이다. 끊긴 연결이면 원래 방식도 같은 오류를 낸다.
			delete(c.seen, query)
			return nil, errNoPreparedQuery
		}
		delete(c.seen, query)
		if c.recent.Len() >= maxPreparedPerConn {
			oldest := c.recent.Remove(c.recent.Back()).(*preparedStatement)
			delete(c.prepared, oldest.query)
			_ = oldest.stmt.Close()
		}
		element = c.recent.PushFront(&preparedStatement{query: query, stmt: stmt})
		c.prepared[query] = element
	}
	c.recent.MoveToFront(element)
	stmt, ok := element.Value.(*preparedStatement).stmt.(driver.StmtQueryContext)
	if !ok {
		return nil, errNoPreparedQuery
	}
	return stmt.QueryContext(ctx, args)
}

// 잠금을 거는 조회도 문장은 같으므로 준비해도 된다.
func isSelect(query string) bool {
	query = strings.TrimLeft(query, " \t\r\n")
	return len(query) >= 6 && strings.EqualFold(query[:6], "SELECT")
}
