// Package wordpress는 워드프레스 사이트를 새로 설치한 NUBO로 옮긴다(베타).
//
// 원본 DB와 uploads 폴더는 읽기만 한다. 순서는 internal/importer가 정한다.
//  1. 원본을 훑어 글과 댓글에 새 번호를 정하고 옮길 수 없는 것을 찾는다(plan.go).
//  2. 회원, 블로그, 글, 페이지, 쓰던 글, 댓글, 태그를 저장한다(write.go).
//     본문은 워드프레스가 화면에 그릴 때 하던 일을 미리 해서 NUBO 본문으로 바꾼다(body.go, tidy.go).
//  3. 본문 사진과 표지를 복사하고 작은 사진을 만든다(internal/importer).
package wordpress

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/importer"
)

// Options는 원본의 위치다. Path만 주면 나머지는 wp-config.php에서 읽는다.
type Options struct {
	Path     string
	Uploads  string
	Host     string
	Port     string
	Name     string
	User     string
	Password string
	Prefix   string
}

var (
	definePattern = regexp.MustCompile(`define\(\s*['"]([A-Z_]+)['"]\s*,\s*(?:'((?:\\.|[^'\\])*)'|"((?:\\.|[^"\\])*)")\s*\)`)
	prefixPattern = regexp.MustCompile(`(?m)^\s*\$table_prefix\s*=\s*['"]([^'"]*)['"]`)
	commentLine   = regexp.MustCompile(`(?m)^\s*(?://|#|\*).*$`)
)

// parseConfig는 wp-config.php를 실행하지 않고 글자로 적어 둔 값만 읽는다. 환경 변수로 정한 값은 나오지 않는다.
func parseConfig(php string) map[string]string {
	php = commentLine.ReplaceAllString(php, "")
	values := make(map[string]string)
	for _, match := range definePattern.FindAllStringSubmatch(php, -1) {
		value := strings.NewReplacer(`\\`, `\`, `\'`, `'`).Replace(match[2])
		if match[3] != "" {
			value = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, `$`).Replace(match[3])
		}
		if _, found := values[match[1]]; !found {
			values[match[1]] = value
		}
	}
	if prefix := prefixPattern.FindStringSubmatch(php); prefix != nil {
		values["table_prefix"] = prefix[1]
	}
	return values
}

// fill은 비어 있는 값을 wp-config.php에서 채운다.
func (o *Options) fill() error {
	if o.Path == "" && (o.Uploads == "" || o.Name == "") {
		return fmt.Errorf("워드프레스가 설치된 폴더를 알려 주세요. 예: goapi import-wordpress /var/www/wordpress")
	}
	if o.Uploads == "" {
		o.Uploads = filepath.Join(o.Path, "wp-content/uploads")
	}
	if info, err := os.Stat(o.Uploads); err != nil || !info.IsDir() {
		return fmt.Errorf("워드프레스의 사진 폴더를 읽을 수 없습니다: %s\n다른 곳에 있으면 --uploads로 알려 주세요", o.Uploads)
	}
	config := map[string]string{}
	// wp-config.php는 설치 폴더의 한 단계 위에 두기도 한다.
	for _, name := range []string{"wp-config.php", "../wp-config.php"} {
		if raw, err := os.ReadFile(filepath.Join(o.Path, name)); err == nil {
			config = parseConfig(string(raw))
			break
		}
	}
	importer.Fill(&o.Host, config["DB_HOST"], "localhost")
	importer.Fill(&o.Name, config["DB_NAME"])
	importer.Fill(&o.User, config["DB_USER"])
	importer.Fill(&o.Password, config["DB_PASSWORD"])
	importer.Fill(&o.Prefix, config["table_prefix"], "wp_")
	if o.Name == "" || o.User == "" {
		return fmt.Errorf("wp-config.php에서 DB의 이름과 사용자를 찾지 못했습니다. 환경 변수로 정하는 사이트라면 --db-host, --db-name, --db-user로 알려 주세요")
	}
	return importer.CheckPrefix(o.Prefix)
}

func openSource(options Options) (*importer.Source, error) {
	if err := options.fill(); err != nil {
		return nil, err
	}
	src, err := importer.Connect(importer.Address{Host: options.Host, Port: options.Port, Name: options.Name, User: options.User, Password: options.Password}, options.Prefix, options.Uploads)
	if err != nil {
		return nil, fmt.Errorf("워드프레스 DB에 접속하지 못했습니다: %w", err)
	}
	if err := checkTables(src); err != nil {
		_ = src.DB.Close()
		return nil, err
	}
	return src, nil
}

func checkTables(src *importer.Source) error {
	for _, name := range []string{"options", "posts", "postmeta", "comments", "users", "usermeta", "terms", "term_taxonomy", "term_relationships"} {
		if !src.Has(name) {
			return fmt.Errorf("워드프레스의 %s 표가 없습니다. 접두사(%s)가 맞는지, 워드프레스가 맞는지 확인해 주세요. 여러 사이트를 묶어 쓰는 워드프레스는 첫 사이트만 옮길 수 있습니다", src.Prefix+name, src.Prefix)
		}
	}
	return nil
}

// parseTime은 세계 표준시로 적힌 날짜를 읽는다. 쓰다 만 글처럼 비어 있으면 사이트의 시간으로 적힌 날짜를 쓴다.
func parseTime(utc, local string, zone *time.Location) int64 {
	for _, try := range []struct {
		value string
		zone  *time.Location
	}{{utc, time.UTC}, {local, zone}} {
		if parsed, err := time.ParseInLocation("2006-01-02 15:04:05", try.value, try.zone); err == nil && parsed.Unix() > 0 {
			return parsed.Unix()
		}
	}
	return 0
}
