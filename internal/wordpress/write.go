package wordpress

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	postBunch    = 200
	commentBunch = 1000
)

type writer struct {
	*importer.Writer
	plan        *plan
	src         *importer.Source
	people      *importer.People
	boardUid    uint32
	categoryUid map[string]uint32
}

// Write는 사진 처리를 뺀 모든 내용을 저장한다.
func (p *plan) Write(base *importer.Writer) error {
	w := &writer{Writer: base, plan: p, src: p.src}
	return w.RunSteps([]importer.Step{
		{Name: "표 준비", Work: func() error { return w.PrepareTables(p.longPost, p.longComment) }},
		{Name: "회원", Work: w.writeMembers},
		{Name: "블로그", Work: w.writeBoard},
		{Name: "글", Work: w.writePosts},
		{Name: "페이지", Work: w.writePages},
		{Name: "쓰던 글", Work: w.writeDrafts},
		{Name: "댓글", Work: w.writeComments},
		{Name: "태그", Work: w.writeTags},
	})
}

func (w *writer) writeMembers() (err error) {
	w.people, err = w.WriteMembers(w.plan.members, w.plan.guests)
	return err
}

// authorOf는 글쓴이의 새 번호다. 지워진 회원의 글은 관리자가 맡는다.
func (w *writer) authorOf(id uint32) uint32 {
	if uid := w.people.Uid(strconv.FormatUint(uint64(id), 10)); uid > 0 {
		return uid
	}
	return importer.AdminUid
}

func (w *writer) writeBoard() error {
	group, err := w.FirstGroup()
	if err != nil {
		return err
	}
	p := w.plan
	names := make([]string, 0, len(p.order))
	for _, id := range p.order {
		names = append(names, p.categories[id].title)
	}
	w.boardUid, w.categoryUid, err = w.WriteBoard(importer.Board{ID: p.board, Name: p.title, Kind: models.BOARD_BLOG, Group: group, Admin: importer.AdminUid,
		PageRows: p.pageRows, UseCategory: len(names) > 1, Categories: names, Uncategorized: p.loose, Levels: p.levels()})
	if err != nil {
		return err
	}
	if p.info != "" {
		if _, err := w.DB.Exec(w.Q("UPDATE {p}board SET info = ? WHERE uid = ?"), importer.CutEscaped(p.info, 100), w.boardUid); err != nil {
			return err
		}
	}
	// 옛 분류 주소(/category/여행)를 새 목록으로 보낸다.
	links := w.Bulk("INSERT IGNORE", "imported_post", "board", "old_id", "post_uid", "slug_key")
	for _, id := range p.order {
		c := p.categories[id]
		links.Add(models.ImportedCategory, id, w.categoryUid[c.title], slugKey(c.slug))
	}
	w.Written.Add(1)
	return links.Save(w.DB)
}

// slugKey는 %ea%b0%80처럼 저장된 주소를 글자로 되돌려 짧은 값으로 바꾼다.
func slugKey(slug string) string {
	if plain, err := url.PathUnescape(slug); err == nil {
		slug = plain
	}
	if slug == "" {
		return ""
	}
	return utils.ImportedSlugKey(slug)
}

func (w *writer) categoryFor(id uint32) uint32 {
	if c := w.plan.categoryOf(id); c != nil {
		if uid := w.categoryUid[c.title]; uid > 0 {
			return uid
		}
	}
	if uid := w.categoryUid[""]; uid > 0 {
		return uid
	}
	for _, uid := range w.categoryUid {
		return uid
	}
	return 0
}

// article은 원본에서 읽은 글이나 페이지다.
type article struct {
	id, author                    uint32
	title, content, excerpt, slug string
	status, closed                string
	secret                        bool
	second, modified              int64
}

func (w *writer) readArticles(ids []uint32) ([]article, error) {
	list := make([]article, 0, len(ids))
	if len(ids) == 0 {
		return list, nil
	}
	in, args := importer.InList(ids, func(id uint32) any { return id })
	err := w.src.Each("posts", "SELECT ID, post_author, post_title, post_content, post_excerpt, post_name, post_status, comment_status, post_password <> '', COALESCE(CAST(post_date_gmt AS CHAR), ''), COALESCE(CAST(post_date AS CHAR), ''),"+
		" COALESCE(CAST(post_modified_gmt AS CHAR), ''), COALESCE(CAST(post_modified AS CHAR), '') FROM "+w.src.Table("posts")+" WHERE ID IN ("+in+") ORDER BY ID", func(row func(...any) error) error {
		var a article
		var utc, local, modifiedUtc, modifiedLocal string
		if err := row(&a.id, &a.author, &a.title, &a.content, &a.excerpt, &a.slug, &a.status, &a.closed, &a.secret, &utc, &local, &modifiedUtc, &modifiedLocal); err != nil {
			return err
		}
		a.second, a.modified = parseTime(utc, local, w.plan.zone), parseTime(modifiedUtc, modifiedLocal, w.plan.zone)
		list = append(list, a)
		return nil
	}, args...)
	return list, err
}

// convert는 본문을 NUBO 본문으로 바꾸고 복사할 파일을 모은다.
func (w *writer) convert(where string, a *article, base importer.FileJob) importer.Converted {
	return w.ConvertArticle(importer.Article{Base: base, Where: where, Asset: w.plan.uploadPath}, func(body *importer.Body, _ func(int) string) string {
		text, plain := w.plan.expand(a.content, a.id)
		return strings.TrimSpace(utils.Sanitize(body.Rewrite(w.plan.tidy(text, plain))))
	})
}

// coverOf는 대표 사진이다. 첨부 사진의 목록용 사진처럼 여러 크기를 만든다.
func (w *writer) coverOf(where string, a *article, saved importer.Converted, base importer.FileJob) (string, []importer.FileJob) {
	file := w.plan.files[w.plan.covers[a.id]].file
	if w.plan.covers[a.id] == 0 {
		// 고르지 않았으면 NUBO에서 쓴 글처럼 본문의 첫 사진이 표지가 된다.
		first := slices.IndexFunc(saved.Jobs, func(job importer.FileJob) bool { return job.Kind == importer.FileInline })
		if first < 0 {
			return "", nil
		}
		file = saved.Jobs[first].Source
	}
	if !utils.IsImage(file) || !w.Exists(file) {
		w.Report.MissingFiles.Add(1)
		w.Report.Warn("대표 사진이 없습니다: %s", where)
		return "", nil
	}
	base.Kind, base.Source, base.Name = importer.FileCover, file, file
	return base.Target(), []importer.FileJob{base}
}

func titleOf(a *article, limit int) string {
	if title := importer.CutEscaped(utils.PlainText(a.title), limit); title != "" {
		return title
	}
	return "(제목 없음)"
}

func summaryOf(a *article) string {
	return utils.CutString(utils.PlainText(html.UnescapeString(a.excerpt)), models.MaxPostSummary)
}

func (w *writer) writePosts() error {
	return w.Parallel(func(_ context.Context, send func(func() error) error) error {
		for bunch := range slices.Chunk(w.plan.posts, postBunch) {
			if err := send(func() error { return w.savePosts(bunch) }); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *writer) savePosts(bunch []post) error {
	ids := make([]uint32, len(bunch))
	for i, item := range bunch {
		ids[i] = item.id
	}
	list, err := w.readArticles(ids)
	if err != nil {
		return err
	}
	bulks, metas := w.PostBulks(), w.Bulk("INSERT", "post_meta", "post_uid", "summary", "cover")
	closed := make([]uint32, 0)
	for i := range list {
		a := &list[i]
		at, _ := w.plan.findPost(a.id)
		item := &w.plan.posts[at]
		user := w.authorOf(a.author)
		where := fmt.Sprintf("%d번 글", a.id)
		base := importer.FileJob{Board: w.boardUid, User: user, Post: item.uid, Second: item.second}
		saved := w.convert(where, a, base)
		cover, jobs := w.coverOf(where, a, saved, base)
		saved.Jobs = append(saved.Jobs, jobs...)
		bulks.Posts.Add(item.uid, w.boardUid, user, w.categoryFor(a.id), titleOf(a, 299), saved.Content, importer.Milli(item.second), 0, w.plan.views[a.id], w.plan.status(item))
		bulks.Links.Add("", a.id, item.uid, slugKey(a.slug))
		w.AddFiles(bulks, saved)
		if summary := summaryOf(a); summary != "" || cover != "" {
			metas.Add(item.uid, utils.Escape(summary), cover)
		}
		if a.closed == "closed" {
			closed = append(closed, item.uid)
		}
	}
	if err := w.InTx(func(tx *sql.Tx) error {
		if err := importer.SaveAll(tx, bulks.Posts, metas, bulks.Links, bulks.Jobs); err != nil || len(closed) == 0 {
			return err
		}
		in, uids := importer.InList(closed, func(uid uint32) any { return uid })
		_, err := tx.Exec(w.Q("UPDATE {p}post SET comments_closed = 1 WHERE uid IN ("+in+")"), uids...)
		return err
	}); err != nil {
		return fmt.Errorf("%d번 글 근처: %w", ids[0], err)
	}
	w.Written.Add(int64(len(list)))
	return nil
}

var pageSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,49}$`)

// writePages는 페이지를 NUBO의 사이트 화면(/page/이름)으로 옮긴다.
func (w *writer) writePages() error {
	used := make(map[string]bool)
	for _, id := range w.plan.pages {
		list, err := w.readArticles([]uint32{id})
		if err != nil || len(list) == 0 {
			return err
		}
		a := &list[0]
		where := "페이지 '" + utils.PlainText(a.title) + "'"
		text, _ := w.plan.expand(a.content, a.id)
		// 장바구니나 문의 양식처럼 플러그인이 그리던 화면은 옮길 내용이 없다.
		if utils.PlainText(otherCode.ReplaceAllString(text, "")) == "" && !strings.Contains(text, "<img") {
			w.Report.Warn("%s에는 옮길 글이 없어 건너뜁니다.", where)
			continue
		}
		if len(used) >= models.MaxSitePages {
			w.Report.Warn("사이트 화면은 %d개까지 만들 수 있어 %s을(를) 옮기지 않습니다.", models.MaxSitePages, where)
			continue
		}
		saved := w.convert(where, a, importer.FileJob{Board: w.boardUid, User: importer.AdminUid, Second: a.second})
		if len(saved.Content) > models.MaxSitePageContent {
			w.Report.Warn("%s은(는) 너무 길어 옮기지 않습니다.", where)
			continue
		}
		slug := a.slug
		if !pageSlug.MatchString(slug) || used[slug] {
			slug = fmt.Sprintf("page-%d", a.id)
		}
		used[slug] = true
		jobs := w.Bulk("INSERT IGNORE", "import_file", importer.FilesColumns...)
		for _, job := range saved.Jobs {
			w.Queue(jobs, job)
		}
		hidden := a.secret || a.status != "publish"
		if err := w.InTx(func(tx *sql.Tx) error {
			result, err := tx.Exec(w.Q("INSERT INTO {p}site_page (slug, title, content, hidden, created, modified) VALUES (?, ?, ?, ?, ?, ?)"),
				slug, utils.Escape(utils.CutString(utils.PlainText(titleOf(a, 400)), 100)), saved.Content, hidden, importer.Milli(a.second), importer.Milli(max(a.second, a.modified)))
			if err != nil {
				return err
			}
			uid, err := result.LastInsertId()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(w.Q("INSERT IGNORE INTO {p}imported_post (board, old_id, post_uid, slug_key) VALUES (?, ?, ?, ?)"), models.ImportedPage, a.id, uid, slugKey(a.slug)); err != nil {
				return err
			}
			return jobs.Save(tx)
		}); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		w.Written.Add(1)
	}
	return nil
}

// writeDrafts는 쓰다 만 글을 임시 저장함으로 옮긴다. 예약한 글은 그 시각에 올라가게 한다.
func (w *writer) writeDrafts() error {
	list, err := w.readArticles(w.plan.drafts)
	if err != nil {
		return err
	}
	slices.SortStableFunc(list, func(a, b article) int { return int(b.modified/60 - a.modified/60) })
	now := time.Now().Unix()
	count := make(map[uint32]int)
	rows, jobs := w.Bulk("INSERT", "post_draft", "user_uid", "board_uid", "title", "data", "modified", "publish_at"), w.Bulk("INSERT IGNORE", "import_file", importer.FilesColumns...)
	for i := range list {
		a := &list[i]
		user := w.authorOf(a.author)
		where := "쓰던 글 '" + utils.PlainText(a.title) + "'"
		if count[user]++; count[user] > models.MaxPostDrafts {
			w.Report.Warn("임시 저장함에는 한 사람이 %d개까지 둘 수 있어 %s을(를) 옮기지 않습니다.", models.MaxPostDrafts, where)
			continue
		}
		base := importer.FileJob{Board: w.boardUid, User: user, Second: a.modified}
		saved := w.convert(where, a, base)
		cover, more := w.coverOf(where, a, saved, base)
		for _, job := range append(saved.Jobs, more...) {
			w.Queue(jobs, job)
		}
		tags := make([]string, 0)
		for _, tag := range w.plan.tagsOf(a.id) {
			if tag = utils.CutString(utils.Purify(tag), 30); tag != "" && !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
		title := utils.CutString(utils.PlainText(a.title), 200)
		// 웹의 WriteDraftParam과 같은 모양이다.
		data, err := json.Marshal(map[string]any{"boardId": w.plan.board, "title": title, "content": saved.Content, "tags": tags, "isSecret": a.secret, "isNotice": false,
			"commentsClosed": a.closed == "closed", "categoryUid": w.categoryFor(a.id), "summary": summaryOf(a), "cover": cover, "fields": map[string]string{}, "items": []any{}, "updatedAt": importer.Milli(a.modified)})
		if err != nil {
			return err
		}
		if len(data) > models.MaxDraftLength {
			w.Report.Warn("%s은(는) 너무 길어 옮기지 않습니다.", where)
			continue
		}
		publish := int64(0)
		if a.status == "future" && a.second > now && a.second < now+models.MaxPublishDays*24*60*60 {
			if user == importer.AdminUid {
				publish = importer.Milli(a.second)
			} else {
				w.Report.Warn("블로그 주인만 글을 올릴 수 있어 %s의 예약을 풀었습니다. 글은 글쓴이의 임시 저장함에 있습니다.", where)
			}
		}
		rows.Add(user, w.boardUid, utils.Escape(title), string(data), importer.Milli(a.modified), publish)
		w.Written.Add(1)
	}
	return w.InTx(func(tx *sql.Tx) error { return importer.SaveAll(tx, rows, jobs) })
}

func (w *writer) writeComments() error {
	return w.Parallel(func(_ context.Context, send func(func() error) error) error {
		for bunch := range slices.Chunk(w.plan.comments, commentBunch) {
			if err := send(func() error { return w.saveComments(bunch) }); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *writer) saveComments(bunch []comment) error {
	type note struct{ name, content string }
	notes := make(map[uint32]note, len(bunch))
	in, ids := importer.InList(bunch, func(c comment) any { return c.id })
	if err := w.src.Each("comments", "SELECT comment_ID, comment_author, comment_content FROM "+w.src.Table("comments")+" WHERE comment_ID IN ("+in+")", func(row func(...any) error) error {
		var id uint32
		var n note
		err := row(&id, &n.name, &n.content)
		notes[id] = n
		return err
	}, ids...); err != nil {
		return err
	}
	comments, jobs := w.CommentBulk(), w.Bulk("INSERT IGNORE", "import_file", importer.FilesColumns...)
	for i := range bunch {
		c := &bunch[i]
		item := &w.plan.posts[c.post]
		user, line := w.people.Guest, ""
		if c.member > 0 {
			user = w.authorOf(c.member)
		} else {
			_, name := w.people.Author("", notes[c.id].name)
			line = importer.GuestLine(name)
		}
		// 댓글은 숏코드를 풀지 않고 빈 줄만 문단으로 나눈다.
		saved := w.ConvertArticle(importer.Article{Base: importer.FileJob{Board: w.boardUid, User: user, Post: item.uid, Second: c.second}, Where: fmt.Sprintf("%d번 댓글", c.id), Inline: true, Asset: w.plan.uploadPath},
			func(body *importer.Body, _ func(int) string) string {
				return strings.TrimSpace(utils.Sanitize(body.Rewrite(w.plan.tidy(strings.ReplaceAll(notes[c.id].content, "\r\n", "\n"), true))))
			})
		for _, job := range saved.Jobs {
			w.Queue(jobs, job)
		}
		comments.Add(c.uid, c.root, c.parent, c.depth, w.boardUid, item.uid, user, line+saved.Content, importer.Milli(c.second), 0, models.CONTENT_NORMAL)
	}
	if err := w.InTx(func(tx *sql.Tx) error { return importer.SaveAll(tx, comments, jobs) }); err != nil {
		return fmt.Errorf("%d번 댓글 근처: %w", bunch[0].id, err)
	}
	w.Written.Add(int64(len(bunch)))
	return nil
}

func (w *writer) writeTags() error {
	tags := importer.NewTags()
	for i := range w.plan.posts {
		for _, name := range w.plan.tagsOf(w.plan.posts[i].id) {
			tags.Add(w.plan.posts[i].uid, w.boardUid, name)
		}
	}
	return w.WriteTags(tags)
}
