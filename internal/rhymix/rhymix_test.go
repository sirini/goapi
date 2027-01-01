package rhymix

import (
	"testing"

	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/pkg/models"
	htmlnode "golang.org/x/net/html"
)

func TestParseConfigReadsOnlyTheMasterDatabase(t *testing.T) {
	values := parseConfig("<?php\nreturn array(\n\t'config_version' => '2.0',\n\t'db' => array(\n\t\t'master' => array(\n\t\t\t'type' => 'mysql',\n\t\t\t'host' => 'localhost',\n\t\t\t'port' => 3307,\n" +
		"\t\t\t'user' => 'me',\n\t\t\t'pass' => 'a\\'b\\\\c)',\n\t\t\t'database' => 'my_db',\n\t\t\t'prefix' => 'xe_',\n\t\t\t'engine' => NULL,\n\t\t),\n\t),\n\t'ftp' => array('user' => 'ftp', 'pass' => 'no'),\n);")
	for key, want := range map[string]string{"host": "localhost", "port": "3307", "user": "me", "pass": `a'b\c)`, "database": "my_db", "prefix": "xe_", "engine": ""} {
		if values[key] != want {
			t.Errorf("%s = %q, want %q", key, values[key], want)
		}
	}
	if parseConfig("<?php $db_info = 1;") != nil {
		t.Error("a file without a master database was accepted")
	}
}

func TestUnserializeReadsSettings(t *testing.T) {
	values, _ := importer.Unserialize(`O:8:"stdClass":4:{s:11:"able_module";s:1:"Y";s:15:"insert_document";s:2:"10";s:13:"download_file";i:-5;s:3:"이";a:1:{i:1;N;}}`).(map[string]any)
	if number, ok := importer.PHPInt(values["insert_document"]); !ok || number != 10 || values["able_module"] != "Y" {
		t.Errorf("%v", values)
	}
	if number, _ := importer.PHPInt(values["download_file"]); number != -5 {
		t.Errorf("%v", values)
	}
	for _, broken := range []string{"", "s:99:\"a\";", "a:1:{", "a:1:{i:0;", "O:-1:\"\":0:{}", "x", "i:", "a:3:{i:1;i:1;}", `s:2:"가`} {
		if importer.Unserialize(broken) != nil {
			t.Errorf("%q was read", broken)
		}
	}
}

func TestLevelsNeverLetAnotherGroupIn(t *testing.T) {
	const beginner, regular, staff, friends = 3, 4, 2, 9
	groups := []int{staff, beginner, regular, friends}
	only := func(list ...int) *grant {
		g := &grant{}
		for _, group := range list {
			g.add(group)
		}
		return g
	}
	grants := []*grant{only(0), only(-1), only(regular, staff), only(staff), only(friends), only(-3), only(-4), {}, only(beginner, regular, staff, friends)}
	levels := rankGroups(groups, map[int]bool{beginner: true}, grants)
	if levels[beginner] != 1 || levels[staff] <= levels[regular] {
		t.Fatalf("levels: %v", levels)
	}
	for i, g := range grants {
		level, exact := g.levelFor(levels, levelGuest)
		allowed := map[int]bool{}
		for _, group := range g.groups {
			allowed[group] = true
		}
		for group, at := range levels {
			if len(g.groups) > 0 && at >= level && !allowed[group] {
				t.Errorf("grant %d: group %d gets in at level %d", i, group, level)
			}
			if exact && allowed[group] && at < level {
				t.Errorf("grant %d: group %d is shut out but reported as exact", i, group)
			}
		}
	}
	for i, want := range map[int]int{0: 0, 1: 1, 5: 9, 6: 9, 7: 0, 8: 1} {
		if level, _ := grants[i].levelFor(levels, levelGuest); level != want {
			t.Errorf("grant %d: level %d, want %d", i, level, want)
		}
	}
	if _, exact := grants[6].levelFor(levels, 0); exact {
		t.Error("a guests-only permission cannot be exact")
	}
}

func TestAttachPathStaysInsideTheFolder(t *testing.T) {
	for address, want := range map[string]string{
		"./files/attach/images/51/123/a%20b.jpg":                   "files/attach/images/51/123/a b.jpg",
		"https://old.example.com/xe/files/attach/images/1/a.jpg?1": "files/attach/images/1/a.jpg",
		"files/attach/binaries/1/x.zip":                            "files/attach/binaries/1/x.zip",
		"/files/config/config.php":                                 "",
		"/files/attach/../config/config.php":                       "",
		"/files/attach/%2e%2e/config/config.php":                   "",
		"/myfiles/attach/a.jpg":                                    "",
		"https://bucket.example.com/a.jpg":                         "",
		"javascript:/files/attach/a.jpg":                           "",
	} {
		if got := attachPath(address); got != want {
			t.Errorf("attachPath(%q) = %q, want %q", address, got, want)
		}
	}
	for address, want := range map[string]string{
		"/index.php?module=file&act=procFileDownload&file_srl=12&sid=ab": "12",
		"https://old.example.com/files/download/34/key/a.zip":            "34",
		"/files/download/link/56/abc/a.zip":                              "56",
		"/index.php?file_srl=12":                                         "",
	} {
		if got := fileNumber(address); got != want {
			t.Errorf("fileNumber(%q) = %q, want %q", address, got, want)
		}
	}
}

func TestComponentsBecomeOrdinaryTags(t *testing.T) {
	var polls []string
	body := &importer.Body{Component: func(node *htmlnode.Node) bool { return component(node, &polls) }}
	for content, want := range map[string]string{
		`<p>앞</p><img src="x.gif" editor_component="poll_maker" poll_srl="77" />`:                                `<p>앞</p>`,
		`<img editor_component="multimedia_link" multimedia_src="https://youtu.be/dQw4w9WgXcQ" />`:               `<iframe src="https://www.youtube.com/embed/dQw4w9WgXcQ" width="640" height="360" allowfullscreen=""></iframe>`,
		`<img editor_component="multimedia_link" multimedia_src="https://a.example/b.mp4" />`:                    `<a href="https://a.example/b.mp4" target="_blank">동영상 보기</a>`,
		`<img editor_component="image_gallery" images_list="https://a.example/1.jpg https://a.example/2.jpg" />`: `<div><img src="https://a.example/1.jpg"/><img src="https://a.example/2.jpg"/></div>`,
	} {
		if got := body.Rewrite(content); got != want {
			t.Errorf("%s:\n got %s\nwant %s", content, got, want)
		}
	}
	if len(polls) != 1 || polls[0] != "77" {
		t.Errorf("polls: %v", polls)
	}
}

func TestFieldValues(t *testing.T) {
	for _, item := range []struct{ kind, own, raw, want string }{
		{models.FIELD_TEXT, "tel", "010|@|1234|@|5678", "010-1234-5678"},
		{models.FIELD_TEXT, "kr_zip", `["04524","서울 중구","1층"]`, "04524 서울 중구 1층"},
		{models.FIELD_CHECKBOX, "checkbox", "모임|@|장터 &amp; 나눔", "모임\n장터 &amp; 나눔"},
		{models.FIELD_SELECT, "radio", "서울", "서울"},
		{models.FIELD_DATE, "date", "20260131", "2026-01-31"},
		{models.FIELD_URL, "homepage", "example.com/a?b=1", "http://example.com/a?b=1"},
		{models.FIELD_URL, "homepage", "javascript:alert(1)", ""},
		{models.FIELD_TEXT, "text", `<b>"굵게"</b>`, "&lt;b&gt;&quot;굵게&quot;&lt;/b&gt;"},
		{models.FIELD_TEXT, "text", "  ", ""},
	} {
		if got := fieldValue(field{kind: item.kind, own: item.own}, item.raw); got != item.want {
			t.Errorf("%s %q = %q, want %q", item.own, item.raw, got, item.want)
		}
	}
}

func TestNumberPath(t *testing.T) {
	for srl, want := range map[string]string{"4": "004/", "12345": "345/012/", "1234567": "567/234/001/", "x": ""} {
		if got := numberPath(srl); got != want {
			t.Errorf("%s: %s", srl, got)
		}
	}
}
