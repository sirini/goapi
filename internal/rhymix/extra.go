package rhymix

import (
	"encoding/json"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// 추가 입력 항목, 투표, 태그, 스크랩

type extraBulks struct{ values, polls, choices, votes *importer.Bulk }

func (w *writer) extraBulks() extraBulks {
	return extraBulks{
		values:  w.Bulk("INSERT", "post_field", "post_uid", "field_uid", "value"),
		polls:   w.Bulk("INSERT", "poll", "post_uid", "question", "max_choices", "ends", "created"),
		choices: w.Bulk("INSERT", "poll_choice", "uid", "post_uid", "label", "imported"),
		votes:   w.Bulk("INSERT IGNORE", "poll_vote", "post_uid", "user_uid", "choice_uid", "created"),
	}
}

// oneLine은 한 줄로 적는 짧은 글을 limit 글자까지 남기고 저장할 모양으로 바꾼다.
func oneLine(text string, limit int) string {
	line, _ := utils.CleanLine(utils.CutString(strings.Join(strings.Fields(text), " "), limit), limit)
	return line
}

func (w *writer) writeFields(b *board) error {
	for i := range b.fields {
		f := &b.fields[i]
		options := make([]string, 0, len(f.options))
		for _, option := range f.options[:min(len(f.options), models.MaxBoardFieldOptions)] {
			if option = oneLine(option, 100); !slices.Contains(options, option) {
				options = append(options, option)
			}
		}
		raw, err := json.Marshal(options)
		if err != nil {
			return err
		}
		result, err := w.DB.Exec(w.Q("INSERT INTO {p}board_field (board_uid, name, kind, options, hint, required, sort) VALUES (?, ?, ?, ?, ?, ?, ?)"),
			b.uid, oneLine(f.name, 60), f.kind, string(raw), oneLine(f.hint, 150), f.required, i)
		if err != nil {
			return err
		}
		uid, err := result.LastInsertId()
		if err != nil {
			return err
		}
		f.uid = uint32(uid)
	}
	return nil
}

func (w *writer) readValues(list []article) error {
	at := make(map[uint32]int, len(list))
	for i := range list {
		at[list[i].srl] = i
	}
	in, ids := importer.InList(list, func(a article) any { return a.srl })
	// 여러 언어로 적었으면 한국어가 마지막에 와서 남는다.
	return w.plan.each("document_extra_vars", "SELECT document_srl, var_idx, value FROM "+w.src.Table("document_extra_vars")+
		" WHERE document_srl IN ("+in+") AND var_idx > 0 AND value IS NOT NULL AND value <> '' ORDER BY lang_code = 'ko'", func(row func(...any) error) error {
		var srl uint32
		var index int
		var value string
		if err := row(&srl, &index, &value); err != nil {
			return err
		}
		a := &list[at[srl]]
		if a.values == nil {
			a.values = make(map[int]string)
		}
		a.values[index] = value
		return nil
	}, ids...)
}

func (w *writer) addValues(bulks extraBulks, b *board, a *article, post uint32) {
	for _, f := range b.fields {
		if value := fieldValue(f, a.values[f.index]); value != "" {
			bulks.values.Add(post, f.uid, value)
		}
	}
}

// fieldValue는 라이믹스가 저장한 값을 NUBO가 저장하는 모양으로 바꾼다. 전화번호와 주소처럼 나눠 적은 값은 한 줄로 잇는다.
func fieldValue(f field, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parts := []string{raw}
	if strings.HasPrefix(raw, "[") || strings.HasPrefix(raw, "{") {
		var list []any
		var named map[string]any
		if json.Unmarshal([]byte(raw), &list) == nil {
			parts = parts[:0]
			for _, item := range list {
				parts = append(parts, fmt.Sprint(item))
			}
		} else if json.Unmarshal([]byte(raw), &named) == nil {
			parts = parts[:0]
			for _, item := range named {
				parts = append(parts, fmt.Sprint(item))
			}
			slices.Sort(parts)
		}
	} else if strings.Contains(raw, "|@|") {
		parts = strings.Split(raw, "|@|")
	}
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(html.UnescapeString(part)); part != "" && part != "<nil>" {
			kept = append(kept, part)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	switch f.kind {
	case models.FIELD_CHECKBOX:
		for i := range kept {
			kept[i] = oneLine(kept[i], 100)
		}
		return strings.Join(kept, "\n")
	case models.FIELD_SELECT:
		return oneLine(kept[0], 100)
	case models.FIELD_TEXTAREA:
		return utils.Escape(utils.CutString(strings.ReplaceAll(strings.Join(kept, "\n"), "\r\n", "\n"), models.MaxPostFieldLength))
	case models.FIELD_DATE:
		if day, err := time.Parse("20060102", kept[0][:min(8, len(kept[0]))]); err == nil {
			return day.Format(time.DateOnly)
		}
	case models.FIELD_URL:
		if link := importer.SiteLink(kept[0]); link != "" {
			return utils.Escape(utils.CutString(link, models.MaxPostFieldLength))
		}
		return ""
	}
	joint := " "
	if strings.HasPrefix(f.own, "tel") {
		joint = "-"
	}
	return utils.Escape(utils.CutString(strings.Join(strings.Fields(strings.Join(kept, joint)), " "), models.MaxPostFieldLength))
}

type question struct {
	title   string
	max     int
	choices []choice
}

type choice struct {
	srl   int
	title string
	votes int
}

// addPolls는 본문에 있던 투표를 글에 붙인다. NUBO는 글 하나에 질문 하나만 두므로 나머지는 결과를 글자로 남긴다.
func (w *writer) addPolls(bulks extraBulks, d *document, srls []string) (string, error) {
	more := ""
	attached := false
	for _, srl := range srls {
		var stop, created string
		found := false
		if err := w.plan.each("poll", "SELECT COALESCE(stop_date, ''), COALESCE(regdate, '') FROM "+w.src.Table("poll")+" WHERE poll_srl = ?", func(row func(...any) error) error {
			found = true
			return row(&stop, &created)
		}, srl); err != nil {
			return "", err
		}
		if !found {
			continue
		}
		questions, err := w.readQuestions(srl)
		if err != nil {
			return "", err
		}
		for _, q := range questions {
			if attached || len(q.choices) < models.MinPollChoices || len(q.choices) > models.MaxPollChoices {
				more += questionText(q)
				continue
			}
			attached = true
			// 끝나는 날은 그날 밤까지다.
			ends := parseTime(stop[:min(8, len(stop))])
			if ends > 0 {
				ends += 24*60*60 - 1
			}
			bulks.polls.Add(d.uid, oneLine(q.title, 150), min(max(1, q.max), len(q.choices)), importer.Milli(ends), importer.Milli(parseTime(created)))
			uids := make(map[int]uint32)
			for _, c := range q.choices {
				uids[c.srl] = w.nextChoice.Add(1)
			}
			known := make(map[int]int)
			if err := w.readVotes(srl, func(user uint32, item int, second int64) {
				if uid := uids[item]; uid > 0 {
					known[item]++
					bulks.votes.Add(d.uid, user, uid, importer.Milli(second))
				}
			}); err != nil {
				return "", err
			}
			for _, c := range q.choices {
				bulks.choices.Add(uids[c.srl], d.uid, oneLine(c.title, 150), max(0, c.votes-known[c.srl]))
			}
		}
	}
	if more != "" {
		w.Report.Warn("%d번 글의 투표는 NUBO에 그대로 둘 수 없어 결과를 본문에 글자로 남겼습니다.", d.srl)
	}
	return more, nil
}

func (w *writer) readQuestions(srl string) ([]question, error) {
	list, at := make([]question, 0), make(map[int]int)
	if err := w.plan.each("poll_title", "SELECT poll_index_srl, COALESCE(title, ''), checkcount FROM "+w.src.Table("poll_title")+" WHERE poll_srl = ? ORDER BY poll_index_srl", func(row func(...any) error) error {
		var index int
		var q question
		if err := row(&index, &q.title, &q.max); err != nil {
			return err
		}
		q.title = html.UnescapeString(q.title)
		at[index] = len(list)
		list = append(list, q)
		return nil
	}, srl); err != nil {
		return nil, err
	}
	return list, w.plan.each("poll_item", "SELECT poll_index_srl, poll_item_srl, COALESCE(title, ''), poll_count FROM "+w.src.Table("poll_item")+" WHERE poll_srl = ? ORDER BY poll_item_srl", func(row func(...any) error) error {
		var index int
		var c choice
		if err := row(&index, &c.srl, &c.title, &c.votes); err != nil {
			return err
		}
		c.title = html.UnescapeString(c.title)
		if q, found := at[index]; found {
			list[q].choices = append(list[q].choices, c)
		}
		return nil
	}, srl)
}

// readVotes는 누가 무엇을 골랐는지 남아 있는 표를 읽는다. 옮긴 뒤에 한 번 더 투표하지 못하게 한다.
func (w *writer) readVotes(srl string, use func(user uint32, item int, second int64)) error {
	if !w.src.HasColumn("poll_log", "poll_item") {
		return nil
	}
	return w.plan.each("poll_log", "SELECT member_srl, poll_item, COALESCE(regdate, '') FROM "+w.src.Table("poll_log")+" WHERE poll_srl = ? AND member_srl > 0 AND poll_item IS NOT NULL", func(row func(...any) error) error {
		var member, items, date string
		if err := row(&member, &items, &date); err != nil {
			return err
		}
		if user := w.people.Uid(member); user > 0 {
			seen := make(map[string]bool)
			for _, item := range strings.Split(items, ",") {
				if number, ok := phpInt(item); ok && !seen[item] {
					seen[item] = true
					use(user, number, parseTime(date))
				}
			}
		}
		return nil
	}, srl)
}

func questionText(q question) string {
	text := "<p><strong>투표: " + utils.Escape(q.title) + "</strong></p><ul>"
	for _, c := range q.choices {
		text += "<li>" + utils.Escape(c.title) + " (" + importer.Comma(c.votes) + "표)</li>"
	}
	return text + "</ul>"
}

// writeTags는 글마다 쉼표로 적어 둔 태그를 옮긴다.
func (w *writer) writeTags() error {
	type link struct{ post, board, tag uint32 }
	uids, used, names, links := make(map[string]uint32), make([]int, 0), make([]string, 0), make([]link, 0)
	if !w.src.HasColumn("documents", "tags") {
		return nil
	}
	if err := w.plan.each("documents", "SELECT document_srl, tags FROM "+w.src.Table("documents")+" WHERE tags IS NOT NULL AND tags <> ''", func(row func(...any) error) error {
		var srl uint32
		var tags string
		if err := row(&srl, &tags); err != nil {
			return err
		}
		at, found := w.plan.findDocument(srl)
		if !found {
			return nil
		}
		d, seen := &w.plan.documents[at], make(map[uint32]bool)
		for _, tag := range strings.Split(html.UnescapeString(tags), ",") {
			if tag = utils.CutString(utils.Purify(tag), 30); tag == "" {
				continue
			}
			uid := uids[tag]
			if uid == 0 {
				names, used = append(names, tag), append(used, 0)
				uid = uint32(len(names))
				uids[tag] = uid
			}
			if !seen[uid] {
				seen[uid] = true
				used[uid-1]++
				links = append(links, link{d.uid, w.plan.boards[d.board].uid, uid})
			}
		}
		return nil
	}); err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	hashtags, posts := w.Bulk("INSERT", "hashtag", "uid", "name", "used", "timestamp"), w.Bulk("INSERT", "post_hashtag", "board_uid", "post_uid", "hashtag_uid")
	for i, name := range names {
		hashtags.Add(i+1, name, used[i], now)
	}
	for _, l := range links {
		posts.Add(l.board, l.post, l.tag)
	}
	w.Written.Add(int64(len(names)))
	return importer.SaveAll(w.DB, hashtags, posts)
}

func (w *writer) writeScraps() error {
	type owned struct {
		user uint32
		name string
	}
	folders, uids := make(map[string]uint32), make(map[owned]uint32)
	bulk := w.Bulk("INSERT", "scrap_folder", "uid", "user_uid", "name")
	if err := w.plan.each("member_scrap_folders", "SELECT folder_srl, member_srl, COALESCE(name, '') FROM "+w.src.Table("member_scrap_folders")+" ORDER BY folder_srl", func(row func(...any) error) error {
		var srl, member, name string
		if err := row(&srl, &member, &name); err != nil {
			return err
		}
		user := w.people.Uid(member)
		name = strings.TrimSpace(html.UnescapeString(name))
		if user == 0 || name == "" || name == "/DEFAULT/" {
			return nil // 기본 폴더는 폴더를 고르지 않은 것과 같다
		}
		key := owned{user, strings.ToLower(oneLine(name, 30))}
		if uids[key] == 0 {
			uids[key] = uint32(len(uids) + 1)
			bulk.Add(uids[key], user, oneLine(name, 30))
		}
		folders[srl] = uids[key]
		return nil
	}); err != nil {
		return err
	}
	if err := bulk.Save(w.DB); err != nil {
		return err
	}
	folder := "0"
	if w.src.HasColumn("member_scrap", "folder_srl") {
		folder = "COALESCE(folder_srl, 0)"
	}
	scraps := w.Bulk("INSERT IGNORE", "post_scrap", "user_uid", "post_uid", "folder_uid", "created")
	return w.stream("member_scrap", "SELECT member_srl, document_srl, "+folder+", COALESCE(regdate, '') FROM "+w.src.Table("member_scrap"), []*importer.Bulk{scraps}, func(row func(...any) error) error {
		var member, folder, date string
		var srl uint32
		if err := row(&member, &srl, &folder, &date); err != nil {
			return err
		}
		at, found := w.plan.findDocument(srl)
		if user := w.people.Uid(member); found && user > 0 {
			scraps.Add(user, w.plan.documents[at].uid, folders[folder], importer.Milli(parseTime(date)))
		}
		return nil
	})
}
