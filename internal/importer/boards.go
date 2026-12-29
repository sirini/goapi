package importer

import (
	"database/sql"
	"errors"
	"html"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// Board는 새로 만들 게시판이다. 레벨은 NUBO의 값이다.
type Board struct {
	ID, Name      string
	Kind          models.Board
	Group         int64
	Admin         uint32
	PageRows      int
	UseCategory   bool
	Categories    []string
	Uncategorized bool   // 분류를 고르지 않은 글이 있다
	Levels        [5]int // 목록, 읽기, 쓰기, 댓글, 내려받기
	Points        [4]int // 읽기, 쓰기, 댓글, 내려받기
}

// WriteGroup은 이름이 같은 그룹을 찾거나 새로 만든다.
func (w *Writer) WriteGroup(id string, admin uint32) (int64, error) {
	var uid int64
	err := w.DB.QueryRow(w.Q("SELECT uid FROM {p}group WHERE id = ? LIMIT 1"), id).Scan(&uid)
	if !errors.Is(err, sql.ErrNoRows) {
		return uid, err
	}
	result, err := w.DB.Exec(w.Q("INSERT INTO {p}group (id, admin_uid, timestamp) VALUES (?, ?, ?)"), id, admin, time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

// FirstGroup은 설치할 때 만든 그룹이다.
func (w *Writer) FirstGroup() (int64, error) {
	var uid int64
	err := w.DB.QueryRow(w.Q("SELECT MIN(uid) FROM {p}group")).Scan(&uid)
	return uid, err
}

// ActiveOr는 로그인할 수 있는 회원이면 그 번호를, 아니면 관리자의 번호를 돌려준다.
func (w *Writer) ActiveOr(uid uint32) uint32 {
	var blocked bool
	if uid > 0 && w.DB.QueryRow(w.Q("SELECT blocked FROM {p}user WHERE uid = ?"), uid).Scan(&blocked) == nil && !blocked {
		return uid
	}
	return AdminUid
}

// WriteBoard는 게시판과 분류를 저장하고 게시판 번호와 분류 번호를 돌려준다. 분류가 없는 글의 번호는 ""에 있다.
func (w *Writer) WriteBoard(b Board) (uint32, map[string]uint32, error) {
	subject := utils.PlainText(b.Name)
	if subject == "" {
		subject = b.ID
	}
	name, info := CutEscaped(subject, 20), ""
	if utf8.RuneCountInString(subject) > 20 {
		info = CutEscaped(subject, 100)
	}
	pageRows := b.PageRows
	if pageRows < 5 || pageRows > 100 {
		pageRows = 20
	}
	values := []any{b.Group, b.Admin, b.Kind, name, info, pageRows, b.UseCategory, b.Levels[0], b.Levels[1],
		max(1, b.Levels[2]), max(1, b.Levels[3]), b.Levels[4], b.Points[0], b.Points[1], b.Points[2], b.Points[3]}
	var uid int64
	err := w.DB.QueryRow(w.Q("SELECT uid FROM {p}board WHERE id = ? LIMIT 1"), b.ID).Scan(&uid)
	switch {
	case err == nil:
		// 설치할 때 생긴 빈 게시판과 이름이 같으면 그 자리에 옮긴다.
		_, err = w.DB.Exec(w.Q(`UPDATE {p}board SET group_uid = ?, admin_uid = ?, type = ?, name = ?, info = ?, row_count = ?, use_category = ?,
			level_list = ?, level_view = ?, level_write = ?, level_comment = ?, level_download = ?,
			point_view = ?, point_write = ?, point_comment = ?, point_download = ? WHERE uid = ?`), append(values, uid)...)
		if err == nil {
			_, err = w.DB.Exec(w.Q("DELETE FROM {p}board_category WHERE board_uid = ?"), uid)
		}
	case errors.Is(err, sql.ErrNoRows):
		var result sql.Result
		result, err = w.DB.Exec(w.Q(`INSERT INTO {p}board (group_uid, admin_uid, type, name, info, row_count, use_category,
			level_list, level_view, level_write, level_comment, level_download, point_view, point_write, point_comment, point_download, id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), append(values, b.ID)...)
		if err == nil {
			uid, err = result.LastInsertId()
		}
	}
	if err != nil {
		return 0, nil, err
	}

	// 분류를 고르지 않은 글도 NUBO에서는 분류가 있어야 한다.
	basic := "일반"
	if len(b.Categories) > 0 {
		basic = "기타"
	}
	names, uids := make(map[string]uint32), make(map[string]uint32)
	categories := slices.Clone(b.Categories)
	if b.Uncategorized || len(categories) == 0 {
		categories = append(categories, "")
	}
	for _, category := range categories {
		label := CutEscaped(html.UnescapeString(category), 30)
		if category == "" {
			label = basic
		}
		if existing := names[label]; existing > 0 {
			uids[category] = existing
			continue
		}
		result, err := w.DB.Exec(w.Q("INSERT INTO {p}board_category (board_uid, name) VALUES (?, ?)"), uid, label)
		if err != nil {
			return 0, nil, err
		}
		inserted, err := result.LastInsertId()
		if err != nil {
			return 0, nil, err
		}
		names[label], uids[category] = uint32(inserted), uint32(inserted)
	}
	return uint32(uid), uids, nil
}

// PrepareTables는 할 일 목록을 만들고, NUBO보다 긴 글이 있으면 자르지 않고 칸을 넓힌다. 아직 글이 없어 바로 끝난다.
func (w *Writer) PrepareTables(longPost, longComment int) error {
	if _, err := w.DB.Exec(w.Q(filesTable)); err != nil {
		return err
	}
	if longPost > 30000 {
		if _, err := w.DB.Exec(w.Q("ALTER TABLE {p}post MODIFY content MEDIUMTEXT")); err != nil {
			return err
		}
	}
	if longComment > 3000 {
		if _, err := w.DB.Exec(w.Q("ALTER TABLE {p}comment MODIFY content MEDIUMTEXT NOT NULL")); err != nil {
			return err
		}
	}
	return nil
}

// Message는 옮길 쪽지 하나다.
type Message struct {
	To, From   uint32
	Text       string // 화면에 보이던 글자 그대로
	Sent, Read int64
}

// ChatBulk는 대화를 저장할 묶음이다.
func (w *Writer) ChatBulk() *Bulk {
	return w.Bulk("INSERT", "chat", "to_uid", "from_uid", "message", "timestamp", "read_at", "post_uid")
}

// AddMessage는 쪽지를 대화로 바꾼다. 긴 쪽지는 여러 개로 나눈다.
func AddMessage(chats *Bulk, m Message) {
	if m.To == 0 || m.From == 0 {
		return
	}
	for text := m.Text; text != ""; {
		part := utils.CutString(text, 2000)
		for utf8.RuneCountInString(utils.Escape(part)) > 2000 {
			part = utils.CutString(part, utf8.RuneCountInString(part)*3/4)
		}
		chats.Add(m.To, m.From, utils.Escape(part), Milli(m.Sent), Milli(m.Read), 0)
		text = text[len(part):]
	}
}
