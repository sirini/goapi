// Package importer는 다른 프로그램으로 만든 사이트를 새로 설치한 NUBO로 옮길 때 함께 쓰는 것들이다.
//
// 그누보드5(internal/gnuboard), 라이믹스(internal/rhymix), 워드프레스(internal/wordpress)가 쓴다. 원본의 DB와 파일은 읽기만 한다.
package importer

import (
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Seoul은 예전 사이트들이 날짜를 저장할 때 쓴 시간이다. 서버 위치와 무관하게 한국 시간이다.
var Seoul = time.FixedZone("KST", 9*60*60)

// TableName은 접두사나 게시판 이름으로 쓸 수 있는 글자다.
var TableName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// Address는 원본 DB의 접속 정보다.
type Address struct {
	Host, Port, Name, User, Password string
}

// Source는 원본 사이트의 DB와 파일이 있는 폴더다.
type Source struct {
	DB      *sql.DB
	Prefix  string
	DataDir string
	Columns map[string]map[string]bool
}

// ways는 시도할 접속 방법이다. PHP의 localhost는 소켓을 뜻하므로 소켓도 찾아본다.
func (a Address) ways() [][2]string {
	host, port := a.Host, a.Port
	if name, rest, found := strings.Cut(host, ":"); found && port == "" {
		if strings.HasPrefix(rest, "/") {
			return [][2]string{{"unix", rest}}
		}
		host, port = name, rest
	}
	if port == "" {
		port = "3306"
	}
	if host != "localhost" {
		return [][2]string{{"tcp", host + ":" + port}}
	}
	list := [][2]string{}
	for _, socket := range []string{"/var/run/mysqld/mysqld.sock", "/var/lib/mysql/mysql.sock", "/tmp/mysql.sock"} {
		if _, err := os.Stat(socket); err == nil && a.Port == "" {
			list = append(list, [2]string{"unix", socket})
		}
	}
	return append(list, [2]string{"tcp", "127.0.0.1:" + port})
}

// Connect는 되는 방법이 나올 때까지 차례로 접속해 본다.
func Connect(address Address, prefix, dataDir string) (*Source, error) {
	var lastErr error
	for _, way := range address.ways() {
		config := mysql.NewConfig()
		config.User, config.Passwd, config.DBName = address.User, address.Password, address.Name
		config.Net, config.Addr = way[0], way[1]
		config.Params = map[string]string{"charset": "utf8mb4"}
		config.InterpolateParams = true
		config.Timeout = 10 * time.Second
		db, err := sql.Open("mysql", config.FormatDSN())
		if err != nil {
			return nil, err
		}
		if err := db.Ping(); err != nil {
			lastErr = err
			_ = db.Close()
			continue
		}
		src := &Source{DB: db, Prefix: prefix, DataDir: dataDir}
		if err := src.LoadColumns(); err != nil {
			_ = db.Close()
			return nil, err
		}
		return src, nil
	}
	return nil, lastErr
}

// LoadColumns는 원본에 어떤 표와 칸이 있는지 읽는다. 버전마다 다르다.
func (s *Source) LoadColumns() error {
	rows, err := s.DB.Query("SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = DATABASE()")
	if err != nil {
		return err
	}
	defer rows.Close()
	s.Columns = make(map[string]map[string]bool)
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return err
		}
		if s.Columns[table] == nil {
			s.Columns[table] = make(map[string]bool)
		}
		s.Columns[table][column] = true
	}
	return rows.Err()
}

// Table은 접두사를 붙인 표 이름이다.
func (s *Source) Table(name string) string { return "`" + s.Prefix + name + "`" }

// Has는 표가 있는지 알려 준다.
func (s *Source) Has(table string) bool { return s.Columns[s.Prefix+table] != nil }

// HasColumn은 표에 칸이 있는지 알려 준다.
func (s *Source) HasColumn(table, column string) bool { return s.Columns[s.Prefix+table][column] }

// Pick은 버전에 따라 없을 수 있는 칸을 빈 값으로 바꿔 읽는다.
func (s *Source) Pick(table string, columns ...string) string {
	list := make([]string, len(columns))
	for i, column := range columns {
		if s.HasColumn(table, column) {
			list[i] = "COALESCE(`" + column + "`, '')"
		} else {
			list[i] = "''"
		}
	}
	return strings.Join(list, ", ")
}

// Count는 화면에 알릴 개수다. 표가 없으면 0이다.
func (s *Source) Count(table, where string) int {
	if !s.Has(table) {
		return 0
	}
	var count int
	query := "SELECT COUNT(*) FROM " + s.Table(table)
	if where != "" {
		query += " WHERE " + where
	}
	_ = s.DB.QueryRow(query).Scan(&count)
	return count
}

// Each는 한 줄씩 읽는다. 표가 없으면 아무 일도 하지 않는다.
func (s *Source) Each(table, query string, scan func(row func(...any) error) error, args ...any) error {
	if !s.Has(table) {
		return nil
	}
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Fill은 비어 있는 값을 차례로 채운다.
func Fill(target *string, values ...string) {
	for _, value := range values {
		if *target == "" {
			*target = value
		}
	}
}

// CheckPrefix는 접두사가 SQL에 그대로 넣어도 되는 이름인지 확인한다.
func CheckPrefix(prefix string) error {
	if prefix != "" && !TableName.MatchString(prefix) {
		return fmt.Errorf("테이블 접두사에는 영문, 숫자, 밑줄만 쓸 수 있습니다: %q", prefix)
	}
	return nil
}
