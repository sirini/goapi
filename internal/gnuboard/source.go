// Package gnuboard는 그누보드5 사이트를 새로 설치한 NUBO로 옮긴다(베타).
//
// 원본 DB와 data 폴더는 읽기만 한다. 순서는 네 단계다.
//  1. 원본을 훑어 글과 댓글에 새 번호를 정하고 옮길 수 없는 것을 찾는다(plan.go).
//  2. 회원, 게시판, 글, 댓글, 추천, 쪽지를 저장한다(write.go, body.go).
//  3. 첨부 파일과 본문 사진을 복사하고 작은 사진을 만든다(files.go). 중단하면 이어서 할 수 있다.
//  4. 결과를 알린다(report.go).
package gnuboard

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// 그누보드는 서버 위치와 무관하게 한국 시간으로 날짜를 저장한다.
var seoul = time.FixedZone("KST", 9*60*60)

var tableNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// Options는 원본의 위치다. Path만 주면 나머지는 data/dbconfig.php에서 읽는다.
type Options struct {
	Path     string
	DataDir  string
	Host     string
	Port     string
	Name     string
	User     string
	Password string
	Prefix   string
}

type source struct {
	db      *sql.DB
	prefix  string
	dataDir string
	columns map[string]map[string]bool
}

var definePattern = regexp.MustCompile(`(?m)^\s*define\(\s*['"](G5_[A-Z_]+)['"]\s*,\s*'((?:\\.|[^'\\])*)'\s*\)|^\s*define\(\s*['"](G5_[A-Z_]+)['"]\s*,\s*"((?:\\.|[^"\\])*)"\s*\)`)

// parseConfig는 dbconfig.php를 실행하지 않고 접속 정보만 읽는다.
func parseConfig(php string) map[string]string {
	unescape := strings.NewReplacer(`\\`, `\`, `\'`, `'`)
	values := make(map[string]string)
	for _, match := range definePattern.FindAllStringSubmatch(php, -1) {
		if match[1] != "" {
			values[match[1]] = unescape.Replace(match[2])
		} else {
			values[match[3]] = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, `$`).Replace(match[4])
		}
	}
	return values
}

// fill은 비어 있는 값을 dbconfig.php에서 채운다.
func (o *Options) fill() error {
	if o.DataDir == "" {
		if o.Path == "" {
			return fmt.Errorf("그누보드가 설치된 폴더를 알려 주세요. 예: goapi import-gnuboard5 /var/www/gnuboard5")
		}
		o.DataDir = filepath.Join(o.Path, "data")
	}
	if info, err := os.Stat(o.DataDir); err != nil || !info.IsDir() {
		return fmt.Errorf("그누보드의 data 폴더를 읽을 수 없습니다: %s", o.DataDir)
	}
	config := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(o.DataDir, "dbconfig.php")); err == nil {
		config = parseConfig(string(raw))
	} else if o.Name == "" {
		return fmt.Errorf("data/dbconfig.php를 읽을 수 없습니다. --db-host, --db-name, --db-user로 접속 정보를 직접 알려 주세요: %w", err)
	}
	for _, field := range []struct {
		target *string
		key    string
		ifNone string
	}{
		{&o.Host, "G5_MYSQL_HOST", "localhost"},
		{&o.Name, "G5_MYSQL_DB", ""},
		{&o.User, "G5_MYSQL_USER", ""},
		{&o.Password, "G5_MYSQL_PASSWORD", ""},
		{&o.Prefix, "G5_TABLE_PREFIX", "g5_"},
	} {
		if *field.target == "" {
			*field.target = config[field.key]
		}
		if *field.target == "" {
			*field.target = field.ifNone
		}
	}
	if o.Name == "" || o.User == "" {
		return fmt.Errorf("그누보드 DB의 이름과 사용자를 찾지 못했습니다. --db-name과 --db-user로 알려 주세요")
	}
	if !tableNamePattern.MatchString(o.Prefix) {
		return fmt.Errorf("테이블 접두사에는 영문, 숫자, 밑줄만 쓸 수 있습니다: %q", o.Prefix)
	}
	return nil
}

// addresses는 시도할 접속 방법이다. PHP의 localhost는 소켓을 뜻하므로 소켓도 찾아본다.
func (o *Options) addresses() [][2]string {
	host, port := o.Host, o.Port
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
		if _, err := os.Stat(socket); err == nil && o.Port == "" {
			list = append(list, [2]string{"unix", socket})
		}
	}
	return append(list, [2]string{"tcp", "127.0.0.1:" + port})
}

func openSource(options Options) (*source, error) {
	if err := options.fill(); err != nil {
		return nil, err
	}
	var lastErr error
	for _, address := range options.addresses() {
		config := mysql.NewConfig()
		config.User, config.Passwd, config.DBName = options.User, options.Password, options.Name
		config.Net, config.Addr = address[0], address[1]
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
		src := &source{db: db, prefix: options.Prefix, dataDir: options.DataDir}
		if err := src.loadColumns(); err != nil {
			_ = db.Close()
			return nil, err
		}
		return src, nil
	}
	return nil, fmt.Errorf("그누보드 DB에 접속하지 못했습니다: %w", lastErr)
}

func (s *source) loadColumns() error {
	rows, err := s.db.Query("SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = DATABASE()")
	if err != nil {
		return err
	}
	defer rows.Close()
	s.columns = make(map[string]map[string]bool)
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return err
		}
		if s.columns[table] == nil {
			s.columns[table] = make(map[string]bool)
		}
		s.columns[table][column] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, name := range []string{"config", "member", "group", "board", "board_file"} {
		if s.columns[s.prefix+name] == nil {
			return fmt.Errorf("그누보드5의 %s 표가 없습니다. 접두사(%s)가 맞는지, 그누보드5가 맞는지 확인해 주세요", s.prefix+name, s.prefix)
		}
	}
	if !s.columns[s.prefix+"member"]["mb_nick"] {
		return fmt.Errorf("그누보드5의 회원 표가 아닙니다. 그누보드4는 옮길 수 없습니다")
	}
	return nil
}

func (s *source) table(name string) string { return "`" + s.prefix + name + "`" }

func (s *source) has(table string) bool { return s.columns[s.prefix+table] != nil }

// pick은 버전에 따라 없을 수 있는 칸을 빈 값으로 바꿔 읽는다.
func (s *source) pick(table string, columns ...string) string {
	list := make([]string, len(columns))
	for i, column := range columns {
		if s.columns[s.prefix+table][column] {
			list[i] = "COALESCE(`" + column + "`, '')"
		} else {
			list[i] = "''"
		}
	}
	return strings.Join(list, ", ")
}

func (s *source) count(table, where string) int {
	if !s.has(table) {
		return 0
	}
	var count int
	query := "SELECT COUNT(*) FROM " + s.table(table)
	if where != "" {
		query += " WHERE " + where
	}
	_ = s.db.QueryRow(query).Scan(&count)
	return count
}

// parseTime은 '0000-00-00 00:00:00'처럼 날짜가 아닌 값에 0을 돌려준다.
func parseTime(value string) int64 {
	parsed, err := time.ParseInLocation("2006-01-02 15:04:05", value, seoul)
	if err != nil || parsed.Unix() < 0 {
		return 0
	}
	return parsed.Unix()
}
