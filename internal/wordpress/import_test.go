package wordpress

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
SET SESSION sql_mode = '';
CREATE TABLE wp_options (option_id BIGINT PRIMARY KEY AUTO_INCREMENT, option_name VARCHAR(191), option_value LONGTEXT);
INSERT INTO wp_options (option_name, option_value) VALUES ('siteurl', 'https://www.blog.example.com/wp'), ('home', 'https://blog.example.com'), ('blogname', '여행 &amp; 사진'), ('blogdescription', '느리게 걷기'),
	('timezone_string', 'Asia/Seoul'), ('gmt_offset', '0'), ('posts_per_page', '12'), ('sticky_posts', 'a:1:{i:0;i:12;}');
CREATE TABLE wp_users (ID BIGINT UNSIGNED PRIMARY KEY, user_login VARCHAR(60), user_pass VARCHAR(255), user_email VARCHAR(100), user_registered DATETIME, display_name VARCHAR(250));
INSERT INTO wp_users VALUES (1, 'admin', 'x', 'admin@blog.example', '2015-01-01 00:00:00', 'admin'), (2, 'boss', 'x', 'boss@blog.example', '2015-01-02 00:00:00', '주인장'),
	(3, 'writer', '$P$BSK9Pi6aPMwd/VZtHAnbBfpqQe1Hq3/', 'writer@blog.example', '2016-01-01 00:00:00', '글쓴이'), (4, 'reader', 'short', 'reader@blog.example', '2017-01-01 00:00:00', '독자');
CREATE TABLE wp_usermeta (umeta_id BIGINT PRIMARY KEY AUTO_INCREMENT, user_id BIGINT UNSIGNED, meta_key VARCHAR(255), meta_value LONGTEXT);
INSERT INTO wp_usermeta (user_id, meta_key, meta_value) VALUES (1, 'wp_capabilities', 'a:1:{s:13:"administrator";b:1;}'), (2, 'wp_capabilities', 'a:1:{s:13:"administrator";b:1;}'),
	(3, 'wp_capabilities', 'a:1:{s:6:"author";b:1;}'), (4, 'wp_capabilities', 'a:1:{s:10:"subscriber";b:1;}'), (3, 'description', '<b>걷는</b> 사람');
CREATE TABLE wp_posts (ID BIGINT UNSIGNED PRIMARY KEY, post_author BIGINT UNSIGNED DEFAULT 2, post_date DATETIME, post_date_gmt DATETIME, post_content LONGTEXT, post_title TEXT, post_excerpt TEXT, post_status VARCHAR(20) DEFAULT 'publish',
	comment_status VARCHAR(20) DEFAULT 'open', post_password VARCHAR(255) DEFAULT '', post_name VARCHAR(200), post_modified DATETIME, post_modified_gmt DATETIME, post_parent BIGINT UNSIGNED DEFAULT 0, menu_order INT DEFAULT 0, post_type VARCHAR(20) DEFAULT 'post');
INSERT INTO wp_posts (ID, post_author, post_date, post_date_gmt, post_content, post_title, post_excerpt, post_status, comment_status, post_password, post_name, post_type) VALUES
	(10, 2, '2020-01-02 09:00:00', '2020-01-02 00:00:00', '첫 줄\n둘째 줄\n\n<img class="size-medium wp-image-30" src="https://blog.example.com/wp-content/uploads/2020/01/sea-300x200.png" width="300" height="200" />', '첫 &amp; <em>글</em>', '짧은 <b>요약</b>', 'publish', 'open', '', '%ec%b2%ab-%ea%b8%80', 'post'),
	(11, 3, '2020-01-01 09:00:00', '2020-01-01 00:00:00', '<!-- wp:paragraph --><p>더 먼저 쓴 글</p><!-- /wp:paragraph -->[contact-form-7 id="1"]', '블록 글', '', 'publish', 'closed', '', 'block-post', 'post'),
	(12, 2, '2020-01-03 09:00:00', '2020-01-03 00:00:00', '고정 <img src="/wp-content/uploads/2020/01/sea.png">', '고정한 글', '', 'publish', 'open', '', 'pinned', 'post'),
	(13, 2, '2020-01-04 09:00:00', '2020-01-04 00:00:00', '나만', '비공개', '', 'private', 'open', '', 'mine', 'post'),
	(14, 2, '2020-01-05 09:00:00', '2020-01-05 00:00:00', '잠근 글', '비밀번호', '', 'publish', 'open', 'pw', 'locked', 'post'),
	(15, 3, '2020-01-06 09:00:00', '0000-00-00 00:00:00', '쓰다 만 글', '초안 "하나"', '', 'draft', 'open', '', '', 'post'),
	(16, 2, '2020-01-06 09:00:00', '2020-01-06 00:00:00', '지운 글', '휴지통', '', 'trash', 'open', '', 'gone', 'post'),
	(17, 99, '2020-01-07 09:00:00', '2020-01-07 00:00:00', '', '', '', 'publish', 'open', '', 'empty', 'post'),
	(18, 2, NOW() + INTERVAL 9 DAY, NOW() + INTERVAL 9 DAY, '나중에', '예약한 글', '', 'future', 'open', '', 'later', 'post'),
	(19, 3, NOW() + INTERVAL 9 DAY, NOW() + INTERVAL 9 DAY, '나중에', '글쓴이의 예약', '', 'future', 'open', '', 'later-2', 'post'),
	(20, 2, '2020-02-01 09:00:00', '2020-02-01 00:00:00', '<p>우리는</p><img src="/wp-content/uploads/2020/01/sea.png">', '소개', '', 'publish', 'closed', '', 'about', 'page'),
	(21, 2, '2020-02-01 09:00:00', '2020-02-01 00:00:00', '[woocommerce_cart]', '장바구니', '', 'publish', 'closed', '', 'cart', 'page'),
	(22, 2, '2020-02-01 09:00:00', '2020-02-01 00:00:00', '한글 주소', '오시는 길', '', 'private', 'closed', '', '%ea%b8%b8', 'page'),
	(40, 2, '2020-02-01 09:00:00', '2020-02-01 00:00:00', 'x', '모자', '', 'publish', 'open', '', 'hat', 'product'), (41, 2, NULL, NULL, 'x', '메뉴', '', 'publish', 'open', '', 'm', 'nav_menu_item'), (42, 2, NULL, NULL, 'x', '', '', 'inherit', 'open', '', 'r', 'revision');
INSERT INTO wp_posts (ID, post_excerpt, post_status, post_parent, post_type) VALUES (30, '', 'inherit', 10, 'attachment'), (31, '', 'inherit', 0, 'attachment');
CREATE TABLE wp_postmeta (meta_id BIGINT PRIMARY KEY AUTO_INCREMENT, post_id BIGINT UNSIGNED, meta_key VARCHAR(255), meta_value LONGTEXT);
INSERT INTO wp_postmeta (post_id, meta_key, meta_value) VALUES (30, '_wp_attached_file', '2020/01/sea.png'), (31, '_wp_attached_file', '2020/01/lost.png'), (10, '_thumbnail_id', '30'), (11, '_thumbnail_id', '31'), (10, 'views', '321'), (10, '_yoast_wpseo_primary_category', '3');
CREATE TABLE wp_terms (term_id BIGINT UNSIGNED PRIMARY KEY, name VARCHAR(200), slug VARCHAR(200));
INSERT INTO wp_terms VALUES (1, '미분류', 'uncategorized'), (2, '여행', '%ec%97%ac%ed%96%89'), (3, '제주 &amp; 섬', 'jeju'), (4, '바다 산책', 'sea'), (5, '빈 분류', 'empty'), (6, '메뉴', 'menu');
CREATE TABLE wp_term_taxonomy (term_taxonomy_id BIGINT UNSIGNED PRIMARY KEY, term_id BIGINT UNSIGNED, taxonomy VARCHAR(32), parent BIGINT UNSIGNED DEFAULT 0);
INSERT INTO wp_term_taxonomy VALUES (101, 1, 'category', 0), (102, 2, 'category', 0), (103, 3, 'category', 2), (104, 4, 'post_tag', 0), (105, 5, 'category', 0), (106, 6, 'nav_menu', 0);
CREATE TABLE wp_term_relationships (object_id BIGINT UNSIGNED, term_taxonomy_id BIGINT UNSIGNED);
INSERT INTO wp_term_relationships VALUES (10, 101), (10, 103), (10, 104), (11, 101), (12, 102), (13, 102), (14, 102), (15, 103), (15, 104), (41, 106);
CREATE TABLE wp_comments (comment_ID BIGINT UNSIGNED PRIMARY KEY, comment_post_ID BIGINT UNSIGNED, comment_author TINYTEXT, comment_date DATETIME, comment_date_gmt DATETIME, comment_content TEXT, comment_approved VARCHAR(20) DEFAULT '1', comment_type VARCHAR(20) DEFAULT 'comment', comment_parent BIGINT UNSIGNED DEFAULT 0, user_id BIGINT UNSIGNED DEFAULT 0);
INSERT INTO wp_comments (comment_ID, comment_post_ID, comment_author, comment_date_gmt, comment_content, comment_approved, comment_type, comment_parent, user_id) VALUES
	(1, 10, '지나가다 <b>', '2020-02-01 00:00:00', '잘\n봤어요\n\n또 올게요 <script>x()</script>', '1', '', 0, 0), (2, 10, '주인장', '2020-02-02 00:00:00', '고맙습니다', '1', 'comment', 1, 2), (3, 10, '독자', '2020-02-03 00:00:00', '저도요', '1', 'comment', 2, 4),
	(4, 10, '광고', '2020-02-04 00:00:00', '광고', 'spam', 'comment', 0, 0), (5, 10, '대기', '2020-02-04 00:00:00', '대기', '0', 'comment', 0, 0), (6, 10, '핑', '2020-02-04 00:00:00', '핑', '1', 'pingback', 0, 0),
	(7, 10, '독자', '2020-02-05 00:00:00', '승인 전 댓글의 답글', '1', 'comment', 5, 4), (8, 30, '사진', '2020-02-05 00:00:00', '사진에 단 댓글', '1', 'comment', 0, 0);`

func makeSite(t *testing.T) *importer.Source {
	t.Helper()
	parsed, err := mysql.ParseDSN(os.Getenv("NUBO_COMMUNITY_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%s_wp_%d", parsed.DBName, time.Now().UnixNano())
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
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 60, 40))); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"2020/01/sea.png", "2020/01/sea-300x200.png"} {
		target := filepath.Join(root, file)
		if err := errors.Join(os.MkdirAll(filepath.Dir(target), 0o755), os.WriteFile(target, buffer.Bytes(), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	src := &importer.Source{DB: db, Prefix: "wp_", DataDir: root}
	if err := errors.Join(src.LoadColumns(), checkTables(src)); err != nil {
		t.Fatal(err)
	}
	return src
}

func TestImportMovesABlog(t *testing.T) {
	db, prefix := testdb.Open(t)
	src := makeSite(t)
	previous := configs.Env.UploadDir
	configs.Env.UploadDir = t.TempDir()
	t.Cleanup(func() { configs.Env.UploadDir = previous })
	yes := func() bool { return true }
	lookBlog := func(src *importer.Source, rep *importer.Report) (importer.Site, error) { return look(src, rep, "blog") }

	text := func(query string, args ...any) string {
		t.Helper()
		var value sql.NullString
		if err := db.QueryRow(testdb.Q(prefix, query), args...).Scan(&value); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return value.String
	}
	same := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}

	if err := importer.Import(product, src, nil, prefix, &importer.Report{}, 2, yes, lookBlog); err != nil || testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}user") != 1 {
		t.Fatalf("a check changed the site: %v", err)
	}
	var log bytes.Buffer
	if err := importer.Import(product, src, db, prefix, &importer.Report{Log: &log}, 2, yes, lookBlog); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	for _, line := range []string{"사이트: 여행 & 사진", "글 6개, 페이지 3개, 쓰던 글 3개, 댓글 4개", "우커머스 상품 1개", "핑백 1개, 승인을 기다리는 댓글 1개", "[contact-form-7] 글 1개", "글이 아닌 곳에 달린 댓글 1개", "비밀번호 형식을 알 수 없는 회원 2명", "'장바구니'에는 옮길 글이 없어", "대표 사진이 없습니다: 11번 글", "'글쓴이의 예약'의 예약을 풀었습니다", "블로그 주인만 새 글을 씁니다"} {
		if !strings.Contains(log.String(), line) {
			t.Errorf("not reported: %s", line)
		}
	}

	// 글을 더 많이 쓴 관리자가 NUBO의 관리자가 된다.
	same("members", text("SELECT GROUP_CONCAT(CONCAT_WS('|', uid, name, level, signature) ORDER BY uid) FROM {p}user"), "1|주인장|9|,2|admin_2|9|,3|글쓴이|7|걷는 사람,4|독자|1|,5|손님|0|")
	same("board", text("SELECT CONCAT_WS('|', name, info, type, row_count, use_category, level_list, level_view, level_write, level_comment) FROM {p}board WHERE id = 'blog'"), "여행 &amp; 사진|느리게 걷기|2|12|1|0|0|7|1")
	same("categories", text("SELECT GROUP_CONCAT(c.name ORDER BY c.uid) FROM {p}board_category c JOIN {p}board b ON b.uid = c.board_uid WHERE b.id = 'blog'"), "미분류,여행,여행 / 제주 &amp; 섬,기타")
	same("posts", text("SELECT GROUP_CONCAT(CONCAT_WS('|', p.title, p.user_uid, p.status, p.comments_closed, p.hit, c.name) ORDER BY p.uid) FROM {p}post p JOIN {p}board_category c ON c.uid = p.category_uid"),
		"블록 글|3|0|1|0|미분류,첫 &amp; 글|1|0|0|321|여행 / 제주 &amp; 섬,고정한 글|1|1|0|0|여행,비공개|1|2|0|0|여행,비밀번호|1|2|0|0|여행,(제목 없음)|1|0|0|0|기타")
	same("time", text("SELECT submitted FROM {p}post WHERE title = '블록 글'"), "1577836800000")
	same("tags", text("SELECT GROUP_CONCAT(h.name ORDER BY h.uid) FROM {p}post_hashtag t JOIN {p}hashtag h ON h.uid = t.hashtag_uid WHERE t.post_uid = 2"), "미분류,바다산책")
	content := text("SELECT content FROM {p}post WHERE uid = 2")
	if !strings.HasPrefix(content, `<p>첫 줄<br/>둘째 줄</p><img src="/upload/images/2020/01/02/`) || !strings.Contains(content, "width:300px") {
		t.Errorf("content: %s", content)
	}
	meta := text("SELECT CONCAT_WS('|', summary, cover) FROM {p}post_meta WHERE post_uid = 2")
	summary, cover, _ := strings.Cut(meta, "|")
	same("summary", summary, "짧은 요약")
	if got := text("SELECT cover FROM {p}post_meta WHERE post_uid = 3"); !strings.HasPrefix(got, "/upload/thumbnails/2020/01/03/t") {
		t.Errorf("본문의 첫 사진이 표지가 되지 않았습니다: %s", got)
	}
	// 표지가 본문의 사진과 같으면 이름의 앞 여덟 글자가 같다. 화면이 두 번 보여 주지 않게 쓴다.
	hash := strings.TrimSuffix(filepath.Base(cover)[1:], ".webp")
	if !strings.HasPrefix(cover, "/upload/thumbnails/2020/01/02/t") || len(hash) != 8 || !strings.Contains(content, "/"+hash) || utils.CleanPostMeta(models.PostMeta{Cover: cover}).Cover != cover {
		t.Errorf("cover: %s", cover)
	}
	for _, address := range []string{cover, strings.Replace(cover, "/t", "/f", 2), text("SELECT path FROM {p}image LIMIT 1")} {
		if real, err := utils.UploadFilePath(strings.Replace(address, "/fhumbnails", "/thumbnails", 1)); err != nil {
			t.Error(err)
		} else if _, err := os.Stat(real); err != nil {
			t.Error(err)
		}
	}

	if got := text("SELECT COUNT(*) FROM {p}post_meta WHERE post_uid = 1"); got != "0" {
		t.Errorf("사진이 없는 글에 표지가 생겼습니다: %s", got)
	}

	same("pages", text("SELECT GROUP_CONCAT(CONCAT_WS('|', slug, title, hidden) ORDER BY uid) FROM {p}site_page"), "about|소개|0,page-22|오시는 길|1")
	same("drafts", text("SELECT GROUP_CONCAT(CONCAT_WS('|', user_uid, title, publish_at > 0, JSON_EXTRACT(data, '$.tags[0]')) ORDER BY user_uid, title) FROM {p}post_draft WHERE title <> '글쓴이의 예약'"), `1|예약한 글|1,3|초안 &quot;하나&quot;|0|"바다산책"`)
	same("another writer's schedule", text("SELECT CONCAT_WS('|', user_uid, publish_at) FROM {p}post_draft WHERE title = '글쓴이의 예약'"), "3|0")
	same("comments", text("SELECT GROUP_CONCAT(CONCAT_WS('|', uid, reply_uid, parent_uid, depth, user_uid, content) ORDER BY uid SEPARATOR ' ; ') FROM {p}comment"),
		"1|1|0|0|5|<p><strong>지나가다 &lt;b&gt;</strong> (비회원)</p><p>잘<br/>봤어요</p><p>또 올게요 </p> ; 2|1|1|1|1|<p>고맙습니다</p> ; 3|1|2|2|4|<p>저도요</p> ; 4|4|0|0|4|<p>승인 전 댓글의 답글</p>")

	home := services.NewService(repositories.NewRepository(db)).Home
	for _, c := range []struct {
		board string
		id    uint
		slug  string
		want  models.ImportedPostResult
		ok    bool
	}{
		{"", 10, "", models.ImportedPostResult{BoardId: "blog", PostUid: 2}, true},
		{"", 0, "첫-글", models.ImportedPostResult{BoardId: "blog", PostUid: 2}, true},
		{"", 0, "about", models.ImportedPostResult{Page: "about"}, true},
		{models.ImportedPage, 20, "", models.ImportedPostResult{Page: "about"}, true},
		{"", 0, "길", models.ImportedPostResult{}, false}, // 숨긴 화면은 알려 주지 않는다
		{models.ImportedCategory, 0, "여행", models.ImportedPostResult{BoardId: "blog", CategoryUid: uint(testdb.Count(t, db, prefix, "SELECT uid FROM {p}board_category WHERE name = '여행'"))}, true},
		{"company", 0, "about", models.ImportedPostResult{Page: "about"}, true},
		{"", 0, "none", models.ImportedPostResult{}, false},
	} {
		if got, ok := home.FindImportedPost(c.board, c.id, c.slug); got != c.want || ok != c.ok {
			t.Errorf("old address %+v: %+v %v", c, got, ok)
		}
	}
	if !home.HasImportedPosts() {
		t.Error("imported posts were not found")
	}
	if err := importer.Import(product, src, db, prefix, &importer.Report{}, 2, yes, lookBlog); err == nil {
		t.Error("the same site was imported twice")
	}
}
