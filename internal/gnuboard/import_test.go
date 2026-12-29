package gnuboard

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/color"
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

const writeColumns = `wr_id INT PRIMARY KEY, wr_num INT, wr_reply VARCHAR(10) DEFAULT '', wr_parent INT, wr_is_comment TINYINT DEFAULT 0, wr_comment INT DEFAULT 0,
	wr_comment_reply VARCHAR(5) DEFAULT '', ca_name VARCHAR(255) DEFAULT '', wr_option SET('html1','html2','secret','mail') DEFAULT '', wr_subject VARCHAR(255) DEFAULT '',
	wr_content TEXT, wr_seo_title VARCHAR(255) DEFAULT '', wr_link1 TEXT, wr_link2 TEXT, wr_hit INT DEFAULT 0, mb_id VARCHAR(20) DEFAULT '', wr_name VARCHAR(255) DEFAULT '',
	wr_datetime DATETIME`

// makeSite는 버전 차이가 드러나도록 일부 칸이 없는 작은 그누보드를 만든다.
func makeSite(t *testing.T) *importer.Source {
	t.Helper()
	parsed, err := mysql.ParseDSN(os.Getenv("NUBO_COMMUNITY_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%s_g5_%d", parsed.DBName, time.Now().UnixNano())
	parsed.DBName = ""
	parsed.Params = map[string]string{"sql_mode": "''"}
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
	hash := "sha256:12000:QUJDREVGR0hJSktMTU5PUFFSU1RVVldY:T+xZFrRxyT2ZdulvgzXswRBdoN1nQv/8"
	script := `
CREATE TABLE g5_config (cf_title VARCHAR(255), cf_admin VARCHAR(100), cf_use_point TINYINT, cf_bbs_rewrite TINYINT);
INSERT INTO g5_config VALUES ('옛 사이트', 'boss', 1, 2);
CREATE TABLE g5_member (mb_no INT PRIMARY KEY AUTO_INCREMENT, mb_id VARCHAR(20), mb_password VARCHAR(255), mb_nick VARCHAR(255), mb_email VARCHAR(255), mb_signature TEXT,
	mb_level TINYINT, mb_point INT, mb_datetime DATETIME, mb_today_login DATETIME, mb_leave_date VARCHAR(8), mb_intercept_date VARCHAR(8));
INSERT INTO g5_member (mb_id, mb_password, mb_nick, mb_email, mb_signature, mb_level, mb_point, mb_datetime, mb_today_login, mb_leave_date, mb_intercept_date) VALUES
	('boss', 'x', '운영자', 'boss@example.com', '', 10, 500, '2010-01-01 00:00:00', '2020-01-01 00:00:00', '', ''),
	('Asker', '` + hash + `', '질문이', 'asker@example.com', '<b>서명</b>', 2, -30, '2010-01-02 00:00:00', '2020-01-01 00:00:00', '', ''),
	('twin', '*2470C0C06DEE42FD1618BB99005ADCA2EC9D1E19', '질문이', 'ASKER@example.com', '', 3, 70, '2010-01-03 00:00:00', '2012-01-01 00:00:00', '', ''),
	('nomail', '5d2e19393cc5ef67', '무메일', '', '', 2, 0, '0000-00-00 00:00:00', '0000-00-00 00:00:00', '', ''),
	('gone', 'x', '떠난이', 'gone@example.com', '', 2, 0, '2010-01-04 00:00:00', '2010-01-04 00:00:00', '20150101', ''),
	('bad', 'x', '차단', 'bad@example.com', '', 2, 0, '2010-01-04 00:00:00', '2010-01-04 00:00:00', '', '20150101');
CREATE TABLE g5_group (gr_id VARCHAR(10), gr_subject VARCHAR(255), gr_admin VARCHAR(255), gr_use_access TINYINT);
INSERT INTO g5_group VALUES ('open', '열린', 'twin', 0), ('club', '닫힌', '', 1);
CREATE TABLE g5_board (bo_table VARCHAR(20), gr_id VARCHAR(255), bo_subject VARCHAR(255), bo_admin VARCHAR(255), bo_skin VARCHAR(255), bo_category_list TEXT, bo_use_category TINYINT,
	bo_list_level TINYINT, bo_read_level TINYINT, bo_write_level TINYINT, bo_comment_level TINYINT, bo_download_level TINYINT,
	bo_read_point INT, bo_write_point INT, bo_comment_point INT, bo_download_point INT, bo_page_rows INT, bo_notice TEXT);
INSERT INTO g5_board VALUES
	('free', 'open', '자유 & 게시판', '', 'theme/basic', '잡담|질문', 1, 1, 1, 2, 2, 2, -1, 5, 2, -20, 15, '1,3'),
	('photo', 'open', '사진', '', 'theme/gallery', '', 0, 1, 1, 2, 2, 1, 0, 0, 0, 0, 15, ''),
	('club1', 'club', '우리끼리', '', 'basic', '', 0, 1, 1, 2, 2, 1, 0, 0, 0, 0, 15, ''),
	('broken', 'open', '표 없음', '', 'basic', '', 0, 1, 1, 2, 2, 1, 0, 0, 0, 0, 15, '');
CREATE TABLE g5_write_free (` + writeColumns + `); CREATE TABLE g5_write_photo (` + writeColumns + `); CREATE TABLE g5_write_club1 (` + writeColumns + `);
INSERT INTO g5_write_free (wr_id, wr_num, wr_reply, wr_parent, ca_name, wr_option, wr_subject, wr_content, wr_seo_title, wr_link1, mb_id, wr_name, wr_datetime) VALUES
	(1, -1, '', 1, '잡담', 'html1', '공지', '<p>공지</p>', '공지', '', 'boss', '운영자', '2011-01-01 00:00:00'),
	(2, -2, '', 2, '질문', 'secret', '비밀 질문', '물어볼 것', '비밀-질문', '', 'asker', '질문이', '2011-01-03 00:00:00'),
	(3, -2, 'A', 3, '질문', 'secret,html1', 'Re: 비밀 질문', '<p>비밀 답</p>', '', '', 'boss', '운영자', '2011-01-05 00:00:00'),
	(4, -4, '', 4, '없어진 분류', '', '공개 글', '<b>글자</b>', '', 'example.com/x', 'asker', '질문이', '2011-01-04 00:00:00'),
	(5, -4, 'A', 5, '', '', 'Re: 공개 글', '공개 답', '', '', 'ghost', '지워진이', '2011-01-06 00:00:00'),
	(6, -4, 'AA', 6, '', '', 'Re: Re: 공개 글', '또 답', '', '', '', '길손', '2011-01-07 00:00:00');
INSERT INTO g5_write_free (wr_id, wr_num, wr_parent, wr_is_comment, wr_comment, wr_comment_reply, wr_option, wr_content, mb_id, wr_name, wr_datetime) VALUES
	(10, -4, 4, 1, 1, '', '', '첫 댓글', 'twin', '', '2011-02-01 00:00:00'),
	(11, -4, 4, 1, 1, 'A', 'secret', '숨긴 답글', 'bad', '', '2011-02-02 00:00:00'),
	(12, -4, 4, 1, 1, 'B', '', '둘째 답글', '', '길손', '2011-02-03 00:00:00'),
	(13, -4, 4, 1, 1, 'BA', '', '더 깊은 답글', 'asker', '', '2011-02-04 00:00:00'),
	(14, -4, 4, 1, 2, 'AB', '', '부모가 지워진 답글', 'asker', '', '2011-02-05 00:00:00'),
	(15, -2, 3, 1, 1, '', 'secret', '답변에 단 댓글', 'asker', '', '2011-02-06 00:00:00'),
	(16, -9, 999, 1, 1, '', '', '글이 없는 댓글', 'asker', '', '2011-02-07 00:00:00');
INSERT INTO g5_write_photo (wr_id, wr_num, wr_parent, wr_option, wr_subject, wr_content, mb_id, wr_datetime) VALUES
	(1, -1, 1, 'html1', '첨부 사진', '<p>{이미지:1} 설명</p>', 'asker', '2011-01-02 00:00:00'),
	(2, -2, 2, 'html1', '본문 사진', '<p>앞<img src="http://old.example.com/data/editor/1101/in.png">뒤<img src="/data/editor/1101/lost.png"></p>', 'twin', '2011-01-08 00:00:00');
INSERT INTO g5_write_club1 (wr_id, wr_num, wr_parent, wr_subject, wr_content, mb_id, wr_datetime) VALUES (1, -1, 1, '회원끼리', '비공개', 'asker', '0000-00-00 00:00:00');
CREATE TABLE g5_board_file (bo_table VARCHAR(20), wr_id INT, bf_no INT, bf_source VARCHAR(255), bf_file VARCHAR(255), bf_content TEXT);
INSERT INTO g5_board_file VALUES ('photo', 1, 0, '한글 사진.png', 'a.png', '설명'), ('photo', 1, 1, 'b.png', 'b.png', ''), ('photo', 1, 2, 'lost.png', 'lost.png', ''),
	('free', 3, 0, '답변서.txt', 'answer.txt', ''), ('free', 4, 0, 'page.html', 'page.html', '');
CREATE TABLE g5_board_good (bg_id INT PRIMARY KEY AUTO_INCREMENT, bo_table VARCHAR(20), wr_id INT, mb_id VARCHAR(20), bg_flag VARCHAR(255), bg_datetime DATETIME);
INSERT INTO g5_board_good (bo_table, wr_id, mb_id, bg_flag, bg_datetime) VALUES ('free', 4, 'twin', 'good', '2011-01-05 00:00:00'), ('free', 4, 'twin', 'good', '2011-01-05 00:00:00'),
	('free', 10, 'asker', 'good', '2011-02-05 00:00:00'), ('free', 4, 'asker', 'nogood', '2011-01-05 00:00:00');
CREATE TABLE g5_memo (me_id INT PRIMARY KEY, me_recv_mb_id VARCHAR(20), me_send_mb_id VARCHAR(20), me_send_datetime DATETIME, me_read_datetime DATETIME, me_memo TEXT, me_type ENUM('send','recv'));
INSERT INTO g5_memo VALUES (1, 'asker', 'twin', '2012-01-01 00:00:00', '0000-00-00 00:00:00', '안녕 <b>', 'recv'), (2, 'asker', 'twin', '2012-01-01 00:00:00', '0000-00-00 00:00:00', '안녕 <b>', 'send');`
	if _, err := db.Exec(script); err != nil {
		t.Fatal(err)
	}

	data := t.TempDir()
	picture := func(relative string) {
		canvas := image.NewRGBA(image.Rect(0, 0, 40, 30))
		canvas.Set(1, 1, color.White)
		var buffer bytes.Buffer
		if err := png.Encode(&buffer, canvas); err != nil {
			t.Fatal(err)
		}
		put(t, data, relative, buffer.Bytes())
	}
	picture("file/photo/a.png")
	picture("file/photo/b.png")
	picture("editor/1101/in.png")
	picture("member_image/tw/twin.gif")
	put(t, data, "file/free/answer.txt", []byte("answer"))
	put(t, data, "file/free/page.html", []byte("<script>"))

	src := &importer.Source{DB: db, Prefix: "g5_", DataDir: data}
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

func TestImportMovesASite(t *testing.T) {
	db, prefix := testdb.Open(t)
	src := makeSite(t)
	previous := configs.Env.UploadDir
	configs.Env.UploadDir = t.TempDir()
	t.Cleanup(func() { configs.Env.UploadDir = previous })

	text := func(query string, args ...any) string {
		t.Helper()
		var value string
		if err := db.QueryRow(testdb.Q(prefix, query), args...).Scan(&value); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return value
	}
	count := func(query string, args ...any) int { t.Helper(); return testdb.Count(t, db, prefix, query, args...) }

	// 확인만 하면 아무것도 바뀌지 않는다.
	if err := importer.Import(product, src, nil, prefix, &importer.Report{}, 2, yes, look); err != nil {
		t.Fatal(err)
	}
	if err := importer.Import(product, src, db, prefix, &importer.Report{}, 2, func() bool { return false }, look); err != nil || count("SELECT COUNT(*) FROM {p}user") != 1 {
		t.Fatalf("declined import changed the site: %v", err)
	}

	var log bytes.Buffer
	if err := importer.Import(product, src, db, prefix, &importer.Report{Log: &log}, 2, yes, look); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}

	t.Run("회원", func(t *testing.T) {
		if got := text("SELECT CONCAT(id, '|', name, '|', level, '|', point) FROM {p}user WHERE uid = 1"); got != "admin@example.com|운영자|9|500" {
			t.Errorf("admin: %s", got)
		}
		if got := text("SELECT CONCAT(name, '|', level, '|', point, '|', signature) FROM {p}user WHERE id = 'asker@example.com'"); got != "질문이|1|0|서명" {
			t.Errorf("asker: %s", got)
		}
		if got := text("SELECT u.name FROM {p}user u JOIN {p}imported_member m ON m.user_uid = u.uid WHERE m.login_id = 'twin' AND u.id LIKE '%.invalid' AND u.profile LIKE '/upload/profile/%'"); got != "질문이_2" {
			t.Errorf("twin: %s", got)
		}
		if got := count("SELECT COUNT(*) FROM {p}user WHERE name IN ('떠난이', '지워진이', '차단') AND blocked = 1"); got != 3 {
			t.Errorf("blocked members: %d", got)
		}
		if got := count("SELECT COUNT(*) FROM {p}user WHERE id = 'gone@example.com'"); got != 0 {
			t.Error("a withdrawn member's address was copied")
		}
	})

	t.Run("로그인", func(t *testing.T) {
		repos := repositories.NewRepository(db)
		auth := services.NewService(repos).Auth
		for login, password := range map[string]string{"ASKER": "it's 1!", "twin": "password", "nomail": "password"} {
			id := auth.FindImportedId(login)
			user, stored := auth.GetUserAndHash(id)
			if matched, legacy := utils.MatchPassword(stored, password); user.Uid < 2 || !matched || !legacy {
				t.Errorf("%s cannot sign in (%q)", login, id)
				continue
			}
			if err := auth.ChangeHashForPassword(user.Uid, strings.Repeat("0", 60)); err != nil {
				t.Fatal(err)
			}
			if count("SELECT COUNT(*) FROM {p}imported_member WHERE user_uid = ? AND password <> ''", user.Uid) != 0 {
				t.Errorf("%s: the old password was kept", login)
			}
		}
		if auth.FindImportedId("gone") != "" {
			t.Error("a withdrawn member can sign in")
		}
	})

	t.Run("게시판", func(t *testing.T) {
		if got := text("SELECT CONCAT_WS('|', name, type, level_list, level_view, level_write, level_download, point_view, point_write, point_download) FROM {p}board WHERE id = 'free'"); got != "자유 &amp; 게시판|0|0|0|1|1|-1|5|-20" {
			t.Errorf("free: %s", got)
		}
		if got := text("SELECT CONCAT_WS('|', type, level_list, level_view) FROM {p}board WHERE id = 'club1'"); got != "0|9|9" {
			t.Errorf("a closed group became readable: %s", got)
		}
		if got := text("SELECT GROUP_CONCAT(c.name ORDER BY c.uid) FROM {p}board_category c JOIN {p}board b ON b.uid = c.board_uid WHERE b.id = 'free'"); got != "잡담,질문,없어진 분류,기타" {
			t.Errorf("categories: %s", got)
		}
		if got := text("SELECT u.name FROM {p}group g JOIN {p}user u ON u.uid = g.admin_uid WHERE g.id = 'open'"); got != "질문이_2" {
			t.Errorf("group admin: %s", got)
		}
	})

	post := func(title string) uint {
		t.Helper()
		return uint(count("SELECT uid FROM {p}post WHERE title = ?", title))
	}
	t.Run("글", func(t *testing.T) {
		if got := text("SELECT GROUP_CONCAT(title ORDER BY uid SEPARATOR ',') FROM {p}post"); got != "회원끼리,공지,첨부 사진,비밀 질문,공개 글,Re: 공개 글,Re: Re: 공개 글,본문 사진" {
			t.Errorf("order: %s", got)
		}
		if got := text("SELECT CONCAT(status, FROM_UNIXTIME(submitted / 1000 + 32400 - TIMESTAMPDIFF(SECOND, UTC_TIMESTAMP(), NOW()))) FROM {p}post WHERE title = '공지'"); !strings.HasPrefix(got, "12011-01-01 00:00:00") {
			t.Errorf("notice: %s", got)
		}
		if got := text("SELECT status FROM {p}post WHERE title = '비밀 질문'"); got != "2" {
			t.Errorf("secret status: %s", got)
		}
		if got := text("SELECT content FROM {p}post WHERE title = '공개 글'"); got != `<p>&lt;b&gt;글자&lt;/b&gt;</p><p>링크: <a href="http://example.com/x" target="_blank">http://example.com/x</a></p>` {
			t.Errorf("plain: %s", got)
		}
		if got := text("SELECT content FROM {p}post WHERE title = 'Re: Re: 공개 글'"); got != fmt.Sprintf(`<p><a href="/board/free/%d">원글: Re: 공개 글</a></p><p><strong>길손</strong> (비회원)</p><p>또 답</p>`, post("Re: 공개 글")) {
			t.Errorf("reply: %s", got)
		}
	})

	t.Run("댓글", func(t *testing.T) {
		rows := text(`SELECT GROUP_CONCAT(CONCAT(REGEXP_REPLACE(REGEXP_REPLACE(c.content, '<p><strong>길손</strong> .비회원.</p>', ''), '<[^>]+>', ''), ':', c.depth, ':', c.status, ':',
			COALESCE(REGEXP_REPLACE(p.content, '<[^>]+>', ''), '-')) ORDER BY c.uid SEPARATOR ',')
			FROM {p}comment c LEFT JOIN {p}comment p ON p.uid = c.parent_uid WHERE c.post_uid = ?`, post("공개 글"))
		if want := "첫 댓글:0:0:-,숨긴 답글:1:2:첫 댓글,둘째 답글:1:0:첫 댓글,더 깊은 답글:2:0:길손 (비회원)둘째 답글,부모가 지워진 답글:0:0:-"; rows != want {
			t.Errorf("thread:\n got %s\nwant %s", rows, want)
		}
		answer := text("SELECT content FROM {p}comment WHERE post_uid = ? AND depth = 0", post("비밀 질문"))
		if !strings.HasPrefix(answer, "<p><strong>Re: 비밀 질문</strong></p><p>비밀 답</p><p>첨부: <a href=\"/upload/attachments/2011/01/05/") {
			t.Errorf("secret answer: %s", answer)
		}
		if got := text("SELECT CONCAT(content, depth) FROM {p}comment WHERE post_uid = ? AND parent_uid > 0", post("비밀 질문")); got != "<p>답변에 단 댓글</p>1" {
			t.Errorf("comment under the answer: %s", got)
		}
		if !strings.Contains(log.String(), "원글이 없는 댓글 1개") {
			t.Error("the orphan comment was not reported")
		}
	})

	t.Run("비밀 댓글은 가려진다", func(t *testing.T) {
		// 손님도 글을 열 수 있어야 글 화면의 댓글을 비교할 수 있다.
		if _, err := db.Exec(testdb.Q(prefix, "UPDATE {p}board SET point_view = 0 WHERE id = 'free'")); err != nil {
			t.Fatal(err)
		}
		repos := repositories.NewRepository(db)
		service := services.NewService(repos)
		board := uint(count("SELECT uid FROM {p}board WHERE id = 'free'"))
		hidden := func(user uint) bool {
			t.Helper()
			list, err := service.Comment.List(models.CommentListParam{BoardUid: board, PostUid: post("공개 글"), UserUid: user, Page: 1, Limit: 20})
			if err != nil {
				t.Fatal(err)
			}
			// 글 화면은 첫 댓글을 글과 함께 받는다. 그 길도 똑같이 가려야 한다.
			view, err := service.Board.GetViewItem(models.BoardViewParam{BoardUid: board, PostUid: post("공개 글"), UserUid: user, Comments: 20})
			if user < 2 && (err != nil || view.Comments == nil) {
				t.Fatalf("user %d cannot open the post: %v", user, err)
			}
			// 차단된 회원처럼 글을 열 수 없는 사람은 비교할 화면이 없다.
			if err == nil && fmt.Sprintf("%+v", view.Comments.Comments) != fmt.Sprintf("%+v", list.Comments) {
				t.Errorf("the post screen shows other comments than the list:\n%+v\n%+v", view.Comments.Comments, list.Comments)
			}
			for _, comment := range list.Comments {
				if comment.Status == models.CONTENT_SECRET {
					if comment.Hidden == strings.Contains(comment.Content, "숨긴") {
						t.Fatalf("content and flag disagree: %+v", comment)
					}
					return comment.Hidden
				}
			}
			t.Fatal("no secret comment")
			return false
		}
		member := func(name string) uint { return uint(count("SELECT uid FROM {p}user WHERE name = ?", name)) }
		if !hidden(0) || !hidden(member("무메일")) {
			t.Error("a stranger can read a secret comment")
		}
		if hidden(1) || hidden(member("질문이")) || hidden(member("차단")) {
			t.Error("the admin, the post's writer and the comment's writer must read it")
		}
	})

	t.Run("파일", func(t *testing.T) {
		first, second := post("첨부 사진"), post("본문 사진")
		if got := text("SELECT GROUP_CONCAT(name) FROM {p}file WHERE post_uid = ?", first); got != "한글 사진.png" {
			t.Errorf("attached: %s", got)
		}
		if got := text("SELECT content FROM {p}post WHERE uid = ?", first); !strings.HasPrefix(got, `<p><img src="/upload/images/2011/01/02/`) {
			t.Errorf("inline: %s", got)
		}
		if got := text("SELECT description FROM {p}image_description WHERE post_uid = ?", first); got != "설명" {
			t.Errorf("caption: %s", got)
		}
		// 본문에만 있던 갤러리 사진은 첨부가 되고, 없는 사진의 주소는 그대로 둔다.
		if got := text("SELECT content FROM {p}post WHERE uid = ?", second); got != `<p>앞뒤<img src="/data/editor/1101/lost.png"/></p>` {
			t.Errorf("promoted: %s", got)
		}
		if got := count("SELECT COUNT(*) FROM {p}file_thumbnail WHERE post_uid IN (?, ?)", first, second); got != 2 {
			t.Errorf("thumbnails: %d", got)
		}
		if got := text("SELECT f.path FROM {p}file f JOIN {p}post p ON p.uid = f.post_uid WHERE p.title = '공개 글'"); !strings.HasSuffix(got, ".bin") {
			t.Errorf("a web page kept its extension: %s", got)
		}
		rows, err := db.Query(testdb.Q(prefix, "SELECT path FROM {p}file UNION SELECT path FROM {p}file_thumbnail UNION SELECT full_path FROM {p}file_thumbnail UNION SELECT path FROM {p}image UNION SELECT profile FROM {p}user WHERE profile <> ''"))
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

	t.Run("추천, 쪽지, 옛 주소", func(t *testing.T) {
		if got := count("SELECT COUNT(*) FROM {p}post_like") * 10; got+count("SELECT COUNT(*) FROM {p}comment_like") != 11 {
			t.Errorf("likes: %d", got)
		}
		if got := text("SELECT GROUP_CONCAT(message) FROM {p}chat"); got != "안녕 &lt;b&gt;" {
			t.Errorf("memo: %s", got)
		}
		home := services.NewService(repositories.NewRepository(db)).Home
		for _, item := range []struct {
			id    uint
			slug  string
			title string
		}{{4, "", "공개 글"}, {3, "", "비밀 질문"}, {0, "비밀-질문/", "비밀 질문"}} {
			if found, ok := home.FindImportedPost("free", item.id, item.slug); !ok || found.BoardId != "free" || found.PostUid != post(item.title) {
				t.Errorf("old address %+v: %+v %v", item, found, ok)
			}
		}
		if _, ok := home.FindImportedPost("free", 999, ""); ok {
			t.Error("an unknown address was found")
		}
	})

	if err := importer.Import(product, src, db, prefix, &importer.Report{}, 2, yes, look); err == nil {
		t.Error("a second import must be refused")
	}
}

func TestImportContinuesWithTheRemainingFiles(t *testing.T) {
	db, prefix := testdb.Open(t)
	src := makeSite(t)
	previous := configs.Env.UploadDir
	t.Cleanup(func() { configs.Env.UploadDir = previous })
	// 업로드 폴더를 만들 수 없으면 글을 저장한 뒤 파일에서 멈춘다.
	blocked := filepath.Join(t.TempDir(), "blocked")
	put(t, filepath.Dir(blocked), "blocked", nil)
	configs.Env.UploadDir = blocked
	if err := importer.Import(product, src, db, prefix, &importer.Report{}, 2, yes, look); err == nil {
		t.Fatal("the import should have stopped")
	}
	posts := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post")
	configs.Env.UploadDir = t.TempDir()
	if err := importer.Import(product, src, db, prefix, &importer.Report{}, 2, yes, look); err != nil {
		t.Fatal(err)
	}
	if testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post") != posts || testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}file_thumbnail") != 2 {
		t.Error("the remaining files were not moved exactly once")
	}
}

func TestImportRefusesASiteInUse(t *testing.T) {
	db, prefix := testdb.Open(t)
	src := makeSite(t)
	testdb.User(t, db, prefix, "already", 1, 1)
	if err := importer.Import(product, src, db, prefix, &importer.Report{}, 2, yes, look); err == nil || testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}user") != 2 {
		t.Fatalf("must refuse: %v", err)
	}
}
