package rhymix

import (
	"context"
	"database/sql"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
	htmlnode "golang.org/x/net/html"
)

const (
	postBunch    = 300
	commentBunch = 1000
)

type writer struct {
	*importer.Writer
	plan       *plan
	src        *importer.Source
	people     *importer.People
	nextChoice atomic.Uint32
}

// Write는 사진 처리를 뺀 모든 내용을 저장한다.
func (p *plan) Write(base *importer.Writer) error {
	w := &writer{Writer: base, plan: p, src: p.src}
	return w.RunSteps([]importer.Step{
		{Name: "표 준비", Work: func() error { return w.PrepareTables(p.longPost, p.longComment) }},
		{Name: "회원", Work: w.writeMembers},
		{Name: "게시판", Work: w.writeBoards},
		{Name: "글", Work: w.writePosts},
		{Name: "댓글", Work: w.writeComments},
		{Name: "추천", Work: w.writeLikes},
		{Name: "태그", Work: w.writeTags},
		{Name: "스크랩", Work: w.writeScraps},
		{Name: "쪽지", Work: w.writeMessages},
		{Name: "글 제목 주소", Work: w.writeAliases},
	})
}

func (w *writer) writeMembers() (err error) {
	w.people, err = w.WriteMembers(w.plan.members, w.plan.guests)
	return err
}

func (w *writer) writeBoards() error {
	group, err := w.FirstGroup()
	if err != nil {
		return err
	}
	for _, b := range w.plan.boards {
		levels, _ := b.levels(w.plan.groupLevels)
		rows, _ := strconv.Atoi(b.settings["list_count"])
		names := make([]string, 0, len(b.categories))
		for _, c := range b.categories {
			names = append(names, c.title)
		}
		b.uid, b.categoryUid, err = w.WriteBoard(importer.Board{ID: b.id, Name: b.title, Kind: b.kind, Group: group, Admin: w.ActiveOr(w.people.Uid(strconv.Itoa(b.admin))),
			PageRows: rows, UseCategory: b.settings["use_category"] == "Y", Categories: names, Uncategorized: b.uncategorized, Levels: levels, Points: b.points})
		if err != nil {
			return fmt.Errorf("%s: %w", b.mid, err)
		}
		if err := w.writeFields(b); err != nil {
			return fmt.Errorf("%s: %w", b.mid, err)
		}
		w.Written.Add(1)
	}
	return nil
}

type article struct {
	srl                                uint32
	category, member                   int
	hit                                int64
	title, content, nick, tags, closed string
	files                              []file
	values                             map[int]string
}

type file struct {
	srl int
	importer.Attachment
}

func (w *writer) writePosts() error {
	return w.Parallel(func(ctx context.Context, send func(func() error) error) error {
		var last uint32
		for {
			list := make([]article, 0, postBunch)
			err := w.plan.each("documents", "SELECT document_srl, category_srl, member_srl, readed_count, "+w.src.Pick("documents", "title", "content", "nick_name", "comment_status")+
				" FROM "+w.src.Table("documents")+" WHERE document_srl > ? ORDER BY document_srl LIMIT ?", func(row func(...any) error) error {
				var a article
				if err := row(&a.srl, &a.category, &a.member, &a.hit, &a.title, &a.content, &a.nick, &a.closed); err != nil {
					return err
				}
				list = append(list, a)
				return nil
			}, last, postBunch)
			if err != nil || len(list) == 0 {
				return err
			}
			last = list[len(list)-1].srl
			if err := send(func() error { return w.savePosts(list) }); err != nil {
				return err
			}
			if len(list) < postBunch {
				return nil
			}
		}
	})
}

// readFiles는 글이나 댓글에 올린 파일을 붙인다. 대표 사진이 있으면 맨 앞에 온다.
func (w *writer) readFiles(list []article) error {
	if len(list) == 0 {
		return nil
	}
	at := make(map[uint32]int, len(list))
	for i := range list {
		at[list[i].srl] = i
	}
	in, ids := importer.InList(list, func(a article) any { return a.srl })
	cover := "0"
	if w.src.HasColumn("files", "cover_image") {
		cover = "cover_image = 'Y' DESC"
	}
	return w.plan.each("files", "SELECT upload_target_srl, file_srl, "+w.src.Pick("files", "source_filename", "uploaded_filename", "comment")+" FROM "+w.src.Table("files")+
		" WHERE upload_target_srl IN ("+in+") AND isvalid = 'Y' ORDER BY upload_target_srl, "+cover+", file_srl", func(row func(...any) error) error {
		var target uint32
		var f file
		var stored string
		if err := row(&target, &f.srl, &f.Name, &stored, &f.Caption); err != nil {
			return err
		}
		if f.Source = attachPath(stored); f.Source == "" {
			w.Report.MissingFiles.Add(1)
			w.Report.Warn("라이믹스 서버에 없는 파일이라 옮기지 못했습니다: %s (%s)", f.Name, stored)
			return nil
		}
		a := &list[at[target]]
		a.files = append(a.files, f)
		return nil
	}, ids...)
}

// convert는 본문과 첨부를 함께 바꾸고, 본문에 있던 투표의 번호를 돌려준다.
func (w *writer) convert(b *board, a *article, base importer.FileJob, inline bool) (importer.Converted, []string) {
	files := make([]importer.Attachment, len(a.files))
	numbers := make(map[string]string, len(a.files))
	for i, f := range a.files {
		files[i] = f.Attachment
		numbers[strconv.Itoa(f.srl)] = f.Source
	}
	where := fmt.Sprintf("%s 게시판 %d번 글", b.mid, a.srl)
	if inline {
		where = fmt.Sprintf("%s 게시판 %d번 댓글", b.mid, a.srl)
	}
	var polls []string
	saved := w.ConvertArticle(importer.Article{Base: base, Where: where, Files: files, Inline: inline, Gallery: b.kind == models.BOARD_GALLERY, Shared: true,
		Asset: func(address string) string {
			if source := attachPath(address); source != "" {
				return source
			}
			return numbers[fileNumber(address)]
		},
	}, func(body *importer.Body, _ func(int) string) string {
		body.Component = func(node *htmlnode.Node) bool { return component(node, &polls) }
		return strings.TrimSpace(utils.Sanitize(body.Rewrite(a.content)))
	})
	return saved, polls
}

// authorOf는 회원 번호로 찾을 수 없는 글쓴이의 이름을 본문에 남긴다. 익명 글은 누가 썼는지 알 수 없게 한다.
func (w *writer) authorOf(a *article) (uint32, string) {
	if a.member < 0 {
		return w.people.Guest, "<p><strong>" + importer.CutEscaped(html.UnescapeString(a.nick), 60) + "</strong> (익명)</p>"
	}
	user, guest := w.people.Author(strconv.Itoa(a.member), a.nick)
	if guest != "" {
		return user, importer.GuestLine(guest)
	}
	return user, ""
}

func (w *writer) savePosts(list []article) error {
	kept := list[:0:0]
	for _, a := range list {
		if _, found := w.plan.findDocument(a.srl); found {
			kept = append(kept, a)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	if err := w.readFiles(kept); err != nil {
		return err
	}
	if err := w.readValues(kept); err != nil {
		return err
	}
	bulks, extras := w.PostBulks(), w.extraBulks()
	closed := make([]uint32, 0)
	for i := range kept {
		a := &kept[i]
		at, _ := w.plan.findDocument(a.srl)
		d := &w.plan.documents[at]
		b := w.plan.boards[d.board]
		user, line := w.authorOf(a)
		saved, polls := w.convert(b, a, importer.FileJob{Board: b.uid, User: user, Post: d.uid, Second: int64(d.second)}, false)
		more, err := w.addPolls(extras, d, polls)
		if err != nil {
			return err
		}
		w.addValues(extras, b, a, d.uid)
		status := models.CONTENT_NORMAL
		if d.is(flagSecret) {
			status = models.CONTENT_SECRET
		} else if d.is(flagNotice) {
			status = models.CONTENT_NOTICE
		}
		category := uint32(0)
		for _, c := range b.categories {
			if c.srl == a.category {
				category = b.categoryUid[c.title]
			}
		}
		if category == 0 {
			category = b.categoryUid[""]
		}
		title := importer.CutEscaped(html.UnescapeString(a.title), 299)
		if title == "" {
			title = "(제목 없음)"
		}
		bulks.Posts.Add(d.uid, b.uid, user, category, title, line+saved.Content+more, importer.Milli(int64(d.second)), 0, max(0, a.hit), status)
		// 라이믹스의 글 번호는 사이트 전체에서 하나뿐이므로 게시판 이름 없이 적는다.
		bulks.Links.Add("", a.srl, d.uid, "")
		w.AddFiles(bulks, saved)
		if a.closed == "DENY" {
			closed = append(closed, d.uid)
		}
	}
	if err := w.InTx(func(tx *sql.Tx) error {
		if err := importer.SaveAll(tx, bulks.Posts, bulks.Links, bulks.Files, bulks.Captions, bulks.Jobs, extras.values, extras.polls, extras.choices, extras.votes); err != nil || len(closed) == 0 {
			return err
		}
		in, ids := importer.InList(closed, func(uid uint32) any { return uid })
		_, err := tx.Exec(w.Q("UPDATE {p}post SET comments_closed = 1 WHERE uid IN ("+in+")"), ids...)
		return err
	}); err != nil {
		return fmt.Errorf("%d번 글 근처: %w", kept[0].srl, err)
	}
	w.Written.Add(int64(len(kept)))
	return nil
}

func (w *writer) writeComments() error {
	return w.Parallel(func(ctx context.Context, send func(func() error) error) error {
		var last uint32
		for {
			list := make([]article, 0, commentBunch)
			err := w.plan.each("comments", "SELECT comment_srl, member_srl, "+w.src.Pick("comments", "content", "nick_name")+" FROM "+w.src.Table("comments")+
				" WHERE comment_srl > ? ORDER BY comment_srl LIMIT ?", func(row func(...any) error) error {
				var a article
				if err := row(&a.srl, &a.member, &a.content, &a.nick); err != nil {
					return err
				}
				list = append(list, a)
				return nil
			}, last, commentBunch)
			if err != nil || len(list) == 0 {
				return err
			}
			last = list[len(list)-1].srl
			if err := send(func() error { return w.saveComments(list) }); err != nil {
				return err
			}
			if len(list) < commentBunch {
				return nil
			}
		}
	})
}

func (w *writer) saveComments(list []article) error {
	if err := w.readFiles(list); err != nil {
		return err
	}
	comments, jobs := w.CommentBulk(), w.Bulk("INSERT IGNORE", "import_file", importer.FilesColumns...)
	for i := range list {
		a := &list[i]
		r := w.plan.findReply(a.srl)
		if r == nil || r.is(flagSkip) {
			continue
		}
		d := &w.plan.documents[r.post]
		b := w.plan.boards[d.board]
		if r.is(flagGone) {
			comments.Add(r.uid, r.root, r.parent, r.depth, b.uid, d.uid, w.people.Guest, "<p>삭제된 댓글입니다.</p>", importer.Milli(int64(r.second)), 0, models.CONTENT_NORMAL)
			continue
		}
		user, line := w.authorOf(a)
		saved, _ := w.convert(b, a, importer.FileJob{Board: b.uid, User: user, Post: d.uid, Second: int64(r.second)}, true)
		for _, job := range saved.Jobs {
			w.Queue(jobs, job)
		}
		comments.Add(r.uid, r.root, r.parent, r.depth, b.uid, d.uid, user, line+saved.Content, importer.Milli(int64(r.second)), 0, importer.CommentStatus(r.is(flagSecret), d.is(flagSecret)))
	}
	count := comments.Rows()
	if err := w.InTx(func(tx *sql.Tx) error { return importer.SaveAll(tx, comments, jobs) }); err != nil {
		return fmt.Errorf("%d번 댓글 근처: %w", list[0].srl, err)
	}
	w.Written.Add(int64(count))
	return nil
}

// stream은 한 표를 처음부터 끝까지 읽으며 묶음이 찰 때마다 저장한다.
func (w *writer) stream(table, query string, bulks []*importer.Bulk, scan func(row func(...any) error) error) error {
	flush := func() error {
		rows := 0
		for _, b := range bulks {
			rows += b.Rows()
		}
		if rows == 0 {
			return nil
		}
		w.Written.Add(int64(rows))
		return w.InTx(func(tx *sql.Tx) error { return importer.SaveAll(tx, bulks...) })
	}
	read := 0
	if err := w.plan.each(table, query, func(row func(...any) error) error {
		if err := scan(row); err != nil {
			return err
		}
		if read++; read%5000 == 0 {
			return flush()
		}
		return nil
	}); err != nil {
		return err
	}
	return flush()
}

func (w *writer) writeLikes() error {
	posts := w.Bulk("INSERT IGNORE", "post_like", "board_uid", "post_uid", "user_uid", "liked", "reaction_type", "timestamp")
	if err := w.stream("document_voted_log", "SELECT document_srl, member_srl, COALESCE(regdate, '') FROM "+w.src.Table("document_voted_log")+" WHERE point > 0 AND member_srl > 0",
		[]*importer.Bulk{posts}, func(row func(...any) error) error {
			var srl uint32
			var member, date string
			if err := row(&srl, &member, &date); err != nil {
				return err
			}
			at, found := w.plan.findDocument(srl)
			if user := w.people.Uid(member); found && user > 0 {
				d := &w.plan.documents[at]
				posts.Add(w.plan.boards[d.board].uid, d.uid, user, 1, models.REACTION_LIKE, importer.Milli(parseTime(date)))
			}
			return nil
		}); err != nil {
		return err
	}
	comments := w.Bulk("INSERT IGNORE", "comment_like", "board_uid", "comment_uid", "user_uid", "liked", "reaction_type", "timestamp")
	return w.stream("comment_voted_log", "SELECT comment_srl, member_srl, COALESCE(regdate, '') FROM "+w.src.Table("comment_voted_log")+" WHERE point > 0 AND member_srl > 0",
		[]*importer.Bulk{comments}, func(row func(...any) error) error {
			var srl uint32
			var member, date string
			if err := row(&srl, &member, &date); err != nil {
				return err
			}
			r := w.plan.findReply(srl)
			if user := w.people.Uid(member); r != nil && !r.is(flagSkip) && user > 0 {
				comments.Add(w.plan.boards[w.plan.documents[r.post].board].uid, r.uid, user, 1, models.REACTION_LIKE, importer.Milli(parseTime(date)))
			}
			return nil
		})
}

var lineBreak = regexp.MustCompile(`(?i)<br\s*/?>|</(?:p|div|li|h[1-6]|tr)>|\r?\n`)

// plainLines는 HTML로 쓴 쪽지를 줄바꿈만 남긴 글자로 바꾼다.
func plainLines(content string) string {
	lines := make([]string, 0)
	for _, line := range lineBreak.Split(content, -1) {
		if line = utils.PlainText(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// writeMessages는 쪽지를 대화로 옮긴다. 같은 쪽지가 보낸 쪽(S)과 받은 쪽(R, 보관하면 T)에 하나씩 있으므로 받은 쪽만 읽는다.
func (w *writer) writeMessages() error {
	chats := w.ChatBulk()
	return w.stream("member_message", "SELECT receiver_srl, sender_srl, "+w.src.Pick("member_message", "title", "content", "regdate", "readed_date")+" FROM "+w.src.Table("member_message")+
		" WHERE message_type <> 'S' ORDER BY message_srl", []*importer.Bulk{chats}, func(row func(...any) error) error {
		var to, from, title, content, sent, read string
		if err := row(&to, &from, &title, &content, &sent, &read); err != nil {
			return err
		}
		text := plainLines(content)
		if title = utils.PlainText(title); title != "" && title != text {
			text = strings.TrimSpace(title + "\n" + text)
		}
		importer.AddMessage(chats, importer.Message{To: w.people.Uid(to), From: w.people.Uid(from), Text: text, Sent: parseTime(sent), Read: parseTime(read)})
		return nil
	})
}

// writeAliases는 /게시판/entry/제목 주소를 옮긴다. 번호가 글 번호와 겹치지 않아 같은 표에 둘 수 있다.
func (w *writer) writeAliases() error {
	links := w.Bulk("INSERT IGNORE", "imported_post", "board", "old_id", "post_uid", "slug_key")
	return w.stream("document_aliases", "SELECT alias_srl, document_srl, alias_title FROM "+w.src.Table("document_aliases"), []*importer.Bulk{links}, func(row func(...any) error) error {
		var alias, srl uint32
		var title string
		if err := row(&alias, &srl, &title); err != nil {
			return err
		}
		if at, found := w.plan.findDocument(srl); found {
			links.Add("", alias, w.plan.documents[at].uid, utils.ImportedSlugKey(title))
		}
		return nil
	})
}
