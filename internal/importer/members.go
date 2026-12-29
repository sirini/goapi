package importer

import (
	"database/sql"
	"fmt"
	"html"
	"net/mail"
	"strings"
	"time"

	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// Member는 옮길 회원 한 사람이다. Level과 Point는 NUBO의 값이다.
type Member struct {
	Key                    string // 글쓴이를 찾을 때 쓰는 값. 서로 달라야 한다.
	Login, Password        string // 예전 아이디와 비밀번호 해시
	Nick, Email, Signature string
	Photo                  string // 원본 폴더 아래의 회원 사진
	Level, Point           int
	Signup, Signin         int64
	Admin                  bool // 새로 설치할 때 만든 관리자가 된다
	Left, Blocked          bool
}

// People은 예전 회원이 새 사이트에서 몇 번인지 알려 준다.
type People struct {
	uids  map[string]uint32
	Guest uint32 // '손님' 회원. 비회원이 쓴 글이 없으면 0이다.
}

// Uid는 모르는 사람이면 0이다.
func (p *People) Uid(key string) uint32 { return p.uids[key] }

// Author는 글쓴이의 회원 번호다. 비회원이면 '손님' 회원의 번호와 함께 본문에 적을 이름을 돌려준다.
func (p *People) Author(key, name string) (uint32, string) {
	if uid := p.uids[key]; uid > 0 {
		return uid, ""
	}
	if name = strings.TrimSpace(html.UnescapeString(name)); name == "" {
		name = "이름 없음"
	}
	return p.Guest, name
}

// WriteMembers는 회원을 저장한다. guest가 참이면 비회원 글을 맡을 '손님' 회원도 만든다.
func (w *Writer) WriteMembers(members []Member, guest bool) (*People, error) {
	var adminEmail, adminName string
	if err := w.DB.QueryRow(w.Q("SELECT id, name FROM {p}user WHERE uid = ?"), AdminUid).Scan(&adminEmail, &adminName); err != nil {
		return nil, err
	}
	people := &People{uids: make(map[string]uint32, len(members))}
	emails, names := map[string]bool{strings.ToLower(adminEmail): true}, map[string]bool{strings.ToLower(adminName): true}
	unique := func(taken map[string]bool, value string, next func(int) string) string {
		for i := 2; taken[strings.ToLower(value)]; i++ {
			value = next(i)
		}
		taken[strings.ToLower(value)] = true
		return value
	}
	users := w.Bulk("INSERT", "user", "uid", "id", "name", "password", "profile", "level", "point", "signature", "signup", "signin", "blocked")
	logins := w.Bulk("INSERT", "imported_member", "user_uid", "login_id", "password")
	photos := w.Bulk("INSERT IGNORE", "import_file", FilesColumns...)
	uid, noEmail := AdminUid, 0

	// 메일이 겹치면 최근에 로그인한 회원이 그 메일을 갖는다.
	owner := make(map[string]int)
	for i, m := range members {
		if key := strings.ToLower(strings.TrimSpace(m.Email)); key != "" && !m.Left {
			if other, found := owner[key]; !found || members[other].Signin < m.Signin {
				owner[key] = i
			}
		}
	}
	adminFound := false
	for i, m := range members {
		if _, found := people.uids[m.Key]; found {
			continue
		}
		if m.Admin {
			people.uids[m.Key] = AdminUid
			if adminFound {
				continue
			}
			adminFound = true
			// 이름을 정하지 않은 관리자에게만 예전에 쓰던 이름을 준다.
			name := adminName
			if nick := CutEscaped(html.UnescapeString(m.Nick), 30); adminName == "Admin" && nick != "" {
				name = nick
			}
			names[strings.ToLower(name)] = true
			if _, err := w.DB.Exec(w.Q("UPDATE {p}user SET name = ?, point = ? WHERE uid = ?"), name, m.Point, AdminUid); err != nil {
				return nil, err
			}
			logins.Add(AdminUid, m.Login, "")
			continue
		}
		uid++
		people.uids[m.Key] = uid
		nick := CutEscaped(html.UnescapeString(m.Nick), 30)
		if nick == "" {
			nick = CutEscaped(m.Login, 30)
		}
		name := unique(names, nick, func(i int) string {
			return fmt.Sprintf("%s_%d", CutEscaped(html.UnescapeString(nick), 24), i)
		})
		if name != nick && !m.Left {
			w.Report.Warn("별명이 겹쳐 회원 %s의 별명을 %s(으)로 바꿨습니다.", m.Login, name)
		}
		email, password := "", ""
		if !m.Left {
			email = strings.TrimSpace(m.Email)
			old := m.Password
			password = models.ImportedPassword
			// 예전 사이트도 bcrypt를 썼으면 바꿀 것이 없다. NUBO의 비밀번호 자리에 바로 넣는다.
			if len(old) == 60 && strings.HasPrefix(old, "$2") {
				password, old = old, ""
			}
			parsed, err := mail.ParseAddress(email)
			switch lower := strings.ToLower(email); {
			case err != nil || parsed.Address != email || len(email) > 100 || !utils.IsValidEmail(email):
				noEmail++
				email = ""
			case emails[lower] || owner[lower] != i:
				w.Report.Warn("메일 주소가 겹쳐 회원 %s의 주소를 비웠습니다. 예전 아이디로 로그인할 수 있습니다.", m.Login)
				email = ""
			}
			if email == "" {
				// 메일로 로그인하는 NUBO에서 빈 값 대신 쓴다. .invalid로는 메일이 절대 나가지 않는다.
				email = fmt.Sprintf("member%d@no-email.invalid", uid)
			}
			emails[strings.ToLower(email)] = true
			logins.Add(uid, m.Login, old)
			if m.Photo != "" {
				w.Queue(photos, FileJob{Kind: FileProfile, Source: m.Photo, User: uid, Second: max(m.Signup, 0)})
			}
		}
		users.Add(uid, email, name, password, "", min(9, max(0, m.Level)), max(0, m.Point),
			CutEscaped(utils.PlainText(m.Signature), 300), Milli(m.Signup), Milli(m.Signin), m.Left || m.Blocked)
		w.Written.Add(1)
		if users.Rows() >= 1000 {
			if err := w.InTx(func(tx *sql.Tx) error { return SaveAll(tx, users, logins, photos) }); err != nil {
				return nil, err
			}
		}
	}
	if guest {
		uid++
		people.Guest = uid
		users.Add(uid, "guest@no-email.invalid", unique(names, "손님", func(i int) string { return fmt.Sprintf("손님_%d", i) }), "", "", 0, 0, "", time.Now().UnixMilli(), 0, true)
	}
	if noEmail > 0 {
		w.Report.Say("  메일 주소가 없거나 잘못된 회원 %s명은 예전 아이디로만 로그인할 수 있습니다.", Comma(noEmail))
	}
	return people, w.InTx(func(tx *sql.Tx) error { return SaveAll(tx, users, logins, photos) })
}
