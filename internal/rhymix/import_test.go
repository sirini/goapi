package rhymix

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const siteScript = `
CREATE TABLE rx_domains (domain_srl INT, is_default_domain CHAR(1), settings TEXT);
INSERT INTO rx_domains VALUES (0, 'Y', '{"title":"$user_lang->siteName"}');
CREATE TABLE rx_lang (name VARCHAR(100), lang_code VARCHAR(10), site_srl INT, value TEXT);
INSERT INTO rx_lang VALUES ('siteName', 'en', 0, 'Old Site'), ('siteName', 'ko', 0, '옛 사이트'), ('talk', 'ko', 0, '잡담');
CREATE TABLE rx_member (member_srl INT PRIMARY KEY, user_id VARCHAR(80), password VARCHAR(250), nick_name VARCHAR(40), email_address VARCHAR(80), is_admin CHAR(1), denied CHAR(1),
	status VARCHAR(20), regdate CHAR(14), last_login CHAR(14), limit_date CHAR(14));
INSERT INTO rx_member VALUES
	(4, 'boss', 'x', '운영자', 'boss@example.com', 'Y', 'N', 'APPROVED', '20100101000000', '20200101000000', NULL),
	(5, 'asker', 'c764943990745e16929664dee91cf99c11b12b33', '질문이', 'asker@example.com', 'N', 'N', 'APPROVED', '20100102000000', '20200101000000', NULL),
	(12345, 'staff', '$2y$04$QmDt8pesFjoY0HovxjxJ7.YFgf5Ju0vNjLc9OLGNNvfL9rceDG0Iq', '일꾼', 'staff@example.com', 'N', 'N', 'APPROVED', '20100103000000', '20200101000000', NULL),
	(7, 'bad', 'x', '차단', 'bad@example.com', 'N', 'Y', 'DENIED', '20100104000000', NULL, NULL),
	(8, 'second', 'kimsq$1$20100101000000', '부운영자', 'second@example.com', 'Y', 'N', 'APPROVED', '20100105000000', NULL, NULL);
CREATE TABLE rx_member_group (group_srl INT, list_order INT, title VARCHAR(80), is_default CHAR(1));
INSERT INTO rx_member_group VALUES (2, 2, '관리그룹', 'N'), (3, 3, '준회원', 'Y'), (6, 6, '정회원', 'N');
CREATE TABLE rx_member_group_member (group_srl INT, member_srl INT);
INSERT INTO rx_member_group_member VALUES (3, 5), (3, 12345), (6, 12345);
CREATE TABLE rx_point (member_srl INT, point INT);
INSERT INTO rx_point VALUES (4, 500), (5, 30);
CREATE TABLE rx_module_config (module VARCHAR(80), config LONGTEXT);
INSERT INTO rx_module_config VALUES ('point', 'O:8:"stdClass":4:{s:11:"able_module";s:1:"Y";s:15:"insert_document";s:2:"10";s:14:"insert_comment";i:5;s:13:"download_file";i:-5;}');
CREATE TABLE rx_module_part_config (module VARCHAR(80), module_srl INT, config LONGTEXT);
INSERT INTO rx_module_part_config VALUES ('point', 52, 'a:1:{s:15:"insert_document";i:7;}');
CREATE TABLE rx_modules (module_srl INT, module VARCHAR(80), mid VARCHAR(40), browser_title VARCHAR(250), skin VARCHAR(250));
INSERT INTO rx_modules VALUES (49, 'page', 'index', '첫 화면', ''), (51, 'board', 'free', '자유 &amp; 게시판', 'default'), (52, 'board', 'my-photo', '사진', 'default'),
	(53, 'board', 'staff', '일꾼 방', 'default'), (54, 'board', 'ask', '1:1 문의', 'default'), (55, 'board', 'odd', '섞인 권한', 'default');
CREATE TABLE rx_module_extra_vars (module_srl INT, name VARCHAR(80), value TEXT);
INSERT INTO rx_module_extra_vars VALUES (51, 'use_category', 'Y'), (51, 'list_count', '15'), (52, 'default_style', 'gallery'), (54, 'consultation', 'Y');
CREATE TABLE rx_module_grants (module_srl INT, name VARCHAR(20), group_srl INT);
INSERT INTO rx_module_grants VALUES (51, 'write_document', -1), (53, 'access', 6), (53, 'view', 6), (55, 'view', 3), (52, 'write_comment', -3);
CREATE TABLE rx_module_admins (module_srl INT, member_srl INT);
INSERT INTO rx_module_admins VALUES (51, 12345);
CREATE TABLE rx_document_categories (category_srl INT, module_srl INT, parent_srl INT, title VARCHAR(250), list_order INT);
INSERT INTO rx_document_categories VALUES (91, 51, 0, '$user_lang->talk', 1), (92, 51, 91, '날씨', 2);
CREATE TABLE rx_document_extra_keys (module_srl INT, var_idx INT, var_name VARCHAR(250), var_type VARCHAR(50), var_is_required CHAR(1), var_default TEXT, var_options TEXT, var_desc TEXT);
INSERT INTO rx_document_extra_keys VALUES (51, 1, '지역', 'select', 'Y', '서울,부산', NULL, '가까운 곳'), (51, 2, '연락처', 'tel', 'N', NULL, NULL, NULL), (51, 3, '서류', 'file', 'N', NULL, NULL, NULL);
CREATE TABLE rx_document_extra_vars (module_srl INT, document_srl INT, var_idx INT, lang_code VARCHAR(10), value LONGTEXT);
INSERT INTO rx_document_extra_vars VALUES (51, 102, 1, 'en', 'Seoul'), (51, 102, 1, 'ko', '서울'), (51, 102, 2, 'ko', '010|@|1234|@|5678'), (51, 102, -1, 'en', 'Title');
CREATE TABLE rx_documents (document_srl INT PRIMARY KEY, module_srl INT, category_srl INT DEFAULT 0, is_notice CHAR(1) DEFAULT 'N', title VARCHAR(250), content LONGTEXT, readed_count INT DEFAULT 3,
	member_srl INT, nick_name VARCHAR(80), regdate CHAR(14), status VARCHAR(20) DEFAULT 'PUBLIC', comment_status VARCHAR(20) DEFAULT 'ALLOW', tags TEXT);
INSERT INTO rx_documents (document_srl, module_srl, category_srl, is_notice, title, content, member_srl, nick_name, regdate, status, comment_status, tags) VALUES
	(101, 51, 91, 'Y', '공지 &amp; 알림', '<p>공지</p>', 4, '운영자', '20110101000000', 'PUBLIC', 'DENY', ''),
	(102, 51, 92, 'N', '공개 글', '<p>글 <img src="x.gif" editor_component="poll_maker" poll_srl="700" /></p>', 5, '질문이', '20110104000000', 'PUBLIC', 'ALLOW', '산책, 날씨 좋음,산책'),
	(103, 51, 0, 'N', '비밀 글', '<p>숨긴 글</p>', 5, '질문이', '20110103000000', 'SECRET', 'ALLOW', NULL),
	(104, 51, 0, 'N', '쓰다 만 글', '<p>임시</p>', 5, '질문이', '20110103000000', 'TEMP', 'ALLOW', NULL),
	(105, 51, 0, 'N', '익명 글', '<p>누구게</p>', -5, '익명_77', '20110105000000', 'PUBLIC', 'ALLOW', NULL),
	(106, 52, 0, 'N', '사진 글', '<p>설명<img src="/files/attach/images/52/106/a.png" alt="a" /></p><p><a href="/index.php?module=file&amp;act=procFileDownload&amp;file_srl=202">받기</a></p>', 5, '질문이', '20110106000000', 'PUBLIC', 'ALLOW', NULL),
	(107, 51, 0, 'N', '본문 사진', '<p><img src="https://old.example.com/files/attach/images/51/107/b.png" /></p>', 99, '지워진이', '20110107000000', 'PUBLIC', 'ALLOW', NULL),
	(108, 54, 0, 'N', '문의합니다', '<p>상담</p>', 5, '질문이', '20110108000000', 'PUBLIC', 'ALLOW', NULL),
	(109, 53, 0, 'N', '일꾼만', '<p>안쪽 이야기</p>', 12345, '일꾼', '20110109000000', 'PUBLIC', 'ALLOW', NULL),
	(110, 49, 0, 'N', '페이지', '<p>페이지</p>', 4, '운영자', '20110109000000', 'PUBLIC', 'ALLOW', NULL),
	(111, 51, 0, 'N', '손님 글', '<p>지나가다</p>', 0, '길손', 'bad', 'PUBLIC', 'ALLOW', NULL);
CREATE TABLE rx_document_aliases (alias_srl INT, module_srl INT, document_srl INT, alias_title VARCHAR(180));
INSERT INTO rx_document_aliases VALUES (900, 51, 102, '공개-글');
CREATE TABLE rx_comments (comment_srl INT PRIMARY KEY, document_srl INT, parent_srl INT DEFAULT 0, is_secret CHAR(1) DEFAULT 'N', content LONGTEXT, member_srl INT, nick_name VARCHAR(80), regdate CHAR(14), status INT DEFAULT 1);
INSERT INTO rx_comments (comment_srl, document_srl, parent_srl, is_secret, content, member_srl, nick_name, regdate, status) VALUES
	(301, 102, 0, 'N', '<p>첫 댓글</p>', 12345, '일꾼', '20110201000000', 1),
	(302, 102, 301, 'Y', '<p>숨긴 답글</p>', 7, '차단', '20110202000000', 1),
	(303, 102, 301, 'N', '', 5, '질문이', '20110203000000', 7),
	(304, 102, 303, 'N', '<p>더 깊은 답글</p>', 5, '질문이', '20110204000000', 1),
	(305, 102, 0, 'N', '', 5, '질문이', '20110205000000', 7),
	(306, 102, 999, 'N', '<p>부모 없는 답글</p>', -5, '익명_12', '20110206000000', 1),
	(307, 104, 0, 'N', '<p>임시 글의 댓글</p>', 5, '질문이', '20110207000000', 1),
	(308, 106, 0, 'N', '<p>사진 댓글</p>', 5, '질문이', '20110208000000', 1);
CREATE TABLE rx_files (file_srl INT, module_srl INT DEFAULT 51, upload_target_srl INT, source_filename VARCHAR(250), uploaded_filename VARCHAR(250), isvalid CHAR(1), cover_image CHAR(1) DEFAULT 'N');
INSERT INTO rx_files (file_srl, upload_target_srl, source_filename, uploaded_filename, isvalid, cover_image) VALUES (201, 106, '한글 사진.png', './files/attach/images/52/106/a.png', 'Y', 'N'), (202, 106, '자료.zip', './files/attach/binaries/52/106/z', 'Y', 'N'), (203, 106, '표지.png', './files/attach/images/52/106/c.png', 'Y', 'Y'),
	(204, 107, 'b.png', './files/attach/images/51/107/b.png', 'Y', 'N'), (205, 107, 'lost.png', './files/attach/images/51/107/lost.png', 'Y', 'N'), (206, 107, 'never.png', './files/attach/images/51/107/b.png', 'N', 'N'),
	(207, 107, 'away.png', 'https://bucket.example.com/away.png', 'Y', 'N'), (208, 308, 'd.png', './files/attach/images/52/308/d.png', 'Y', 'N');
CREATE TABLE rx_document_voted_log (document_srl INT, member_srl INT, point INT, regdate CHAR(14));
INSERT INTO rx_document_voted_log VALUES (102, 12345, 1, '20110105000000'), (102, 0, 1, '20110105000000'), (102, 7, -1, '20110105000000');
CREATE TABLE rx_comment_voted_log (comment_srl INT, member_srl INT, point INT, regdate CHAR(14));
INSERT INTO rx_comment_voted_log VALUES (301, 5, 1, '20110205000000'), (305, 5, 1, '20110205000000');
CREATE TABLE rx_member_message (message_srl INT, sender_srl INT, receiver_srl INT, message_type CHAR(1), title VARCHAR(250), content TEXT, regdate CHAR(14), readed_date CHAR(14));
INSERT INTO rx_member_message VALUES (1, 12345, 5, 'S', '안녕', '<p>반가워요</p><p>또 봐요</p>', '20120101000000', NULL), (2, 12345, 5, 'R', '안녕', '<p>반가워요</p><p>또 봐요</p>', '20120101000000', NULL);
CREATE TABLE rx_member_scrap_folders (folder_srl INT, member_srl INT, name VARCHAR(250));
INSERT INTO rx_member_scrap_folders VALUES (801, 5, '/DEFAULT/'), (802, 5, '나중에 볼 글');
CREATE TABLE rx_member_scrap (member_srl INT, document_srl INT, folder_srl INT, regdate CHAR(14));
INSERT INTO rx_member_scrap VALUES (5, 101, 801, '20120102000000'), (5, 102, 802, '20120102000000'), (5, 104, 802, '20120102000000');
CREATE TABLE rx_poll (poll_srl INT, stop_date CHAR(14), regdate CHAR(14));
INSERT INTO rx_poll VALUES (700, '20300131', '20110104000000');
CREATE TABLE rx_poll_title (poll_srl INT, poll_index_srl INT, title VARCHAR(250), checkcount INT);
INSERT INTO rx_poll_title VALUES (700, 701, '어디가 좋아요?', 1), (700, 702, '언제가 좋아요?', 1);
CREATE TABLE rx_poll_item (poll_item_srl INT, poll_srl INT, poll_index_srl INT, title VARCHAR(250), poll_count INT);
INSERT INTO rx_poll_item VALUES (711, 700, 701, '산', 5), (712, 700, 701, '바다', 2), (713, 700, 702, '아침', 4), (714, 700, 702, '저녁', 3);
CREATE TABLE rx_poll_log (poll_srl INT, member_srl INT, regdate CHAR(14), poll_item VARCHAR(250));
INSERT INTO rx_poll_log VALUES (700, 12345, '20110105000000', '711,713'), (700, 0, '20110105000000', '712'), (700, 5, '20110105000000', NULL);`

func makeSite(t *testing.T) *importer.Source {
	t.Helper()
	parsed, err := mysql.ParseDSN(os.Getenv("NUBO_COMMUNITY_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%s_rx_%d", parsed.DBName, time.Now().UnixNano())
	parsed.DBName = ""
	server, err := sql.Open("mysql", parsed.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.Exec("CREATE DATABASE " + name + " CHARACTER SET utf8mb4"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = server.Exec("DROP DATABASE " + name); _ = server.Close() })
	parsed.DBName, parsed.MultiStatements = name, true
	db, err := sql.Open("mysql", parsed.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(siteScript); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	picture := func(relative string) {
		var buffer bytes.Buffer
		if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 40, 30))); err != nil {
			t.Fatal(err)
		}
		put(t, root, relative, buffer.Bytes())
	}
	picture("files/attach/images/52/106/a.png")
	picture("files/attach/images/52/106/c.png")
	picture("files/attach/images/51/107/b.png")
	picture("files/attach/images/52/308/d.png")
	picture("files/member_extra_info/profile_image/345/012/12345.png")
	put(t, root, "files/attach/binaries/52/106/z", []byte("zip"))
	put(t, root, "files/member_extra_info/signature/005/5.signature.php", []byte("<?php if(!defined(\"__XE__\")) exit();?><p>서명 <b>한 줄</b></p>"))

	src := &importer.Source{DB: db, Prefix: "rx_", DataDir: root}
	if err := errors.Join(src.LoadColumns(), checkTables(src)); err != nil {
		t.Fatal(err)
	}
	return src
}

func put(t *testing.T, root, relative string, content []byte) {
	t.Helper()
	target := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func yes() bool { return true }

func plain(src *importer.Source, rep *importer.Report) (importer.Site, error) { return look(src, rep) }

func TestImportMovesASite(t *testing.T) {
	db, prefix := testdb.Open(t)
	src := makeSite(t)
	previous := configs.Env.UploadDir
	configs.Env.UploadDir = t.TempDir()
	t.Cleanup(func() { configs.Env.UploadDir = previous })

	text := func(query string, args ...any) string {
		t.Helper()
		var value sql.NullString
		if err := db.QueryRow(testdb.Q(prefix, query), args...).Scan(&value); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return value.String
	}
	count := func(query string, args ...any) int { t.Helper(); return testdb.Count(t, db, prefix, query, args...) }
	same := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}

	if err := importer.Import(product, src, nil, prefix, &importer.Report{}, 2, yes, plain); err != nil || count("SELECT COUNT(*) FROM {p}user") != 1 {
		t.Fatalf("a check changed the site: %v", err)
	}
	var log bytes.Buffer
	if err := importer.Import(product, src, db, prefix, &importer.Report{Log: &log}, 2, yes, plain); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if _, err := look(src, &importer.Report{}, "none"); err == nil {
		t.Error("an unknown --gallery board was accepted")
	}
	if site, err := look(src, &importer.Report{}, "free"); err != nil || site.(*plan).boards[0].kind != models.BOARD_GALLERY {
		t.Errorf("--gallery was ignored: %v", err)
	}
	member := func(name string) uint { t.Helper(); return uint(count("SELECT uid FROM {p}user WHERE name = ?", name)) }
	post := func(title string) uint {
		t.Helper()
		return uint(count("SELECT uid FROM {p}post WHERE title = ?", title))
	}

	t.Run("회원", func(t *testing.T) {
		same("members", text("SELECT GROUP_CONCAT(CONCAT_WS('|', name, level, point, signature, blocked, profile LIKE '/upload/profile/%') ORDER BY uid) FROM {p}user"),
			"운영자|9|500||0|0,질문이|1|30|서명 한 줄|0|0,차단|1|0||1|0,부운영자|9|0||0|0,일꾼|2|0||0|1,지워진이|0|0||1|0,손님|0|0||1|0")
		same("site name", fmt.Sprint(strings.Contains(log.String(), "사이트: 옛 사이트"), strings.Contains(log.String(), "알 수 없는 회원 1명")), "true true")
		auth := services.NewService(repositories.NewRepository(db)).Auth
		for _, login := range []string{"asker", "staff"} {
			// 로그인 요청이 하는 일을 끝까지 한다. 예전 방식이면 지금 방식으로 바꾼 다음 들어간다.
			id := auth.FindImportedId(login)
			user, stored := auth.GetUserAndHash(id)
			matched, legacy := utils.MatchPassword(stored, "비밀 a1!")
			if matched && legacy {
				stored = "$2y$04$QmDt8pesFjoY0HovxjxJ7.YFgf5Ju0vNjLc9OLGNNvfL9rceDG0Iq"
				if err := auth.ChangeHashForPassword(user.Uid, stored); err != nil {
					t.Fatal(err)
				}
			}
			if !matched || auth.Signin(id, stored, "").Uid != user.Uid {
				t.Errorf("%s cannot sign in", login)
			}
		}
	})

	t.Run("게시판", func(t *testing.T) {
		same("boards", text("SELECT GROUP_CONCAT(CONCAT_WS('|', id, name, type, level_list, level_view, level_write, level_comment, point_write, point_comment, point_download, row_count) ORDER BY uid SEPARATOR ',') FROM {p}board WHERE id IN ('free', 'my_photo', 'staff', 'ask', 'odd')"),
			strings.Join([]string{"free|자유 &amp; 게시판|0|0|0|1|1|10|5|-5|15", "my_photo|사진|1|0|0|1|9|7|5|-5|20", "staff|일꾼 방|0|2|2|2|2|10|5|-5|20", "ask|1:1 문의|0|0|0|1|1|10|5|-5|20", "odd|섞인 권한|0|0|9|1|9|10|5|-5|20"}, ","))
		same("categories", text("SELECT GROUP_CONCAT(c.name ORDER BY c.uid) FROM {p}board_category c JOIN {p}board b ON b.uid = c.board_uid WHERE b.id = 'free'"), "잡담,잡담 / 날씨,기타")
		same("manager", text("SELECT u.name FROM {p}board b JOIN {p}user u ON u.uid = b.admin_uid WHERE b.id = 'free'"), "일꾼")
		if !strings.Contains(log.String(), "odd의 그룹 권한은") {
			t.Error("the locked board was not reported")
		}
	})

	t.Run("글", func(t *testing.T) {
		same("order", text("SELECT GROUP_CONCAT(CONCAT(title, status, comments_closed) ORDER BY uid SEPARATOR ',') FROM {p}post"),
			"공지 &amp; 알림11,비밀 글20,공개 글00,익명 글00,사진 글00,본문 사진00,문의합니다20,일꾼만00,손님 글00")
		same("anonymous", text("SELECT CONCAT(u.name, p.content) FROM {p}post p JOIN {p}user u ON u.uid = p.user_uid WHERE p.title = '익명 글'"), "손님<p><strong>익명_77</strong> (익명)</p><p>누구게</p>")
		same("guest", text("SELECT content FROM {p}post WHERE title = '손님 글'"), "<p><strong>길손</strong> (비회원)</p><p>지나가다</p>")
		same("category", text("SELECT c.name FROM {p}post p JOIN {p}board_category c ON c.uid = p.category_uid WHERE p.title = '공개 글'"), "잡담 / 날씨")
		same("fields", text("SELECT GROUP_CONCAT(CONCAT_WS('|', f.name, f.kind, f.options, f.hint, f.required, v.value) ORDER BY f.sort) FROM {p}board_field f LEFT JOIN {p}post_field v ON v.field_uid = f.uid AND v.post_uid = ?", post("공개 글")),
			`지역|select|["서울","부산"]|가까운 곳|1|서울,연락처|text|[]||0|010-1234-5678`)
		same("tags", text("SELECT GROUP_CONCAT(CONCAT(h.name, h.used) ORDER BY h.uid) FROM {p}post_hashtag t JOIN {p}hashtag h ON h.uid = t.hashtag_uid WHERE t.post_uid = ?", post("공개 글")), "산책1,날씨좋음1")
	})

	t.Run("투표", func(t *testing.T) {
		same("question", text("SELECT CONCAT_WS('|', question, max_choices, FROM_UNIXTIME(ends / 1000 + 32400 - TIMESTAMPDIFF(SECOND, UTC_TIMESTAMP(), NOW()), '%Y-%m-%d %H:%i:%s')) FROM {p}poll WHERE post_uid = ?", post("공개 글")), "어디가 좋아요?|1|2030-01-31 23:59:59")
		same("choices", text("SELECT GROUP_CONCAT(CONCAT(c.label, c.imported, '+', (SELECT COUNT(*) FROM {p}poll_vote v WHERE v.choice_uid = c.uid)) ORDER BY c.uid) FROM {p}poll_choice c WHERE c.post_uid = ?", post("공개 글")), "산4+1,바다2+0")
		same("left over", text("SELECT content FROM {p}post WHERE title = '공개 글'"), "<p>글 </p><p><strong>투표: 언제가 좋아요?</strong></p><ul><li>아침 (4표)</li><li>저녁 (3표)</li></ul>")
	})

	t.Run("댓글", func(t *testing.T) {
		same("thread", text(`SELECT GROUP_CONCAT(CONCAT(REGEXP_REPLACE(c.content, '<[^>]+>', ''), ':', u.name, ':', c.depth, ':', c.status, ':', COALESCE(REGEXP_REPLACE(p.content, '<[^>]+>', ''), '-')) ORDER BY c.uid SEPARATOR ',')
			FROM {p}comment c JOIN {p}user u ON u.uid = c.user_uid LEFT JOIN {p}comment p ON p.uid = c.parent_uid WHERE c.post_uid = ?`, post("공개 글")),
			"첫 댓글:일꾼:0:0:-,숨긴 답글:차단:1:2:첫 댓글,삭제된 댓글입니다.:손님:1:0:첫 댓글,더 깊은 답글:질문이:2:0:삭제된 댓글입니다.,익명_12 (익명)부모 없는 답글:손님:0:0:-")
		if got := count("SELECT COUNT(DISTINCT reply_uid) FROM {p}comment WHERE post_uid = ?", post("공개 글")); got != 2 {
			t.Errorf("threads: %d", got)
		}
		if got := text("SELECT content FROM {p}comment WHERE post_uid = ?", post("사진 글")); !strings.Contains(got, `<img src="/upload/images/2011/02/08/`) {
			t.Errorf("comment photo: %s", got)
		}
		if !strings.Contains(log.String(), "달린 댓글 1개는 옮기지") {
			t.Error("the orphan comment was not reported")
		}
	})

	t.Run("파일", func(t *testing.T) {
		// 갤러리의 사진은 첨부에만 두고, 대표 사진이 맨 앞에 온다.
		same("gallery files", text("SELECT GROUP_CONCAT(name ORDER BY uid) FROM {p}file WHERE post_uid = ?", post("사진 글")), "표지.png,한글 사진.png,자료.zip")
		content := text("SELECT content FROM {p}post WHERE title = '사진 글'")
		if zip := text("SELECT path FROM {p}file WHERE name = '자료.zip'"); strings.Contains(content, "<img") || !strings.Contains(content, `<a href="`+zip+`"`) {
			t.Errorf("gallery content: %s", content)
		}
		// 게시판의 본문 사진은 본문에만 둔다. 없는 파일과 다른 서버의 파일은 기록에 남긴다.
		if got := text("SELECT content FROM {p}post WHERE title = '본문 사진'"); !strings.HasPrefix(got, `<p><img src="/upload/images/2011/01/07/`) || count("SELECT COUNT(*) FROM {p}file WHERE post_uid = ?", post("본문 사진")) != 0 {
			t.Errorf("inline: %s", got)
		}
		if !strings.Contains(log.String(), "lost.png") || !strings.Contains(log.String(), "bucket.example.com") {
			t.Error("missing files were not reported")
		}
		if got := count("SELECT COUNT(*) FROM {p}file_thumbnail"); got != 2 {
			t.Errorf("thumbnails: %d", got)
		}
		rows, err := db.Query(testdb.Q(prefix, "SELECT path FROM {p}file UNION SELECT path FROM {p}image UNION SELECT profile FROM {p}user WHERE profile <> ''"))
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var address string
			if err := rows.Scan(&address); err != nil {
				t.Fatal(err)
			}
			real, err := utils.UploadFilePath(address)
			if err == nil {
				_, err = os.Stat(real)
			}
			if err != nil {
				t.Error(err)
			}
		}
	})

	t.Run("추천, 쪽지, 스크랩, 옛 주소", func(t *testing.T) {
		same("likes", fmt.Sprint(count("SELECT COUNT(*) FROM {p}post_like"), count("SELECT COUNT(*) FROM {p}comment_like")), "1 1")
		same("message", text("SELECT GROUP_CONCAT(message) FROM {p}chat"), "안녕\n반가워요\n또 봐요")
		same("scraps", text("SELECT GROUP_CONCAT(CONCAT(p.title, COALESCE(f.name, '-')) ORDER BY p.uid) FROM {p}post_scrap s JOIN {p}post p ON p.uid = s.post_uid LEFT JOIN {p}scrap_folder f ON f.uid = s.folder_uid"), "공지 &amp; 알림-,공개 글나중에 볼 글")
		home := services.NewService(repositories.NewRepository(db)).Home
		for _, item := range []struct {
			board string
			id    uint
			slug  string
			title string
			want  string
		}{{"free", 102, "", "공개 글", "free"}, {"", 106, "", "사진 글", "my_photo"}, {"moved", 103, "", "비밀 글", "free"}, {"free", 0, "공개-글", "공개 글", "free"}} {
			if found, ok := home.FindImportedPost(item.board, item.id, item.slug); !ok || found.BoardId != item.want || found.PostUid != post(item.title) {
				t.Errorf("old address %+v: %+v %v", item, found, ok)
			}
		}
		for board, want := range map[string]string{"my-photo": "my_photo", "free": "free", "index": ""} {
			if found, ok := home.FindImportedPost(board, 0, ""); found.BoardId != want || ok != (want != "") {
				t.Errorf("old board %s: %+v %v", board, found, ok)
			}
		}
	})

	t.Run("닫힌 게시판은 새지 않는다", func(t *testing.T) {
		service := services.NewService(repositories.NewRepository(db))
		for _, item := range []struct {
			board, title string
			readers      []uint
		}{{"staff", "일꾼만", []uint{1, member("일꾼")}}, {"ask", "문의합니다", []uint{1, member("질문이")}}, {"free", "비밀 글", []uint{1, member("질문이"), member("일꾼")}}} {
			board := uint(count("SELECT uid FROM {p}board WHERE id = ?", item.board))
			for _, user := range []uint{0, 1, member("질문이"), member("일꾼")} {
				view, err := service.Board.GetViewItem(models.BoardViewParam{BoardUid: board, PostUid: post(item.title), UserUid: user})
				allowed := false
				for _, reader := range item.readers {
					allowed = allowed || reader == user
				}
				body := text("SELECT content FROM {p}post WHERE title = ?", item.title)
				if got := err == nil && view.Post.Content == body; got != allowed {
					t.Errorf("%s: user %d reads = %v, want %v (%d %q)", item.board, user, got, allowed, view.Post.Status, view.Post.Content)
				}
				if shown := err == nil && strings.Contains(fmt.Sprintf("%+v", view), item.title); shown && !allowed {
					t.Errorf("%s: user %d sees the title", item.board, user)
				}
			}
		}
	})

	if err := importer.Import(product, src, db, prefix, &importer.Report{}, 2, yes, plain); err == nil {
		t.Error("a second import must be refused")
	}
}
