package routers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"io/fs"
	"maps"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/routers"
	"github.com/sirini/goapi/internal/securitylog"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const camera = "CAMERA-OF-THE-WRITER"

// 제조사를 적은 촬영 정보가 든 사진
func photoWithExif(t *testing.T) []byte {
	t.Helper()
	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, image.NewRGBA(image.Rect(0, 0, 64, 48)), nil); err != nil {
		t.Fatal(err)
	}
	maker := append([]byte(camera), 0)
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x0f, 0x01, 2, 0, byte(len(maker)), 0, 0, 0, 26, 0, 0, 0, 0, 0, 0, 0}
	body := append(append([]byte("Exif\x00\x00"), tiff...), maker...)
	result := append([]byte{0xff, 0xd8, 0xff, 0xe1, byte((len(body) + 2) >> 8), byte(len(body) + 2)}, body...)
	return append(result, plain.Bytes()[2:]...)
}

type anonymousLab struct {
	*testing.T
	app      *fiber.App
	board    uint
	category uint
	count    func(query string, args ...any) int
	text     func(query string, args ...any) string
	rows     func(query string, args ...any) []string
}

type reply struct {
	Success bool            `json:"success"`
	Error   string          `json:"error"`
	Result  json.RawMessage `json:"result"`
}

func (l *anonymousLab) send(method, path string, user uint, key string, contentType string, body io.Reader) reply {
	l.Helper()
	req := httptest.NewRequest(method, path, body)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if user > 0 {
		token, err := utils.GenerateAccessToken(user, 1)
		if err != nil {
			l.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set(models.ANONYMOUS_KEY_HEADER, key)
	}
	resp, err := l.app.Test(req, fiber.TestConfig{Timeout: 30 * time.Second})
	if err != nil {
		l.Fatal(err)
	}
	defer resp.Body.Close()
	result := reply{}
	data, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(data, &result)
	return result
}

func (l *anonymousLab) json(method, path string, user uint, key string, body map[string]any) reply {
	l.Helper()
	data, _ := json.Marshal(body)
	return l.send(method, path, user, key, "application/json", bytes.NewReader(data))
}

func (l *anonymousLab) form(method, path string, user uint, key string, change map[string]string, field string, photo []byte, name string) reply {
	l.Helper()
	values := map[string]string{"boardUid": fmt.Sprint(l.board), "categoryUid": fmt.Sprint(l.category), "title": "털어놓는 글", "content": "<p>아무도 모르는 이야기입니다</p>",
		"tags": "비밀,고민", "isNotice": "false", "isSecret": "false"}
	maps.Copy(values, change)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range values {
		_ = writer.WriteField(key, value)
	}
	if photo != nil {
		part, _ := writer.CreateFormFile(field, name)
		_, _ = part.Write(photo)
	}
	_ = writer.Close()
	return l.send(method, path, user, key, writer.FormDataContentType(), &body)
}

func (l *anonymousLab) uid(result reply) uint {
	l.Helper()
	uid, err := strconv.ParseUint(string(result.Result), 10, 32)
	if !result.Success || err != nil || uid < 1 {
		l.Fatalf("request failed: %+v", result)
	}
	return uint(uid)
}

func (l *anonymousLab) refused(name string, result reply) {
	l.Helper()
	if result.Success {
		l.Errorf("%s was allowed", name)
	}
}

func newAnonymousLab(t *testing.T) (*anonymousLab, func(name string) uint, string, string) {
	db, prefix := testdb.Open(t)
	env := configs.Env
	old, visits, audit := securitylog.Default, securitylog.Visits, securitylog.Audit
	t.Cleanup(func() {
		configs.Env, securitylog.Default, securitylog.Visits, securitylog.Audit = env, old, visits, audit
	})
	uploads, logs := t.TempDir(), t.TempDir()
	configs.Env.UploadDir, configs.Env.JWTSecretKey, configs.Env.FileSizeLimit = uploads, "anonymous-test-secret", "104857600"
	store, err := securitylog.New(logs, 90, 1<<20, false)
	if err != nil {
		t.Fatal(err)
	}
	securitylog.Default = store
	if securitylog.Visits, err = securitylog.New(filepath.Join(logs, "visits"), 90, 1<<20, false); err != nil {
		t.Fatal(err)
	}
	if securitylog.Audit, err = securitylog.NewAudit(t.TempDir(), 732); err != nil {
		t.Fatal(err)
	}
	repos := repositories.NewRepository(db)
	app := fiber.New()
	app.Use(securitylog.Middleware)
	routers.RegisterRouters(app, handlers.NewHandler(services.NewService(repos), db))
	lab := &anonymousLab{T: t, app: app}
	lab.board, lab.category = testdb.Board(t, db, prefix, "whisper", int(models.BOARD_BOARD))
	lab.count = func(query string, args ...any) int { return testdb.Count(t, db, prefix, query, args...) }
	lab.text = func(query string, args ...any) string {
		t.Helper()
		var value string
		if err := db.QueryRow(testdb.Q(prefix, query), args...).Scan(&value); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return value
	}
	lab.rows = func(query string, args ...any) []string {
		t.Helper()
		rows, err := db.Query(query, args...)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		defer rows.Close()
		var values []string
		for rows.Next() {
			var value string
			if err := rows.Scan(&value); err != nil {
				t.Fatal(err)
			}
			values = append(values, value)
		}
		return values
	}
	return lab, func(name string) uint { return testdb.User(t, db, prefix, name, 2, 1) }, uploads, logs
}

// 모든 표의 모든 숫자 칸에서 조건에 맞는 값을 센다. 나중에 새 표가 생겨도 함께 확인한다.
func (l *anonymousLab) numbers(columns []string, condition string, args ...any) map[string]int {
	l.Helper()
	found := make(map[string]int)
	for _, column := range columns {
		table, name, _ := strings.Cut(column, ".")
		found[column] = l.count(fmt.Sprintf("SELECT COUNT(*) FROM `%s` WHERE `%s` %s", table, name, condition), args...)
	}
	return found
}

func TestAnonymousBoardKeepsNoTraceMySQL(t *testing.T) {
	lab, member, uploads, logs := newAnonymousLab(t)
	// 번호가 다른 표의 번호와 겹치지 않는 회원을 쓴다.
	for range 40 {
		member(fmt.Sprintf("filler%d", lab.count("SELECT COUNT(*) FROM {p}user")))
	}
	writer, reader := member("writer"), member("reader")
	key, other := strings.Repeat("a1", 32), strings.Repeat("b2", 32)

	lab.refused("a member turning it on", lab.json("PUT", "/admin/board/anonymous", writer, "", map[string]any{"boardUid": lab.board}))
	if got := lab.json("PUT", "/admin/board/anonymous", 1, "", map[string]any{"boardUid": lab.board}); !got.Success {
		t.Fatalf("enable: %+v", got)
	}

	memberColumns := lab.rows(`SELECT CONCAT(TABLE_NAME, '.', COLUMN_NAME) FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND DATA_TYPE = 'int' AND (COLUMN_NAME LIKE '%user%' OR COLUMN_NAME LIKE '%target%' OR COLUMN_NAME LIKE '%admin%'
			OR COLUMN_NAME LIKE '%from%' OR COLUMN_NAME LIKE '%to\_%' OR COLUMN_NAME LIKE '%by' OR COLUMN_NAME LIKE '%black%')`)
	timeColumns := lab.rows("SELECT CONCAT(TABLE_NAME, '.', COLUMN_NAME) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND DATA_TYPE = 'bigint'")
	if len(memberColumns) < 40 || len(timeColumns) < 40 {
		t.Fatalf("only %d member and %d time columns are checked", len(memberColumns), len(timeColumns))
	}
	// 정각에 시작하면 한 시간 단위로 내린 시각과 구별할 수 없다.
	if left := time.Until(time.Now().Truncate(time.Hour).Add(time.Hour)); left < 30*time.Second {
		time.Sleep(left)
	}
	time.Sleep(20 * time.Millisecond)
	started := time.Now().UnixMilli()
	before := lab.numbers(memberColumns, "= ?", writer)
	person := lab.text("SELECT CONCAT_WS('|', level, point, signin, name, profile) FROM {p}user WHERE uid = ?", writer)

	// 글, 첨부한 사진, 본문에 넣은 사진, 댓글을 쓰고 고친다.
	photo := photoWithExif(t)
	lab.refused("writing without a key", lab.form("POST", "/editor/write", writer, "", nil, "", nil, ""))
	lab.refused("attaching a document", lab.form("POST", "/editor/write", writer, key, nil, "attachments[]", []byte("name"), "resume.pdf"))
	if got := lab.form("POST", "/editor/upload/images", writer, "", nil, "images[]", photo, "me.jpg"); !got.Success {
		t.Fatalf("upload: %+v", got)
	}
	post := lab.uid(lab.form("POST", "/editor/write", writer, key, map[string]string{"isSecret": "true", "isNotice": "true"}, "attachments[]", photo, "홍길동-여권.jpg"))
	if got := lab.form("PATCH", "/editor/modify", writer, key, map[string]string{"postUid": fmt.Sprint(post), "title": "고친 글"}, "", nil, ""); !got.Success {
		t.Fatalf("modify: %+v", got)
	}
	comment := func(user uint, key string) map[string]any {
		return map[string]any{"boardUid": lab.board, "postUid": post, "content": "<p>열 글자가 넘는 댓글입니다</p>", "isSecret": true}
	}
	first := lab.uid(lab.json("POST", "/comment/write", writer, key, comment(writer, key)))
	second := lab.uid(lab.json("POST", "/comment/write", reader, other, comment(reader, other)))
	replied := comment(writer, key)
	replied["replyTargetUid"] = second
	third := lab.uid(lab.json("POST", "/comment/reply", writer, key, replied))
	edited := comment(writer, key)
	edited["modifyTargetUid"] = first
	if got := lab.json("PATCH", "/comment/modify", writer, key, edited); !got.Success {
		t.Fatalf("modify comment: %+v", got)
	}
	// 로그인이 만료된 채 보낸 첫 요청도 기록에 남으면 안 된다.
	lab.refused("writing signed out", lab.form("POST", "/editor/write", 0, key, nil, "", nil, ""))
	if got := lab.json("POST", "/home/page-visit", writer, "", map[string]any{"path": fmt.Sprintf("/board/whisper/%d/write", post)}); !got.Success {
		t.Fatalf("visit: %+v", got)
	}
	ended := time.Now().UnixMilli()

	for column, count := range lab.numbers(memberColumns, "= ?", writer) {
		if count != before[column] {
			t.Errorf("%s holds the writer's number", column)
		}
	}
	for column, count := range lab.numbers(timeColumns, "BETWEEN ? AND ?", started, ended) {
		if count > 0 && !strings.HasPrefix(column, "nubo_user_token.") {
			t.Errorf("%s holds the exact time", column)
		}
	}
	if got := lab.text("SELECT CONCAT_WS('|', level, point, signin, name, profile) FROM {p}user WHERE uid = ?", writer); got != person {
		t.Errorf("the writer's own row changed: %s → %s", person, got)
	}
	if got := lab.text("SELECT CONCAT_WS('|', u.name, u.blocked, p.status, p.title, MOD(p.submitted, 3600000), MOD(p.modified, 3600000)) FROM {p}post p JOIN {p}user u ON u.uid = p.user_uid WHERE p.uid = ?", post); got != fmt.Sprintf("익명|1|%d|고친 글|0|0", models.CONTENT_NORMAL) {
		t.Errorf("stored post = %s", got)
	}
	if name := lab.text("SELECT name FROM {p}file WHERE post_uid = ?", post); !strings.HasPrefix(name, "photo-") || lab.count("SELECT COUNT(*) FROM {p}exif") > 0 {
		t.Errorf("stored file name = %s", name)
	}
	files := 0
	_ = filepath.WalkDir(uploads, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files++
		data, _ := os.ReadFile(path)
		if bytes.Contains(data, []byte(camera)) {
			t.Errorf("%s keeps the photo details", path)
		}
		if info, _ := entry.Info(); info.ModTime().UnixMilli()%3600000 != 0 {
			t.Errorf("%s keeps the exact time", path)
		}
		return nil
	})
	if files != 5 {
		t.Errorf("%d files were stored", files)
	}
	_ = filepath.WalkDir(logs, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, _ := os.ReadFile(path)
		for line := range strings.Lines(string(data)) {
			if strings.Contains(line, "/editor/") || strings.Contains(line, "/comment/") || strings.Contains(line, "page-visit") ||
				strings.Contains(line, "whisper/") || strings.Contains(line, fmt.Sprintf(`"actor":%d,`, writer)) {
				t.Errorf("request log keeps %s", line)
			}
			if strings.Contains(line, "/board/whisper") && strings.Contains(line, `"peer`) {
				t.Errorf("visit log keeps the address: %s", line)
			}
		}
		return nil
	})

	// 글 안에서만 구별되는 이름
	list := models.CommentListResult{}
	if got := lab.send("GET", fmt.Sprintf("/comment/list?boardUid=%d&postUid=%d&page=1&limit=20", lab.board, post), reader, "", "", nil); json.Unmarshal(got.Result, &list) != nil || len(list.Comments) != 3 {
		t.Fatalf("comments: %+v", got)
	}
	names := map[uint]string{}
	for _, item := range list.Comments {
		names[item.Uid] = item.Writer.Name
		if item.Hidden || item.Status != models.CONTENT_NORMAL {
			t.Error("an anonymous comment became secret")
		}
	}
	if names[first] != "글쓴이" || names[second] != "익명 1" || names[third] != "글쓴이" {
		t.Errorf("names = %v", names)
	}

	// 화면은 빈 목록을 받아야 한다. null이면 글이 열리지 않는다.
	viewed := lab.send("GET", fmt.Sprintf("/board/view?id=whisper&postUid=%d&latestLimit=5", post), reader, "", "", nil)
	if text := string(viewed.Result); !viewed.Success || !strings.Contains(text, `"writerPosts":[]`) || !strings.Contains(text, `"writerComments":[]`) {
		t.Errorf("view: %+v", viewed)
	}

	// 열쇠가 없으면 글쓴이도 관리자도 고치지 못하고, 관리자는 지울 수만 있다.
	change := map[string]string{"postUid": fmt.Sprint(post)}
	lab.refused("the writer without the key", lab.form("PATCH", "/editor/modify", writer, "", change, "", nil, ""))
	lab.refused("another key", lab.form("PATCH", "/editor/modify", writer, other, change, "", nil, ""))
	lab.refused("an administrator editing", lab.form("PATCH", "/editor/modify", 1, "", change, "", nil, ""))
	lab.refused("loading without the key", lab.send("GET", fmt.Sprintf("/editor/load/post?boardUid=%d&postUid=%d", lab.board, post), 1, "", "", nil))
	lab.refused("an administrator editing a comment", lab.json("PATCH", "/comment/modify", 1, "", edited))
	removal := fmt.Sprintf("/comment/remove?boardUid=%d&removeTargetUid=", lab.board)
	lab.refused("removing another comment", lab.send("DELETE", removal+fmt.Sprint(second), writer, key, "", nil))
	if got := lab.send("DELETE", removal+fmt.Sprint(third), writer, key, "", nil); !got.Success || lab.text("SELECT content FROM {p}comment WHERE uid = ?", third) != "" {
		t.Errorf("remove a comment: %+v", got)
	}
	target := map[string]any{"boardUid": lab.board, "postUid": post}
	lab.refused("removing without the key", lab.json("DELETE", "/board/remove/post", writer, "", target))

	// 누가 눌렀는지 남는 기능은 꺼진다.
	for name, got := range map[string]reply{
		"a reaction":         lab.json("PATCH", "/board/reaction", reader, "", map[string]any{"boardUid": lab.board, "postUid": post, "reaction": "like"}),
		"a like":             lab.json("PATCH", "/board/like", reader, "", map[string]any{"boardUid": lab.board, "postUid": post, "liked": true}),
		"a comment reaction": lab.json("PATCH", "/comment/reaction", reader, "", map[string]any{"boardUid": lab.board, "commentUid": second, "reaction": "like"}),
		"a scrap":            lab.json("PUT", "/board/scrap", reader, "", map[string]any{"postUid": post, "on": true}),
		"a draft":            lab.json("PUT", "/editor/draft", reader, "", map[string]any{"boardUid": lab.board, "title": "a", "data": "{}"}),
		"a helpful mark":     lab.json("POST", "/comment/helpful", reader, "", map[string]any{"commentUid": second}),
		"a sticker":          lab.json("POST", "/comment/write", reader, other, map[string]any{"boardUid": lab.board, "postUid": post, "stickerUid": 1}),
	} {
		lab.refused(name, got)
	}

	// 쓴 브라우저가 지우면 내용과 열쇠까지 사라진다.
	if got := lab.json("DELETE", "/board/remove/post", writer, key, target); !got.Success {
		t.Fatalf("remove: %+v", got)
	}
	if lab.text("SELECT CONCAT(title, content) FROM {p}post WHERE uid = ?", post) != "" ||
		lab.count("SELECT COUNT(*) FROM {p}comment WHERE post_uid = ? AND content <> ''", post)+lab.count("SELECT COUNT(*) FROM {p}anonymous_key")+lab.count("SELECT COUNT(*) FROM {p}file") > 0 {
		t.Error("a removed anonymous post left its content")
	}
	if got := lab.numbers(memberColumns, "= ?", writer); !maps.Equal(got, before) {
		t.Error("removing the post left the writer's number")
	}
}

func TestAnonymousBoardManagementMySQL(t *testing.T) {
	lab, member, _, _ := newAnonymousLab(t)
	writer := member("writer")
	key := strings.Repeat("c3", 32)
	enable := func(board uint) reply {
		return lab.json("PUT", "/admin/board/anonymous", 1, "", map[string]any{"boardUid": board})
	}
	named := lab.uid(lab.form("POST", "/editor/write", writer, "", nil, "", nil, ""))
	lab.refused("a board with posts", enable(lab.board))
	if got := lab.json("DELETE", "/board/remove/post", writer, "", map[string]any{"boardUid": lab.board, "postUid": named}); !got.Success {
		t.Fatalf("remove: %+v", got)
	}
	lab.refused("a board that had posts", enable(lab.board))

	copied := lab.uid(lab.json("POST", "/admin/board/copy", 1, "", map[string]any{"boardUid": lab.board, "id": "hush", "name": "hush"}))
	if got := enable(copied); !got.Success || !strings.Contains(string(got.Result), `"anonymous":true`) {
		t.Fatalf("enable: %+v", got)
	}
	if got := enable(copied); !got.Success {
		t.Fatalf("enable twice: %+v", got)
	}
	shared := uint(lab.count("SELECT user_uid FROM {p}anonymous_board WHERE board_uid = ?", copied))
	for user, anonymous := range map[uint]bool{shared: true, writer: false} {
		got := lab.send("GET", fmt.Sprintf("/auth/user/info?targetUserUid=%d", user), writer, "", "", nil)
		if !got.Success || strings.Contains(string(got.Result), `"anonymous":true`) != anonymous {
			t.Errorf("member %d: %s", user, got.Result)
		}
	}
	source, plain := lab.board, lab.uid(lab.form("POST", "/editor/write", writer, "", nil, "", nil, ""))
	lab.board, lab.category = copied, uint(lab.count("SELECT uid FROM {p}board_category WHERE board_uid = ? LIMIT 1", copied))

	again := lab.uid(lab.json("POST", "/admin/board/copy", 1, "", map[string]any{"boardUid": copied, "id": "murmur", "name": "murmur"}))
	if uint(lab.count("SELECT user_uid FROM {p}anonymous_board WHERE board_uid = ?", again)) != shared {
		t.Error("a copied anonymous board is not anonymous")
	}
	post := lab.uid(lab.form("POST", "/editor/write", writer, key, nil, "", nil, ""))
	for _, target := range [][3]uint{{copied, source, post}, {source, copied, plain}} {
		lab.refused("moving", lab.json("POST", "/board/manage", 1, "", map[string]any{"boardUid": target[0], "targetBoardUid": target[1], "postUids": []uint{target[2]}, "action": "move"}))
		lab.refused("copying", lab.json("POST", "/board/manage", 1, "", map[string]any{"boardUid": target[0], "targetBoardUid": target[1], "postUids": []uint{target[2]}, "action": "copy"}))
	}
	lab.refused("secret posts", lab.json("PUT", "/admin/board/rule", 1, "", map[string]any{"boardUid": copied, "rule": map[string]any{"ownOnly": true}}))
	lab.refused("mail for new posts", lab.json("PUT", "/admin/board/rule", 1, "", map[string]any{"boardUid": copied, "rule": map[string]any{"mailNewPost": true}}))
	if got := lab.json("PUT", "/admin/board/rule", 1, "", map[string]any{"boardUid": copied, "rule": map[string]any{"lockCommented": true}}); !got.Success {
		t.Fatalf("rule: %+v", got)
	}
	if lab.count("SELECT COUNT(*) FROM {p}anonymous_board WHERE board_uid = ?", copied) != 1 {
		t.Error("saving the rules turned the board back")
	}
	lab.refused("removing the shared member", lab.send("DELETE", fmt.Sprintf("/admin/user/remove?userUid=%d", shared), 1, "", "", nil))
	lab.refused("restricting the shared member", lab.json("POST", "/admin/report/sanction", 1, "", map[string]any{"userUid": shared, "scopes": []int{0}, "days": 1, "reason": "시험"}))

	// 공지는 관리자 이름으로 남는다. 자기 댓글만 있는 글은 잠기지 않는다.
	notice := lab.uid(lab.form("POST", "/editor/write", 1, "", map[string]string{"isNotice": "true"}, "", nil, ""))
	if lab.count("SELECT user_uid FROM {p}post WHERE uid = ?", notice) != 1 {
		t.Error("a notice is not under the manager's name")
	}
	body := map[string]any{"boardUid": copied, "postUid": post, "content": "<p>열 글자가 넘는 댓글입니다</p>"}
	change := map[string]string{"postUid": fmt.Sprint(post)}
	lab.uid(lab.json("POST", "/comment/write", writer, key, body))
	if got := lab.form("PATCH", "/editor/modify", writer, key, change, "", nil, ""); !got.Success {
		t.Errorf("own comment locked the post: %+v", got)
	}
	lab.uid(lab.json("POST", "/comment/write", writer, strings.Repeat("d4", 32), body))
	lab.refused("a post with another person's comment", lab.form("PATCH", "/editor/modify", writer, key, change, "", nil, ""))

	// 관리자가 지우면 휴지통에 들어가고 되살릴 수 있다.
	if got := lab.json("DELETE", "/board/remove/post", 1, "", map[string]any{"boardUid": copied, "postUid": post}); !got.Success || lab.count("SELECT COUNT(*) FROM {p}post_trash WHERE post_uid = ?", post) != 1 {
		t.Errorf("remove by a manager: %+v", got)
	}
	// 한 시간에 쓸 수 있는 글은 다섯 편이다.
	written := 1
	for range 10 {
		if lab.form("POST", "/editor/write", writer, key, nil, "", nil, "").Success {
			written++
		}
	}
	if written > 5 {
		t.Errorf("%d posts in an hour", written)
	}
}
