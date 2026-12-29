// Package rhymix는 라이믹스 2 사이트를 새로 설치한 NUBO로 옮긴다(베타).
//
// 원본 DB와 files 폴더는 읽기만 한다. 순서는 internal/importer가 정한다.
//  1. 원본을 훑어 글과 댓글에 새 번호를 정하고 옮길 수 없는 것을 찾는다(plan.go, grant.go).
//  2. 회원, 게시판, 글, 댓글과 그에 딸린 것을 저장한다(write.go, extra.go, body.go).
//  3. 첨부 파일과 본문 사진을 복사하고 작은 사진을 만든다(internal/importer).
package rhymix

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/importer"
)

// Options는 원본의 위치다. Path만 주면 나머지는 files/config/config.php에서 읽는다.
type Options struct {
	Path     string
	Host     string
	Port     string
	Name     string
	User     string
	Password string
	Prefix   string
}

var (
	masterPattern = regexp.MustCompile(`'master'\s*=>\s*(?:array\s*\(|\[)`)
	entryPattern  = regexp.MustCompile(`'([a-z_]+)'\s*=>\s*(?:'((?:\\.|[^'\\])*)'|([0-9]+)|(?i:null))\s*,?`)
	zonePattern   = regexp.MustCompile(`'internal_timezone'\s*=>\s*(-?[0-9]+)`)
)

// parseConfig는 config.php를 실행하지 않고 DB 접속 정보만 읽는다.
func parseConfig(php string) map[string]string {
	at := masterPattern.FindStringIndex(php)
	if at == nil {
		return nil
	}
	values := make(map[string]string)
	unescape := strings.NewReplacer(`\\`, `\`, `\'`, `'`)
	rest := php[at[1]:]
	for {
		rest = strings.TrimLeft(rest, " \t\r\n")
		match := entryPattern.FindStringSubmatchIndex(rest)
		if match == nil || match[0] != 0 {
			return values
		}
		key := rest[match[2]:match[3]]
		switch {
		case match[4] >= 0:
			values[key] = unescape.Replace(rest[match[4]:match[5]])
		case match[6] >= 0:
			values[key] = rest[match[6]:match[7]]
		}
		rest = rest[match[1]:]
	}
}

// fill은 비어 있는 값을 config.php에서 채운다.
func (o *Options) fill() error {
	if o.Path == "" {
		return fmt.Errorf("라이믹스가 설치된 폴더를 알려 주세요. 예: goapi import-rhymix /var/www/rhymix")
	}
	if info, err := os.Stat(filepath.Join(o.Path, "files")); err != nil || !info.IsDir() {
		return fmt.Errorf("라이믹스의 files 폴더를 읽을 수 없습니다: %s", filepath.Join(o.Path, "files"))
	}
	raw, err := os.ReadFile(filepath.Join(o.Path, "files/config/config.php"))
	if err != nil && o.Name == "" {
		return fmt.Errorf("files/config/config.php를 읽을 수 없습니다. 라이믹스 2가 맞는지 확인하거나 --db-host, --db-name, --db-user로 접속 정보를 직접 알려 주세요: %w", err)
	}
	if zone := zonePattern.FindSubmatch(raw); zone != nil {
		seconds, _ := strconv.Atoi(string(zone[1]))
		siteZone = time.FixedZone("site", seconds)
	}
	config := parseConfig(string(raw))
	// 옮겨 온 DB의 주소를 직접 적었으면 설정에 남은 옛 포트를 쓰지 않는다.
	if o.Host == "" {
		importer.Fill(&o.Port, config["port"])
	}
	importer.Fill(&o.Host, config["host"], "localhost")
	importer.Fill(&o.Name, config["database"])
	importer.Fill(&o.User, config["user"])
	importer.Fill(&o.Password, config["pass"])
	importer.Fill(&o.Prefix, config["prefix"], "rx_")
	if o.Host == "localhost" && o.Port == "3306" {
		o.Port = "" // PHP의 localhost는 소켓이다
	}
	if o.Name == "" || o.User == "" {
		return fmt.Errorf("라이믹스 DB의 이름과 사용자를 찾지 못했습니다. --db-name과 --db-user로 알려 주세요")
	}
	return importer.CheckPrefix(o.Prefix)
}

func openSource(options Options) (*importer.Source, error) {
	if err := options.fill(); err != nil {
		return nil, err
	}
	src, err := importer.Connect(importer.Address{Host: options.Host, Port: options.Port, Name: options.Name, User: options.User, Password: options.Password}, options.Prefix, options.Path)
	if err != nil {
		return nil, fmt.Errorf("라이믹스 DB에 접속하지 못했습니다: %w", err)
	}
	if err := checkTables(src); err != nil {
		_ = src.DB.Close()
		return nil, err
	}
	return src, nil
}

func checkTables(src *importer.Source) error {
	for _, name := range []string{"member", "modules", "documents", "comments", "files"} {
		if !src.Has(name) {
			return fmt.Errorf("라이믹스의 %s 표가 없습니다. 접두사(%s)가 맞는지, 라이믹스가 맞는지 확인해 주세요", src.Prefix+name, src.Prefix)
		}
	}
	if !src.HasColumn("documents", "status") || !src.HasColumn("member", "nick_name") {
		return fmt.Errorf("라이믹스 2의 표가 아닙니다. 오래된 XE는 먼저 라이믹스로 올린 다음 옮겨 주세요")
	}
	return nil
}

// siteZone은 라이믹스가 날짜를 저장할 때 쓴 시간이다. 설정에 따라 다르며 보통 한국 시간이다.
var siteZone = importer.Seoul

// parseTime은 20260131235959 형식을 읽는다. 날짜가 아니면 0이다.
func parseTime(value string) int64 {
	if len(value) == 8 {
		value += "000000"
	}
	parsed, err := time.ParseInLocation("20060102150405", value, siteZone)
	if err != nil || parsed.Unix() < 0 {
		return 0
	}
	return parsed.Unix()
}
