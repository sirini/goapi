// Package gnuboard는 그누보드5 사이트를 새로 설치한 NUBO로 옮긴다(베타).
//
// 원본 DB와 data 폴더는 읽기만 한다. 순서는 네 단계다.
//  1. 원본을 훑어 글과 댓글에 새 번호를 정하고 옮길 수 없는 것을 찾는다(plan.go).
//  2. 회원, 게시판, 글, 댓글, 추천, 쪽지를 저장한다(write.go, body.go).
//  3. 첨부 파일과 본문 사진을 복사하고 작은 사진을 만든다(internal/importer). 중단하면 이어서 할 수 있다.
//  4. 결과를 알린다.
package gnuboard

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/importer"
)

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
	return importer.CheckPrefix(o.Prefix)
}

func openSource(options Options) (*importer.Source, error) {
	if err := options.fill(); err != nil {
		return nil, err
	}
	src, err := importer.Connect(importer.Address{Host: options.Host, Port: options.Port, Name: options.Name, User: options.User, Password: options.Password}, options.Prefix, options.DataDir)
	if err != nil {
		return nil, fmt.Errorf("그누보드 DB에 접속하지 못했습니다: %w", err)
	}
	if err := checkTables(src); err != nil {
		_ = src.DB.Close()
		return nil, err
	}
	return src, nil
}

func checkTables(src *importer.Source) error {
	for _, name := range []string{"config", "member", "group", "board", "board_file"} {
		if !src.Has(name) {
			return fmt.Errorf("그누보드5의 %s 표가 없습니다. 접두사(%s)가 맞는지, 그누보드5가 맞는지 확인해 주세요", src.Prefix+name, src.Prefix)
		}
	}
	if !src.HasColumn("member", "mb_nick") {
		return fmt.Errorf("그누보드5의 회원 표가 아닙니다. 그누보드4는 옮길 수 없습니다")
	}
	return nil
}

// parseTime은 '0000-00-00 00:00:00'처럼 날짜가 아닌 값에 0을 돌려준다.
func parseTime(value string) int64 {
	parsed, err := time.ParseInLocation("2006-01-02 15:04:05", value, importer.Seoul)
	if err != nil || parsed.Unix() < 0 {
		return 0
	}
	return parsed.Unix()
}
