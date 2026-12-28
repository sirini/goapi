package gnuboard

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	postBunch    = 300
	commentBunch = 1000
	// 관리자는 새로 설치할 때 만든 1번 회원이다. 그누보드 최고관리자의 글은 이 회원의 글이 된다.
	adminUid uint32 = 1
)

type person struct {
	uid  uint32
	name string
}

type writer struct {
	src      *source
	db       *sql.DB
	prefix   string
	plan     *plan
	report   *report
	people   map[string]uint32 // 소문자로 바꾼 그누보드 아이디 → 회원 번호
	guest    uint32
	workers  int
	nextFile atomic.Uint32
	written  atomic.Int64
}

func (w *writer) q(query string) string { return strings.ReplaceAll(query, "{p}", w.prefix) }

// bulk은 여러 줄을 한 번에 저장한다.
type bulk struct {
	head  string
	width int
	args  []any
	size  int
}

func (w *writer) bulk(verb, table string, columns ...string) *bulk {
	return &bulk{head: verb + " INTO `" + w.prefix + table + "` (`" + strings.Join(columns, "`, `") + "`) VALUES ", width: len(columns)}
}

func (b *bulk) add(values ...any) {
	b.args = append(b.args, values...)
	for _, value := range values {
		if text, ok := value.(string); ok {
			b.size += len(text)
		}
	}
}

func (b *bulk) rows() int { return len(b.args) / b.width }

type executor interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func (b *bulk) save(db executor) error {
	// 한 번에 보내는 양을 서버 한도(보통 16MB 이상)보다 훨씬 작게 나눈다.
	per := max(1, min(500, b.rows()))
	if b.rows() > 0 && b.size > 4<<20 {
		per = max(1, per*(4<<20)/b.size)
	}
	mark := "(" + strings.TrimSuffix(strings.Repeat("?,", b.width), ",") + ")"
	for args := range slices.Chunk(b.args, per*b.width) {
		query := b.head + strings.TrimSuffix(strings.Repeat(mark+",", len(args)/b.width), ",")
		if _, err := db.Exec(query, args...); err != nil {
			return err
		}
	}
	b.args, b.size = b.args[:0], 0
	return nil
}

func saveAll(tx executor, list ...*bulk) error {
	for _, b := range list {
		if err := b.save(tx); err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) inTx(work func(*sql.Tx) error) error {
	tx, err := w.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// run은 사진 처리를 뺀 모든 내용을 저장한다.
func (w *writer) run() error {
	steps := []struct {
		name string
		work func() error
	}{
		{"표 준비", w.prepareTables},
		{"회원", w.writeMembers},
		{"그룹과 게시판", w.writeBoards},
		{"글", w.writePosts},
		{"댓글", w.writeComments},
		{"추천", w.writeLikes},
		{"쪽지", w.writeMemos},
	}
	for _, step := range steps {
		started := time.Now()
		w.written.Store(0)
		if err := step.work(); err != nil {
			return fmt.Errorf("%s 저장: %w", step.name, err)
		}
		if count := w.written.Load(); count > 0 {
			w.report.say("  %s %s개 (%s)", step.name, comma(int(count)), time.Since(started).Round(100*time.Millisecond))
		}
	}
	return nil
}

func (w *writer) prepareTables() error {
	if _, err := w.db.Exec(w.q(filesTable)); err != nil {
		return err
	}
	longPost, longComment := 0, 0
	for _, b := range w.plan.boards {
		longPost, longComment = max(longPost, b.longPost), max(longComment, b.longComment)
	}
	if w.plan.answers > 0 {
		longComment = max(longComment, longPost)
	}
	// NUBO보다 긴 글이 있으면 자르지 않고 칸을 넓힌다. 아직 글이 없어 바로 끝난다.
	if longPost > 30000 {
		if _, err := w.db.Exec(w.q("ALTER TABLE {p}post MODIFY content MEDIUMTEXT")); err != nil {
			return err
		}
	}
	if longComment > 3000 {
		if _, err := w.db.Exec(w.q("ALTER TABLE {p}comment MODIFY content MEDIUMTEXT NOT NULL")); err != nil {
			return err
		}
	}
	return nil
}

func milli(second int64) int64 { return second * 1000 }

// ImportedPassword는 회원 표의 비밀번호 칸에 두는 표시다. 실제 값은 imported_member에 있다.
const importedPassword = models.ImportedPassword

func (w *writer) writeMembers() error {
	var adminEmail, adminName string
	if err := w.db.QueryRow(w.q("SELECT id, name FROM {p}user WHERE uid = ?"), adminUid).Scan(&adminEmail, &adminName); err != nil {
		return err
	}
	emails, names := map[string]bool{strings.ToLower(adminEmail): true}, map[string]bool{strings.ToLower(adminName): true}
	unique := func(taken map[string]bool, value string, next func(int) string) string {
		for i := 2; taken[strings.ToLower(value)]; i++ {
			value = next(i)
		}
		taken[strings.ToLower(value)] = true
		return value
	}
	users := w.bulk("INSERT", "user", "uid", "id", "name", "password", "profile", "level", "point", "signature", "signup", "signin", "blocked")
	logins := w.bulk("INSERT", "imported_member", "user_uid", "login_id", "password")
	photos := w.bulk("INSERT IGNORE", "import_file", filesColumns...)
	uid, noEmail, sameEmail := adminUid, 0, 0

	// 메일이 겹치면 최근에 로그인한 회원이 그 메일을 갖는다.
	owner := make(map[string]int)
	for i, m := range w.plan.members {
		if key := strings.ToLower(strings.TrimSpace(m.email)); key != "" && !m.left {
			if other, found := owner[key]; !found || w.plan.members[other].signin < m.signin {
				owner[key] = i
			}
		}
	}
	for i, m := range w.plan.members {
		key := strings.ToLower(m.id)
		if _, found := w.people[key]; found {
			continue
		}
		point := 0
		if w.plan.usePoint {
			point = max(0, m.point)
		}
		if strings.EqualFold(m.id, w.plan.admin) {
			w.people[key] = adminUid
			// 이름을 정하지 않은 관리자에게만 그누보드에서 쓰던 이름을 준다.
			name := adminName
			if nick := cutEscaped(html.UnescapeString(m.nick), 30); adminName == "Admin" && nick != "" {
				name = nick
			}
			names[strings.ToLower(name)] = true
			if _, err := w.db.Exec(w.q("UPDATE {p}user SET name = ?, point = ? WHERE uid = ?"), name, point, adminUid); err != nil {
				return err
			}
			logins.add(adminUid, m.id, "")
			continue
		}
		uid++
		w.people[key] = uid
		nick := cutEscaped(html.UnescapeString(m.nick), 30)
		if nick == "" {
			nick = cutEscaped(m.id, 30)
		}
		name := unique(names, nick, func(i int) string {
			return fmt.Sprintf("%s_%d", cutEscaped(html.UnescapeString(nick), 24), i)
		})
		if name != nick && !m.left {
			w.report.warn("별명이 겹쳐 회원 %s의 별명을 %s(으)로 바꿨습니다.", m.id, name)
		}
		email, password := "", ""
		if !m.left {
			email = strings.TrimSpace(m.email)
			password = importedPassword
			parsed, err := mail.ParseAddress(email)
			switch lower := strings.ToLower(email); {
			case err != nil || parsed.Address != email || len(email) > 100 || !utils.IsValidEmail(email):
				noEmail++
				email = ""
			case emails[lower] || owner[lower] != i:
				sameEmail++
				w.report.warn("메일 주소가 겹쳐 회원 %s의 주소를 비웠습니다. 예전 아이디로 로그인할 수 있습니다.", m.id)
				email = ""
			}
			if email == "" {
				// 메일로 로그인하는 NUBO에서 빈 값 대신 쓴다. .invalid로는 메일이 절대 나가지 않는다.
				email = fmt.Sprintf("member%d@no-email.invalid", uid)
			}
			emails[strings.ToLower(email)] = true
			logins.add(uid, m.id, m.password)
			if relative := memberImage(w.src.dataDir, m.id); relative != "" {
				w.queue(photos, fileJob{kind: fileProfile, source: relative, user: uid, second: max(m.signup, 0)})
			}
		}
		users.add(uid, email, name, password, "", min(9, max(0, m.level-1)), point,
			cutEscaped(utils.PlainText(m.signature), 300), milli(m.signup), milli(m.signin), m.left || m.blocked)
		w.written.Add(1)
		if users.rows() >= 1000 {
			if err := w.inTx(func(tx *sql.Tx) error { return saveAll(tx, users, logins, photos) }); err != nil {
				return err
			}
		}
	}
	if w.plan.guestPosts > 0 || w.hasGuestComments() {
		uid++
		w.guest = uid
		users.add(uid, "guest@no-email.invalid", unique(names, "손님", func(i int) string { return fmt.Sprintf("손님_%d", i) }), "", "", 0, 0, "", time.Now().UnixMilli(), 0, true)
	}
	if noEmail > 0 {
		w.report.say("  메일 주소가 없거나 잘못된 회원 %s명은 예전 아이디로만 로그인할 수 있습니다.", comma(noEmail))
	}
	return w.inTx(func(tx *sql.Tx) error { return saveAll(tx, users, logins, photos) })
}

func (w *writer) hasGuestComments() bool {
	for _, b := range w.plan.boards {
		var one int
		if err := w.src.db.QueryRow("SELECT 1 FROM " + w.src.table(b.table()) + " WHERE wr_is_comment = 1 AND mb_id = '' LIMIT 1").Scan(&one); err == nil {
			return true
		}
	}
	return false
}

var safeMemberID = regexp.MustCompile(`^[A-Za-z0-9_]{2,20}$`)

func memberImage(dataDir, id string) string {
	if !safeMemberID.MatchString(id) {
		return ""
	}
	relative := "member_image/" + id[:2] + "/" + id + ".gif"
	if info, err := os.Stat(filepath.Join(dataDir, relative)); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return relative
}

// userOf는 글쓴이의 회원 번호다. 비회원이면 '손님' 회원의 번호와 함께 본문에 적을 이름을 돌려준다.
func (w *writer) userOf(id, name string) (uint32, string) {
	if uid := w.people[strings.ToLower(strings.TrimSpace(id))]; uid > 0 {
		return uid, ""
	}
	if name = strings.TrimSpace(html.UnescapeString(name)); name == "" {
		name = "이름 없음"
	}
	return w.guest, name
}

func (w *writer) adminOf(id string) uint32 {
	if uid := w.people[strings.ToLower(strings.TrimSpace(id))]; uid > 0 {
		var blocked bool
		if err := w.db.QueryRow(w.q("SELECT blocked FROM {p}user WHERE uid = ?"), uid).Scan(&blocked); err == nil && !blocked {
			return uid
		}
	}
	return adminUid
}

func (w *writer) writeBoards() error {
	groups := make(map[string]int64)
	for _, g := range w.plan.groups {
		var uid int64
		err := w.db.QueryRow(w.q("SELECT uid FROM {p}group WHERE id = ? LIMIT 1"), g.id).Scan(&uid)
		if errors.Is(err, sql.ErrNoRows) {
			var result sql.Result
			if result, err = w.db.Exec(w.q("INSERT INTO {p}group (id, admin_uid, timestamp) VALUES (?, ?, ?)"), g.id, w.adminOf(g.admin), time.Now().UnixMilli()); err == nil {
				uid, err = result.LastInsertId()
			}
		}
		if err != nil {
			return err
		}
		groups[strings.ToLower(g.id)] = uid
	}
	var fallback int64
	if err := w.db.QueryRow(w.q("SELECT MIN(uid) FROM {p}group")).Scan(&fallback); err != nil {
		return err
	}
	for _, b := range w.plan.boards {
		if err := w.writeBoard(b, cmpOr(groups[strings.ToLower(b.group)], fallback)); err != nil {
			return fmt.Errorf("%s: %w", b.id, err)
		}
		w.written.Add(1)
	}
	return nil
}

func cmpOr(first, second int64) int64 {
	if first != 0 {
		return first
	}
	return second
}

func (w *writer) writeBoard(b *board, groupUid int64) error {
	level := func(value int) int { return min(9, max(0, value-1)) }
	list, view := level(b.levels[0]), level(b.levels[1])
	if b.locked != "" {
		list, view = 9, 9
		w.report.warn("게시판 %s은 %s이라 최고 레벨만 보도록 잠갔습니다. 공개해도 되는지 확인한 뒤 관리자 화면에서 레벨을 바꿔 주세요.", b.id, b.locked)
	}
	subject := utils.PlainText(b.subject)
	if subject == "" {
		subject = b.id
	}
	name, info := cutEscaped(subject, 20), ""
	if utf8.RuneCountInString(subject) > 20 {
		info = cutEscaped(subject, 100)
	}
	pageRows := b.pageRows
	if pageRows < 5 || pageRows > 100 {
		pageRows = 20
	}
	values := []any{groupUid, w.adminOf(b.admin), b.kind, name, info, pageRows, b.useCategory, list, view,
		max(1, level(b.levels[2])), max(1, level(b.levels[3])), level(b.levels[4])}
	points := b.points
	if !w.plan.usePoint {
		points = [4]int{}
	}
	for _, point := range points {
		values = append(values, point)
	}
	var uid int64
	err := w.db.QueryRow(w.q("SELECT uid FROM {p}board WHERE id = ? LIMIT 1"), b.id).Scan(&uid)
	switch {
	case err == nil:
		// 설치할 때 생긴 빈 게시판과 이름이 같으면 그 자리에 옮긴다.
		_, err = w.db.Exec(w.q(`UPDATE {p}board SET group_uid = ?, admin_uid = ?, type = ?, name = ?, info = ?, row_count = ?, use_category = ?,
			level_list = ?, level_view = ?, level_write = ?, level_comment = ?, level_download = ?,
			point_view = ?, point_write = ?, point_comment = ?, point_download = ? WHERE uid = ?`), append(values, uid)...)
		if err == nil {
			_, err = w.db.Exec(w.q("DELETE FROM {p}board_category WHERE board_uid = ?"), uid)
		}
	case errors.Is(err, sql.ErrNoRows):
		var result sql.Result
		result, err = w.db.Exec(w.q(`INSERT INTO {p}board (group_uid, admin_uid, type, name, info, row_count, use_category,
			level_list, level_view, level_write, level_comment, level_download, point_view, point_write, point_comment, point_download, id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), append(values, b.id)...)
		if err == nil {
			uid, err = result.LastInsertId()
		}
	}
	if err != nil {
		return err
	}
	b.uid = uint32(uid)

	// 분류를 고르지 않은 글도 NUBO에서는 분류가 있어야 한다.
	basic := "일반"
	if len(b.categories) > 0 {
		basic = "기타"
	}
	names := make(map[string]uint32)
	categories := slices.Clone(b.categories)
	if b.uncategorized || len(categories) == 0 {
		categories = append(categories, "")
	}
	for _, category := range categories {
		label := cutEscaped(html.UnescapeString(category), 30)
		if category == "" {
			label = basic
		}
		if existing := names[label]; existing > 0 {
			b.categoryUid[category] = existing
			continue
		}
		result, err := w.db.Exec(w.q("INSERT INTO {p}board_category (board_uid, name) VALUES (?, ?)"), b.uid, label)
		if err != nil {
			return err
		}
		inserted, err := result.LastInsertId()
		if err != nil {
			return err
		}
		names[label], b.categoryUid[category] = uint32(inserted), uint32(inserted)
	}
	return nil
}

type article struct {
	wr                                                     uint32
	category, option, subject, content, link1, link2, slug string
	author, name                                           string
	hit                                                    int64
	files                                                  []attachment
}

type attachment struct{ name, stored, caption, remote string }

func (w *writer) writePosts() error {
	return w.parallel(func(ctx context.Context, send func(func() error) error) error {
		for _, b := range w.plan.boards {
			titles := b.replyParents()
			var last uint32
			for {
				list, err := w.readArticles(b, "wr_is_comment = 0 AND wr_id > ? ORDER BY wr_id LIMIT ?", last, postBunch)
				if err != nil {
					return fmt.Errorf("%s: %w", b.id, err)
				}
				if len(list) == 0 {
					break
				}
				last = list[len(list)-1].wr
				if err := send(func() error { return w.savePosts(b, list, titles) }); err != nil {
					return err
				}
				if len(list) < postBunch {
					break
				}
			}
		}
		return nil
	})
}

// parallel은 한 곳에서 차례로 읽고 여러 곳에서 나눠 저장한다. 하나라도 실패하면 모두 멈춘다.
func (w *writer) parallel(read func(ctx context.Context, send func(func() error) error) error) error {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	jobs := make(chan func() error, w.workers)
	var wg sync.WaitGroup
	for range w.workers {
		wg.Go(func() {
			for job := range jobs {
				if ctx.Err() != nil {
					continue
				}
				if err := job(); err != nil {
					cancel(err)
				}
			}
		})
	}
	err := read(ctx, func(job func() error) error {
		select {
		case jobs <- job:
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	})
	close(jobs)
	wg.Wait()
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}

func (w *writer) readArticles(b *board, where string, args ...any) ([]article, error) {
	rows, err := w.src.db.Query("SELECT wr_id, wr_hit, "+w.src.pick(b.table(), "ca_name", "wr_option", "wr_subject", "wr_content",
		"wr_link1", "wr_link2", "wr_seo_title", "mb_id", "wr_name")+" FROM "+w.src.table(b.table())+" WHERE "+where, args...)
	if err != nil {
		return nil, err
	}
	list := make([]article, 0, postBunch)
	at := make(map[uint32]int)
	for rows.Next() {
		var a article
		if err := rows.Scan(&a.wr, &a.hit, &a.category, &a.option, &a.subject, &a.content, &a.link1, &a.link2, &a.slug, &a.author, &a.name); err != nil {
			_ = rows.Close()
			return nil, err
		}
		at[a.wr] = len(list)
		list = append(list, a)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil || len(list) == 0 {
		return list, err
	}
	in, ids := inList(list, func(a article) any { return a.wr })
	rows, err = w.src.db.Query("SELECT wr_id, "+w.src.pick("board_file", "bf_source", "bf_file", "bf_content", "bf_fileurl")+" FROM "+w.src.table("board_file")+
		" WHERE bo_table = ? AND wr_id IN ("+in+") ORDER BY wr_id, bf_no", append([]any{b.id}, ids...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var wr uint32
		var file attachment
		if err := rows.Scan(&wr, &file.name, &file.stored, &file.caption, &file.remote); err != nil {
			return nil, err
		}
		list[at[wr]].files = append(list[at[wr]].files, file)
	}
	return list, rows.Err()
}

func inList[T any](list []T, value func(T) any) (string, []any) {
	args := make([]any, len(list))
	for i, item := range list {
		args[i] = value(item)
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(list)), ","), args
}

type replyKey struct {
	num   int32
	reply [10]byte
}

// replyParents는 답변글이 있는 묶음의 글만 모아 원글을 찾을 수 있게 한다.
func (b *board) replyParents() map[replyKey]uint32 {
	nums := make(map[int32]bool)
	for i := range b.rows {
		if r := &b.rows[i]; r.is(flagPost) && r.reply[0] != 0 {
			nums[r.num] = true
		}
	}
	index := make(map[replyKey]uint32)
	for i := range b.rows {
		if r := &b.rows[i]; r.is(flagPost) && nums[r.num] {
			index[replyKey{r.num, r.reply}] = r.wr
		}
	}
	return index
}

func parentPost(index map[replyKey]uint32, r *row) uint32 {
	key := replyKey{r.num, r.reply}
	for length := len(r.replyKey()) - 1; length >= 0; length-- {
		clear(key.reply[length:])
		if wr := index[key]; wr > 0 {
			return wr
		}
	}
	return 0
}

func (w *writer) savePosts(b *board, list []article, index map[replyKey]uint32) error {
	parents, err := w.parentTitles(b, list, index)
	if err != nil {
		return err
	}
	posts := w.bulk("INSERT", "post", "uid", "board_uid", "user_uid", "category_uid", "title", "content", "submitted", "modified", "hit", "status")
	links := w.bulk("INSERT", "imported_post", "board", "old_id", "post_uid", "slug_key")
	files := w.bulk("INSERT", "file", "uid", "board_uid", "post_uid", "name", "path", "timestamp")
	captions := w.bulk("INSERT", "image_description", "file_uid", "post_uid", "description", "written")
	jobs := w.bulk("INSERT IGNORE", "import_file", filesColumns...)
	count := 0
	for i := range list {
		a := &list[i]
		r := b.find(a.wr)
		if r == nil || r.is(flagSkip) {
			continue // 계획을 세운 뒤에 올라온 글
		}
		slug := ""
		if w.plan.slugs && a.slug != "" {
			slug = utils.ImportedSlugKey(a.slug)
		}
		if r.is(flagAnswer) {
			links.add(b.id, a.wr, b.find(r.parentWr).uid, slug)
			continue
		}
		user, guest := w.userOf(a.author, a.name)
		saved := w.convertArticle(b, a, r, r.uid, user, false)
		content := saved.content
		if guest != "" {
			content = guestLine(guest) + content
		}
		if parent := parents[a.wr]; parent != "" {
			content = parent + content
		}
		status := models.CONTENT_NORMAL
		if r.is(flagSecret) {
			status = models.CONTENT_SECRET
		} else if b.notices[a.wr] {
			status = models.CONTENT_NOTICE
		}
		category := b.categoryUid[strings.TrimSpace(a.category)]
		if category == 0 {
			category = b.categoryUid[""]
		}
		title := cutEscaped(html.UnescapeString(a.subject), 299)
		if title == "" {
			title = "(제목 없음)"
		}
		posts.add(r.uid, b.uid, user, category, title, content, milli(int64(r.second)), 0, max(0, a.hit), status)
		links.add(b.id, a.wr, r.uid, slug)
		for _, file := range saved.files {
			files.add(file.job.file, b.uid, r.uid, file.name, file.job.target(), milli(int64(r.second)))
			if file.caption != "" {
				captions.add(file.job.file, r.uid, file.caption, 1)
			}
			w.report.attachments.Add(1)
		}
		for _, job := range saved.jobs {
			w.queue(jobs, job)
		}
		count++
	}
	if err := w.inTx(func(tx *sql.Tx) error { return saveAll(tx, posts, links, files, captions, jobs) }); err != nil {
		return fmt.Errorf("%s 게시판 %d번 글 근처: %w", b.id, list[0].wr, err)
	}
	w.written.Add(int64(count))
	return nil
}

func guestLine(name string) string {
	return "<p><strong>" + cutEscaped(name, 60) + "</strong> (비회원)</p>"
}

// parentTitles는 답변글 맨 위에 넣을 원글 링크를 만든다. NUBO에는 답변글이 목록에서 묶이지 않기 때문이다.
func (w *writer) parentTitles(b *board, list []article, index map[replyKey]uint32) (map[uint32]string, error) {
	parents := make(map[uint32]uint32)
	need := make([]uint32, 0)
	for i := range list {
		if r := b.find(list[i].wr); r != nil && r.is(flagPost) && r.reply[0] != 0 {
			if wr := parentPost(index, r); wr > 0 {
				parents[r.wr] = wr
				need = append(need, wr)
			}
		}
	}
	result := make(map[uint32]string)
	if len(need) == 0 {
		return result, nil
	}
	in, ids := inList(need, func(wr uint32) any { return wr })
	rows, err := w.src.db.Query("SELECT wr_id, wr_subject FROM "+w.src.table(b.table())+" WHERE wr_id IN ("+in+")", ids...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	subjects := make(map[uint32]string)
	for rows.Next() {
		var wr uint32
		var subject string
		if err := rows.Scan(&wr, &subject); err != nil {
			return nil, err
		}
		subjects[wr] = subject
	}
	for wr, parent := range parents {
		up := b.find(parent)
		label := cutEscaped(html.UnescapeString(subjects[parent]), 120)
		if up.is(flagSecret) || label == "" {
			label = "원글 보기"
		} else {
			label = "원글: " + label
		}
		result[wr] = fmt.Sprintf(`<p><a href="/board/%s/%d">%s</a></p>`, b.id, up.uid, label)
	}
	return result, rows.Err()
}

type savedFile struct {
	job           fileJob
	name, caption string
}

type converted struct {
	content string
	files   []savedFile // 첨부로 보이는 파일
	jobs    []fileJob   // 복사할 모든 파일
}

// convertArticle은 본문과 첨부를 함께 바꾼다. inline이면 첨부를 둘 곳이 없는 댓글이므로 본문 끝에 붙인다.
func (w *writer) convertArticle(b *board, a *article, r *row, post, user uint32, inline bool) converted {
	result := converted{}
	base := fileJob{board: b.uid, user: user, post: post, second: int64(r.second)}
	files := make([]*savedFile, len(a.files))
	hasPhoto := false
	for i, file := range a.files {
		if file.stored == "" {
			continue
		}
		source := "file/" + b.id + "/" + path.Base(file.stored)
		if !w.exists(source) {
			w.report.missingFiles.Add(1)
			where := ""
			if file.remote != "" {
				where = " 다른 저장소에 있는 파일입니다: " + file.remote
			}
			w.report.warn("첨부 파일이 없습니다: %s 게시판 %d번 글의 %s.%s", b.id, a.wr, file.name, where)
			continue
		}
		name := strings.TrimSpace(html.UnescapeString(file.name))
		if name == "" {
			name = path.Base(file.stored)
		} else if path.Ext(name) == "" {
			name += path.Ext(file.stored)
		}
		job := base
		job.kind, job.source, job.name = fileAttach, source, name
		if utils.IsImage(file.stored) && !utils.IsImage(name) {
			job.name = file.stored
		}
		hasPhoto = hasPhoto || utils.IsImage(job.name)
		files[i] = &savedFile{job: job, name: utils.CutString(name, 100), caption: utils.CutString(utils.PlainText(file.caption), 500)}
	}

	// 사진을 첨부하지 않고 본문에만 넣은 갤러리 글은 그 사진을 첨부로 바꿔야 목록에 사진이 나온다.
	promote := !inline && b.kind == models.BOARD_GALLERY && !hasPhoto
	inside := make(map[string]fileJob)
	order := make([]string, 0)
	converter := body{
		token: func(number int) string {
			if number >= len(files) || files[number] == nil || !utils.IsImage(files[number].job.name) {
				return ""
			}
			job := files[number].job
			job.kind = fileInline
			files[number] = nil
			inside[job.target()] = job
			order = append(order, job.target())
			return job.target()
		},
		asset: func(address string, image bool) (string, bool) {
			source := assetPath(address)
			if source == "" {
				return "", false
			}
			if !w.exists(source) {
				w.report.missingFiles.Add(1)
				w.report.warn("본문에 넣은 파일이 없습니다: %s 게시판 %d번 글의 %s", b.id, a.wr, source)
				return "", false
			}
			job := base
			job.kind, job.source, job.name = fileLink, source, path.Base(source)
			if image && utils.IsImage(job.name) {
				job.kind = fileInline
			}
			target := job.target()
			if _, found := inside[target]; !found {
				inside[target] = job
				order = append(order, target)
			}
			return target, true
		},
		takeImage: func(address string) bool {
			job, found := inside[address]
			if !found || !promote || job.kind != fileInline {
				return false
			}
			delete(inside, address)
			job.kind = fileAttach
			files = append(files, &savedFile{job: job, name: utils.CutString(job.name, 100)})
			w.report.promoted.Add(1)
			return true
		},
	}
	result.content = converter.convert(a.content, a.option)

	for _, address := range []string{a.link1, a.link2} {
		if link := siteLink(address); link != "" {
			escaped := utils.Escape(link)
			result.content += `<p>링크: <a href="` + escaped + `" target="_blank">` + escaped + `</a></p>`
		}
	}
	for _, file := range files {
		if file == nil {
			continue
		}
		if inline {
			file.job.kind = fileLink
			label := utils.Escape(file.name)
			if utils.IsImage(file.job.name) {
				file.job.kind = fileInline
				result.content += `<p><img src="` + file.job.target() + `" alt="` + label + `"></p>`
			} else {
				result.content += `<p>첨부: <a href="` + file.job.target() + `" target="_blank">` + label + `</a></p>`
			}
		} else {
			file.job.file = w.nextFile.Add(1)
			result.files = append(result.files, *file)
		}
		result.jobs = append(result.jobs, file.job)
	}
	for _, target := range order {
		if job, found := inside[target]; found {
			result.jobs = append(result.jobs, job)
			w.report.inlineImages.Add(1)
			delete(inside, target)
		}
	}
	return result
}

func (w *writer) exists(relative string) bool {
	info, err := os.Stat(filepath.Join(w.src.dataDir, filepath.FromSlash(relative)))
	return err == nil && info.Mode().IsRegular()
}

func (w *writer) writeComments() error {
	return w.parallel(func(ctx context.Context, send func(func() error) error) error {
		for _, b := range w.plan.boards {
			answers := make([]uint32, 0)
			for i := range b.rows {
				if b.rows[i].is(flagAnswer) {
					answers = append(answers, b.rows[i].wr)
				}
			}
			for bunch := range slices.Chunk(answers, postBunch) {
				in, ids := inList(bunch, func(wr uint32) any { return wr })
				list, err := w.readArticles(b, "wr_id IN ("+in+") ORDER BY wr_id", ids...)
				if err != nil {
					return err
				}
				if err := send(func() error { return w.saveAnswers(b, list) }); err != nil {
					return err
				}
			}
			var last uint32
			for {
				list, err := w.readArticles(b, "wr_is_comment = 1 AND wr_id > ? ORDER BY wr_id LIMIT ?", last, commentBunch)
				if err != nil {
					return fmt.Errorf("%s: %w", b.id, err)
				}
				if len(list) == 0 {
					break
				}
				last = list[len(list)-1].wr
				if err := send(func() error { return w.saveComments(b, list) }); err != nil {
					return err
				}
				if len(list) < commentBunch {
					break
				}
			}
		}
		return nil
	})
}

func (w *writer) commentBulk() *bulk {
	return w.bulk("INSERT", "comment", "uid", "reply_uid", "parent_uid", "depth", "board_uid", "post_uid", "user_uid", "content", "submitted", "modified", "status")
}

func commentStatus(secret bool, post *row) models.Status {
	// 비밀글에 달린 댓글은 글과 함께 이미 가려져 있다.
	if secret && !post.is(flagSecret) {
		return models.CONTENT_SECRET
	}
	return models.CONTENT_NORMAL
}

// 그누보드 댓글은 [http://주소.jpg]를 사진으로 보여 준다.
var commentPhotoPattern = regexp.MustCompile(`(?i)\[<a href="([^"]+\.(?:gif|png|jpe?g|bmp|webp))"[^>]*>[^<]*</a>\]`)

func (w *writer) saveComments(b *board, list []article) error {
	comments, jobs := w.commentBulk(), w.bulk("INSERT IGNORE", "import_file", filesColumns...)
	for i := range list {
		a := &list[i]
		r := b.find(a.wr)
		if r == nil || r.is(flagSkip) {
			continue
		}
		post := b.find(r.parentWr)
		user, guest := w.userOf(a.author, a.name)
		content := commentPhotoPattern.ReplaceAllString(plainToHTML(strings.ReplaceAll(a.content, "\r\n", "\n")), `<img src="$1">`)
		if strings.Contains(content, "<img") {
			// 사진 주소가 옛 서버의 파일이면 함께 옮긴다.
			a.content, a.option, a.files, a.link1, a.link2 = content, "html1", nil, "", ""
			saved := w.convertArticle(b, a, r, post.uid, user, true)
			content = saved.content
			for _, job := range saved.jobs {
				w.queue(jobs, job)
			}
		} else {
			content = utils.Sanitize(content)
		}
		if guest != "" {
			content = guestLine(guest) + content
		}
		comments.add(r.uid, r.root, r.parent, r.depth, b.uid, post.uid, user, content, milli(int64(r.second)), 0, commentStatus(r.is(flagSecret), post))
	}
	count := comments.rows()
	if err := w.inTx(func(tx *sql.Tx) error { return saveAll(tx, comments, jobs) }); err != nil {
		return fmt.Errorf("%s 게시판 %d번 댓글 근처: %w", b.id, list[0].wr, err)
	}
	w.written.Add(int64(count))
	return nil
}

// saveAnswers는 비밀 답변글을 원글의 댓글로 저장한다.
func (w *writer) saveAnswers(b *board, list []article) error {
	comments, jobs := w.commentBulk(), w.bulk("INSERT IGNORE", "import_file", filesColumns...)
	for i := range list {
		a := &list[i]
		r := b.find(a.wr)
		if r == nil || !r.is(flagAnswer) {
			continue
		}
		post := b.find(r.parentWr)
		user, guest := w.userOf(a.author, a.name)
		saved := w.convertArticle(b, a, r, post.uid, user, true)
		content := "<p><strong>" + cutEscaped(html.UnescapeString(a.subject), 250) + "</strong></p>" + saved.content
		if guest != "" {
			content = guestLine(guest) + content
		}
		for _, job := range saved.jobs {
			w.queue(jobs, job)
		}
		comments.add(r.uid, r.uid, 0, 0, b.uid, post.uid, user, content, milli(int64(r.second)), 0, commentStatus(true, post))
	}
	count := comments.rows()
	if err := w.inTx(func(tx *sql.Tx) error { return saveAll(tx, comments, jobs) }); err != nil {
		return err
	}
	w.written.Add(int64(count))
	return nil
}

func (w *writer) writeLikes() error {
	if !w.src.has("board_good") {
		return nil
	}
	boards := make(map[string]*board)
	for _, b := range w.plan.boards {
		boards[strings.ToLower(b.id)] = b
	}
	var last int64
	for {
		rows, err := w.src.db.Query("SELECT bg_id, bo_table, wr_id, mb_id, bg_datetime FROM "+w.src.table("board_good")+
			" WHERE bg_flag = 'good' AND bg_id > ? ORDER BY bg_id LIMIT 5000", last)
		if err != nil {
			return err
		}
		posts := w.bulk("INSERT IGNORE", "post_like", "board_uid", "post_uid", "user_uid", "liked", "reaction_type", "timestamp")
		comments := w.bulk("INSERT IGNORE", "comment_like", "board_uid", "comment_uid", "user_uid", "liked", "reaction_type", "timestamp")
		count := 0
		for rows.Next() {
			var table, id, datetime string
			var wr uint32
			if err := rows.Scan(&last, &table, &wr, &id, &datetime); err != nil {
				_ = rows.Close()
				return err
			}
			count++
			b, user := boards[strings.ToLower(table)], w.people[strings.ToLower(id)]
			if b == nil || user == 0 {
				continue
			}
			r := b.find(wr)
			if r == nil || r.is(flagSkip) {
				continue
			}
			target := comments
			if r.is(flagPost) {
				target = posts
			}
			target.add(b.uid, r.uid, user, 1, models.REACTION_LIKE, milli(parseTime(datetime)))
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		w.written.Add(int64(posts.rows() + comments.rows()))
		if err := w.inTx(func(tx *sql.Tx) error { return saveAll(tx, posts, comments) }); err != nil {
			return err
		}
		if count < 5000 {
			return nil
		}
	}
}

// writeMemos는 쪽지를 대화로 옮긴다. 그누보드는 같은 쪽지를 보낸 쪽과 받은 쪽에 하나씩 두므로 받은 쪽만 읽는다.
func (w *writer) writeMemos() error {
	if !w.src.has("memo") {
		return nil
	}
	received := ""
	if w.src.columns[w.src.prefix+"memo"]["me_type"] {
		received = " AND me_type = 'recv'"
	}
	var last int64
	for {
		rows, err := w.src.db.Query("SELECT me_id, me_recv_mb_id, me_send_mb_id, me_send_datetime, me_read_datetime, me_memo FROM "+w.src.table("memo")+
			" WHERE me_id > ?"+received+" ORDER BY me_id LIMIT 2000", last)
		if err != nil {
			return err
		}
		chats := w.bulk("INSERT", "chat", "to_uid", "from_uid", "message", "timestamp", "read_at", "post_uid")
		count := 0
		for rows.Next() {
			var to, from, sent, read, text string
			if err := rows.Scan(&last, &to, &from, &sent, &read, &text); err != nil {
				_ = rows.Close()
				return err
			}
			count++
			toUid, fromUid := w.people[strings.ToLower(to)], w.people[strings.ToLower(from)]
			text = strings.TrimSpace(html.UnescapeString(text))
			if toUid == 0 || fromUid == 0 || text == "" {
				continue
			}
			for text != "" {
				part := utils.CutString(text, 2000)
				for utf8.RuneCountInString(utils.Escape(part)) > 2000 {
					part = utils.CutString(part, utf8.RuneCountInString(part)*3/4)
				}
				chats.add(toUid, fromUid, utils.Escape(part), milli(parseTime(sent)), milli(parseTime(read)), 0)
				text = text[len(part):]
			}
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		w.written.Add(int64(chats.rows()))
		if err := w.inTx(func(tx *sql.Tx) error { return saveAll(tx, chats) }); err != nil {
			return err
		}
		if count < 2000 {
			return nil
		}
	}
}

func hashName(text string) string {
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:8])
}
