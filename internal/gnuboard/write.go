package gnuboard

import (
	"context"
	"database/sql"
	"fmt"
	"html"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	postBunch    = 300
	commentBunch = 1000
)

type writer struct {
	*importer.Writer
	src    *importer.Source
	plan   *plan
	people *importer.People
}

// Write는 사진 처리를 뺀 모든 내용을 저장한다.
func (p *plan) Write(base *importer.Writer) error {
	w := &writer{Writer: base, src: p.src, plan: p}
	return w.RunSteps([]importer.Step{
		{Name: "표 준비", Work: w.prepareTables},
		{Name: "회원", Work: w.writeMembers},
		{Name: "그룹과 게시판", Work: w.writeBoards},
		{Name: "글", Work: w.writePosts},
		{Name: "댓글", Work: w.writeComments},
		{Name: "추천", Work: w.writeLikes},
		{Name: "쪽지", Work: w.writeMemos},
	})
}

func (w *writer) prepareTables() error {
	longPost, longComment := 0, 0
	for _, b := range w.plan.boards {
		longPost, longComment = max(longPost, b.longPost), max(longComment, b.longComment)
	}
	if w.plan.answers > 0 {
		longComment = max(longComment, longPost)
	}
	return w.PrepareTables(longPost, longComment)
}

func memberKey(id string) string { return strings.ToLower(strings.TrimSpace(id)) }

func (w *writer) writeMembers() (err error) {
	members := make([]importer.Member, 0, len(w.plan.members))
	for _, m := range w.plan.members {
		point := 0
		if w.plan.usePoint {
			point = max(0, m.point)
		}
		photo := ""
		if !m.left {
			photo = memberImage(w.src.DataDir, m.id)
		}
		members = append(members, importer.Member{Key: memberKey(m.id), Login: m.id, Password: m.password, Nick: m.nick, Email: m.email, Signature: m.signature, Photo: photo,
			Level: m.level - 1, Point: point, Signup: m.signup, Signin: m.signin, Admin: strings.EqualFold(m.id, w.plan.admin), Left: m.left, Blocked: m.blocked})
	}
	w.people, err = w.WriteMembers(members, w.plan.guestPosts > 0 || w.hasGuestComments())
	return err
}

func (w *writer) hasGuestComments() bool {
	for _, b := range w.plan.boards {
		var one int
		if err := w.src.DB.QueryRow("SELECT 1 FROM " + w.src.Table(b.table()) + " WHERE wr_is_comment = 1 AND mb_id = '' LIMIT 1").Scan(&one); err == nil {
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

func (w *writer) userOf(id, name string) (uint32, string) {
	return w.people.Author(memberKey(id), name)
}

func (w *writer) adminOf(id string) uint32 { return w.ActiveOr(w.people.Uid(memberKey(id))) }

func (w *writer) writeBoards() error {
	groups := make(map[string]int64)
	for _, g := range w.plan.groups {
		uid, err := w.WriteGroup(g.id, w.adminOf(g.admin))
		if err != nil {
			return err
		}
		groups[strings.ToLower(g.id)] = uid
	}
	fallback, err := w.FirstGroup()
	if err != nil {
		return err
	}
	for _, b := range w.plan.boards {
		group := groups[strings.ToLower(b.group)]
		if group == 0 {
			group = fallback
		}
		if err := w.writeBoard(b, group); err != nil {
			return fmt.Errorf("%s: %w", b.id, err)
		}
		w.Written.Add(1)
	}
	return nil
}

func (w *writer) writeBoard(b *board, group int64) (err error) {
	target := importer.Board{ID: b.id, Name: b.subject, Kind: b.kind, Group: group, Admin: w.adminOf(b.admin), PageRows: b.pageRows,
		UseCategory: b.useCategory, Categories: b.categories, Uncategorized: b.uncategorized}
	for i, level := range b.levels {
		target.Levels[i] = min(9, max(0, level-1))
	}
	if b.locked != "" {
		target.Levels[0], target.Levels[1] = 9, 9
		w.Report.Warn("게시판 %s은 %s이라 최고 레벨만 보도록 잠갔습니다. 공개해도 되는지 확인한 뒤 관리자 화면에서 레벨을 바꿔 주세요.", b.id, b.locked)
	}
	if w.plan.usePoint {
		target.Points = b.points
	}
	b.uid, b.categoryUid, err = w.WriteBoard(target)
	return err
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
	return w.Parallel(func(ctx context.Context, send func(func() error) error) error {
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

func (w *writer) readArticles(b *board, where string, args ...any) ([]article, error) {
	rows, err := w.src.DB.Query("SELECT wr_id, wr_hit, "+w.src.Pick(b.table(), "ca_name", "wr_option", "wr_subject", "wr_content",
		"wr_link1", "wr_link2", "wr_seo_title", "mb_id", "wr_name")+" FROM "+w.src.Table(b.table())+" WHERE "+where, args...)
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
	in, ids := importer.InList(list, func(a article) any { return a.wr })
	rows, err = w.src.DB.Query("SELECT wr_id, "+w.src.Pick("board_file", "bf_source", "bf_file", "bf_content", "bf_fileurl")+" FROM "+w.src.Table("board_file")+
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
	bulks := w.PostBulks()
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
			bulks.Links.Add(b.id, a.wr, b.find(r.parentWr).uid, slug)
			continue
		}
		user, guest := w.userOf(a.author, a.name)
		saved := w.convertArticle(b, a, r, r.uid, user, false)
		content := saved.Content
		if guest != "" {
			content = importer.GuestLine(guest) + content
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
		title := importer.CutEscaped(html.UnescapeString(a.subject), 299)
		if title == "" {
			title = "(제목 없음)"
		}
		bulks.Posts.Add(r.uid, b.uid, user, category, title, content, importer.Milli(int64(r.second)), 0, max(0, a.hit), status)
		bulks.Links.Add(b.id, a.wr, r.uid, slug)
		w.AddFiles(bulks, saved)
		count++
	}
	if err := w.InTx(func(tx *sql.Tx) error {
		return importer.SaveAll(tx, bulks.Posts, bulks.Links, bulks.Files, bulks.Captions, bulks.Jobs)
	}); err != nil {
		return fmt.Errorf("%s 게시판 %d번 글 근처: %w", b.id, list[0].wr, err)
	}
	w.Written.Add(int64(count))
	return nil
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
	in, ids := importer.InList(need, func(wr uint32) any { return wr })
	rows, err := w.src.DB.Query("SELECT wr_id, wr_subject FROM "+w.src.Table(b.table())+" WHERE wr_id IN ("+in+")", ids...)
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
		label := importer.CutEscaped(html.UnescapeString(subjects[parent]), 120)
		if up.is(flagSecret) || label == "" {
			label = "원글 보기"
		} else {
			label = "원글: " + label
		}
		result[wr] = fmt.Sprintf(`<p><a href="/board/%s/%d">%s</a></p>`, b.id, up.uid, label)
	}
	return result, rows.Err()
}

// convertArticle은 본문과 첨부를 함께 바꾼다. inline이면 첨부를 둘 곳이 없는 댓글이므로 본문 끝에 붙인다.
func (w *writer) convertArticle(b *board, a *article, r *row, post, user uint32, inline bool) importer.Converted {
	files := make([]importer.Attachment, len(a.files))
	for i, file := range a.files {
		if file.stored == "" {
			continue
		}
		files[i] = importer.Attachment{Source: "file/" + b.id + "/" + path.Base(file.stored), Name: file.name, Caption: file.caption}
		if file.remote != "" {
			files[i].Note = " 다른 저장소에 있는 파일입니다: " + file.remote
		}
	}
	return w.ConvertArticle(importer.Article{
		Base:  importer.FileJob{Board: b.uid, User: user, Post: post, Second: int64(r.second)},
		Where: fmt.Sprintf("%s 게시판 %d번 글", b.id, a.wr), Files: files, Links: []string{a.link1, a.link2},
		Inline: inline, Gallery: b.kind == models.BOARD_GALLERY, Asset: assetPath,
	}, func(body *importer.Body, token func(int) string) string {
		return convert(body, token, a.content, a.option)
	})
}

func (w *writer) writeComments() error {
	return w.Parallel(func(ctx context.Context, send func(func() error) error) error {
		for _, b := range w.plan.boards {
			answers := make([]uint32, 0)
			for i := range b.rows {
				if b.rows[i].is(flagAnswer) {
					answers = append(answers, b.rows[i].wr)
				}
			}
			for bunch := range slices.Chunk(answers, postBunch) {
				in, ids := importer.InList(bunch, func(wr uint32) any { return wr })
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

// 그누보드 댓글은 [http://주소.jpg]를 사진으로 보여 준다.
var commentPhotoPattern = regexp.MustCompile(`(?i)\[<a href="([^"]+\.(?:gif|png|jpe?g|bmp|webp))"[^>]*>[^<]*</a>\]`)

func (w *writer) saveComments(b *board, list []article) error {
	comments, jobs := w.CommentBulk(), w.Bulk("INSERT IGNORE", "import_file", importer.FilesColumns...)
	for i := range list {
		a := &list[i]
		r := b.find(a.wr)
		if r == nil || r.is(flagSkip) {
			continue
		}
		post := b.find(r.parentWr)
		user, guest := w.userOf(a.author, a.name)
		content := commentPhotoPattern.ReplaceAllString(importer.PlainToHTML(strings.ReplaceAll(a.content, "\r\n", "\n")), `<img src="$1">`)
		if strings.Contains(content, "<img") {
			// 사진 주소가 옛 서버의 파일이면 함께 옮긴다.
			a.content, a.option, a.files, a.link1, a.link2 = content, "html1", nil, "", ""
			saved := w.convertArticle(b, a, r, post.uid, user, true)
			content = saved.Content
			for _, job := range saved.Jobs {
				w.Queue(jobs, job)
			}
		} else {
			content = utils.Sanitize(content)
		}
		if guest != "" {
			content = importer.GuestLine(guest) + content
		}
		comments.Add(r.uid, r.root, r.parent, r.depth, b.uid, post.uid, user, content, importer.Milli(int64(r.second)), 0, importer.CommentStatus(r.is(flagSecret), post.is(flagSecret)))
	}
	count := comments.Rows()
	if err := w.InTx(func(tx *sql.Tx) error { return importer.SaveAll(tx, comments, jobs) }); err != nil {
		return fmt.Errorf("%s 게시판 %d번 댓글 근처: %w", b.id, list[0].wr, err)
	}
	w.Written.Add(int64(count))
	return nil
}

// saveAnswers는 비밀 답변글을 원글의 댓글로 저장한다.
func (w *writer) saveAnswers(b *board, list []article) error {
	comments, jobs := w.CommentBulk(), w.Bulk("INSERT IGNORE", "import_file", importer.FilesColumns...)
	for i := range list {
		a := &list[i]
		r := b.find(a.wr)
		if r == nil || !r.is(flagAnswer) {
			continue
		}
		post := b.find(r.parentWr)
		user, guest := w.userOf(a.author, a.name)
		saved := w.convertArticle(b, a, r, post.uid, user, true)
		content := "<p><strong>" + importer.CutEscaped(html.UnescapeString(a.subject), 250) + "</strong></p>" + saved.Content
		if guest != "" {
			content = importer.GuestLine(guest) + content
		}
		for _, job := range saved.Jobs {
			w.Queue(jobs, job)
		}
		comments.Add(r.uid, r.uid, 0, 0, b.uid, post.uid, user, content, importer.Milli(int64(r.second)), 0, importer.CommentStatus(true, post.is(flagSecret)))
	}
	count := comments.Rows()
	if err := w.InTx(func(tx *sql.Tx) error { return importer.SaveAll(tx, comments, jobs) }); err != nil {
		return err
	}
	w.Written.Add(int64(count))
	return nil
}

func (w *writer) writeLikes() error {
	if !w.src.Has("board_good") {
		return nil
	}
	boards := make(map[string]*board)
	for _, b := range w.plan.boards {
		boards[strings.ToLower(b.id)] = b
	}
	var last int64
	for {
		rows, err := w.src.DB.Query("SELECT bg_id, bo_table, wr_id, mb_id, bg_datetime FROM "+w.src.Table("board_good")+
			" WHERE bg_flag = 'good' AND bg_id > ? ORDER BY bg_id LIMIT 5000", last)
		if err != nil {
			return err
		}
		posts := w.Bulk("INSERT IGNORE", "post_like", "board_uid", "post_uid", "user_uid", "liked", "reaction_type", "timestamp")
		comments := w.Bulk("INSERT IGNORE", "comment_like", "board_uid", "comment_uid", "user_uid", "liked", "reaction_type", "timestamp")
		count := 0
		for rows.Next() {
			var table, id, datetime string
			var wr uint32
			if err := rows.Scan(&last, &table, &wr, &id, &datetime); err != nil {
				_ = rows.Close()
				return err
			}
			count++
			b, user := boards[strings.ToLower(table)], w.people.Uid(memberKey(id))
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
			target.Add(b.uid, r.uid, user, 1, models.REACTION_LIKE, importer.Milli(parseTime(datetime)))
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		w.Written.Add(int64(posts.Rows() + comments.Rows()))
		if err := w.InTx(func(tx *sql.Tx) error { return importer.SaveAll(tx, posts, comments) }); err != nil {
			return err
		}
		if count < 5000 {
			return nil
		}
	}
}

// writeMemos는 쪽지를 대화로 옮긴다. 그누보드는 같은 쪽지를 보낸 쪽과 받은 쪽에 하나씩 두므로 받은 쪽만 읽는다.
func (w *writer) writeMemos() error {
	if !w.src.Has("memo") {
		return nil
	}
	received := ""
	if w.src.HasColumn("memo", "me_type") {
		received = " AND me_type = 'recv'"
	}
	var last int64
	for {
		rows, err := w.src.DB.Query("SELECT me_id, me_recv_mb_id, me_send_mb_id, me_send_datetime, me_read_datetime, me_memo FROM "+w.src.Table("memo")+
			" WHERE me_id > ?"+received+" ORDER BY me_id LIMIT 2000", last)
		if err != nil {
			return err
		}
		chats := w.ChatBulk()
		count := 0
		for rows.Next() {
			var to, from, sent, read, text string
			if err := rows.Scan(&last, &to, &from, &sent, &read, &text); err != nil {
				_ = rows.Close()
				return err
			}
			count++
			toUid, fromUid := w.people.Uid(memberKey(to)), w.people.Uid(memberKey(from))
			importer.AddMessage(chats, importer.Message{To: toUid, From: fromUid, Text: strings.TrimSpace(html.UnescapeString(text)), Sent: parseTime(sent), Read: parseTime(read)})
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		w.Written.Add(int64(chats.Rows()))
		if err := w.InTx(func(tx *sql.Tx) error { return importer.SaveAll(tx, chats) }); err != nil {
			return err
		}
		if count < 2000 {
			return nil
		}
	}
}
