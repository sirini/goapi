package rhymix

import (
	"cmp"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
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
	flagSecret uint8 = 1 << iota
	flagNotice
	flagSkip
	flagParent // 답글이 달린 댓글
	flagGone   // 지워졌지만 답글 때문에 자리가 남은 댓글
)

// document와 reply는 번호를 정하는 데 필요한 값만 담는다. 글이 많아도 메모리에 모두 올린다.
type document struct {
	srl, second, uid uint32
	board            uint16
	flags            uint8
}

type reply struct {
	srl, up, second   uint32
	post              uint32 // documents에서의 자리
	uid, root, parent uint32
	depth             uint16
	flags             uint8
}

func (d *document) is(flag uint8) bool { return d.flags&flag != 0 }
func (r *reply) is(flag uint8) bool    { return r.flags&flag != 0 }

type field struct {
	index           int
	name, kind, own string // own은 라이믹스의 종류
	hint            string
	options         []string
	required        bool
	uid             uint32
}

type board struct {
	srl                  int
	mid, id, title, skin string
	settings             map[string]string
	list, view, write    grant
	comment, access      grant
	admin                int
	categories           []category
	uncategorized        bool
	fields               []field
	points               [4]int
	kind                 models.Board
	consultation         bool

	uid         uint32
	categoryUid map[string]uint32
}

type category struct {
	srl   int
	title string
}

type plan struct {
	src         *importer.Source
	report      *importer.Report
	title       string
	members     []importer.Member
	admins      int
	groupLevels map[int]int
	boards      []*board
	places      map[int]uint16 // module_srl → boards에서의 자리
	documents   []document
	replies     []reply
	langs       map[string]string
	posts       int
	comments    int
	guests      bool
	anonymous   int
	orphans     int
	lost        int // 비밀번호 형식을 몰라 다시 정해야 하는 회원
	secret      int
	longPost    int
	longComment int
	others      map[string]int // 옮기지 않는 모듈의 글 수
	usePoint    bool
	galleries   []string
	photoBoards []string // 사진 게시판으로 옮기면 어울릴 게시판
}

// look은 원본을 읽기만 하고 무엇을 어떤 번호로 옮길지 정한다. galleries는 사진 게시판으로 옮길 게시판이다.
func look(src *importer.Source, rep *importer.Report, galleries ...string) (importer.Site, error) {
	p := &plan{src: src, report: rep, galleries: galleries, places: make(map[int]uint16), langs: make(map[string]string), others: make(map[string]int)}
	for _, step := range []struct {
		name string
		work func() error
	}{{"사이트 설정", p.loadSite}, {"게시판", p.loadBoards}, {"회원", p.loadMembers}, {"글", p.loadDocuments}, {"댓글", p.loadReplies}, {"사진", p.findPhotoBoards}, {"글쓴이", p.loadGhosts}} {
		if err := step.work(); err != nil {
			return nil, fmt.Errorf("%s 정보를 읽지 못했습니다: %w", step.name, err)
		}
	}
	p.number()
	p.linkThreads()
	return p, nil
}

func (p *plan) Counts() (posts, comments int) { return p.posts, p.comments }

// each는 한 줄씩 읽는다. 표가 없으면 아무 일도 하지 않는다.
func (p *plan) each(table, query string, scan func(row func(...any) error) error, args ...any) error {
	if !p.src.Has(table) {
		return nil
	}
	rows, err := p.src.DB.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (p *plan) loadSite() error {
	src := p.src
	// 게시판과 분류 이름은 여러 언어로 적을 수 있고, 그때는 $user_lang->이름 으로 저장한다.
	if err := p.each("lang", "SELECT name, lang_code, value FROM "+src.Table("lang")+" WHERE value IS NOT NULL ORDER BY lang_code = 'ko'", func(row func(...any) error) error {
		var name, code, value string
		if err := row(&name, &code, &value); err != nil {
			return err
		}
		p.langs[name] = value // 한국어가 마지막에 온다
		return nil
	}); err != nil {
		return err
	}
	if src.HasColumn("domains", "settings") {
		var settings string
		_ = src.DB.QueryRow("SELECT COALESCE(settings, '') FROM " + src.Table("domains") + " ORDER BY is_default_domain = 'Y' DESC LIMIT 1").Scan(&settings)
		var values struct{ Title string }
		_ = json.Unmarshal([]byte(settings), &values)
		p.title = p.text(values.Title)
	}
	if p.title == "" {
		var raw string
		_ = src.DB.QueryRow("SELECT config FROM " + src.Table("module_config") + " WHERE module = 'module' LIMIT 1").Scan(&raw)
		config, _ := unserialize(raw).(map[string]any)
		title, _ := config["siteTitle"].(string)
		p.title = p.text(title)
	}
	return nil
}

var langPattern = regexp.MustCompile(`\$user_lang->([A-Za-z0-9_]+)`)

// text는 저장된 이름을 화면에 보이던 글자로 바꾼다.
func (p *plan) text(value string) string {
	value = langPattern.ReplaceAllStringFunc(value, func(match string) string {
		if found := p.langs[strings.TrimPrefix(match, "$user_lang->")]; found != "" {
			return found
		}
		return match
	})
	return strings.TrimSpace(html.UnescapeString(value))
}

// 게시판처럼 쓰는 모듈. 뒤의 둘은 XE 시절부터 많이 쓴 게시판이다.
const boardModules = "'board', 'bodex', 'beluxe'"

func (p *plan) loadBoards() error {
	src := p.src
	bySrl := make(map[int]*board)
	ids := make(map[string]bool)
	if err := p.each("modules", "SELECT module_srl, "+src.Pick("modules", "mid", "browser_title", "skin")+" FROM "+src.Table("modules")+
		" WHERE module IN ("+boardModules+") ORDER BY module_srl", func(row func(...any) error) error {
		b := &board{settings: make(map[string]string), categoryUid: make(map[string]uint32)}
		if err := row(&b.srl, &b.mid, &b.title, &b.skin); err != nil {
			return err
		}
		b.title = p.text(b.title)
		b.id = utils.ImportedBoardID(b.mid)
		for i := 2; ids[strings.ToLower(b.id)]; i++ {
			b.id = fmt.Sprintf("%.26s_%d", utils.ImportedBoardID(b.mid), i)
		}
		ids[strings.ToLower(b.id)] = true
		if b.id != b.mid {
			p.report.Warn("게시판 주소 %s에는 NUBO에서 쓸 수 없는 글자가 있어 %s(으)로 바꿉니다.", b.mid, b.id)
		}
		p.places[b.srl] = uint16(len(p.boards))
		p.boards = append(p.boards, b)
		bySrl[b.srl] = b
		return nil
	}); err != nil {
		return err
	}
	if len(p.boards) == 0 {
		return fmt.Errorf("게시판이 하나도 없습니다")
	}
	if len(p.boards) > math.MaxUint16 {
		return fmt.Errorf("게시판이 너무 많습니다")
	}
	if err := p.each("module_extra_vars", "SELECT module_srl, name, COALESCE(value, '') FROM "+src.Table("module_extra_vars"), func(row func(...any) error) error {
		var srl int
		var name, value string
		if err := row(&srl, &name, &value); err != nil {
			return err
		}
		if b := bySrl[srl]; b != nil {
			b.settings[name] = value
		}
		return nil
	}); err != nil {
		return err
	}
	if err := p.each("module_grants", "SELECT module_srl, name, group_srl FROM "+src.Table("module_grants"), func(row func(...any) error) error {
		var srl, group int
		var name string
		if err := row(&srl, &name, &group); err != nil {
			return err
		}
		if b := bySrl[srl]; b != nil {
			if target := map[string]*grant{"access": &b.access, "list": &b.list, "view": &b.view, "write_document": &b.write, "write_comment": &b.comment}[name]; target != nil {
				target.add(group)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := p.each("module_admins", "SELECT module_srl, member_srl FROM "+src.Table("module_admins")+" ORDER BY member_srl DESC", func(row func(...any) error) error {
		var srl, member int
		if err := row(&srl, &member); err != nil {
			return err
		}
		if b := bySrl[srl]; b != nil {
			b.admin = member // 먼저 가입한 사람이 남는다
		}
		return nil
	}); err != nil {
		return err
	}
	if err := p.loadCategories(bySrl); err != nil {
		return err
	}
	if err := p.loadFields(bySrl); err != nil {
		return err
	}
	if err := p.loadPoints(); err != nil {
		return err
	}
	for _, b := range p.boards {
		b.consultation = b.settings["consultation"] == "Y"
		b.kind = boardKind(b.settings["default_style"], b.skin)
	}
	for _, mid := range p.galleries {
		at := slices.IndexFunc(p.boards, func(b *board) bool { return strings.EqualFold(b.mid, mid) })
		if at < 0 {
			return fmt.Errorf("--gallery에 적은 게시판이 없습니다: %s", mid)
		}
		p.boards[at].kind = models.BOARD_GALLERY
	}
	return nil
}

// findPhotoBoards는 거의 모든 글에 사진이 있지만 보통 목록을 쓰던 게시판을 찾는다. 스킨을 직접 만든 사이트에서 흔하다.
func (p *plan) findPhotoBoards() error {
	posts := make([]int, len(p.boards))
	for i := range p.documents {
		posts[p.documents[i].board]++
	}
	return p.each("files", "SELECT module_srl, COUNT(DISTINCT upload_target_srl) FROM "+p.src.Table("files")+" WHERE isvalid = 'Y' AND uploaded_filename LIKE '%/images/%' GROUP BY module_srl", func(row func(...any) error) error {
		var srl, photos int
		if err := row(&srl, &photos); err != nil {
			return err
		}
		if at, found := p.places[srl]; found && photos >= 10 && photos*10 >= posts[at]*8 && p.boards[at].kind != models.BOARD_GALLERY {
			p.photoBoards = append(p.photoBoards, p.boards[at].mid)
		}
		return nil
	})
}

func boardKind(style, skin string) models.Board {
	for _, name := range []string{strings.ToLower(style), strings.ToLower(skin)} {
		switch {
		case strings.Contains(name, "gall"), strings.Contains(name, "photo"):
			return models.BOARD_GALLERY
		case strings.Contains(name, "webzine"):
			return models.BOARD_WEBZINE
		case strings.Contains(name, "blog"):
			return models.BOARD_BLOG
		}
	}
	return models.BOARD_BOARD
}

// loadCategories는 여러 단계로 된 분류를 "상위 / 하위" 한 단계로 편다.
func (p *plan) loadCategories(boards map[int]*board) error {
	type node struct {
		module, parent int
		title          string
	}
	nodes := make(map[int]node)
	order := make([]int, 0)
	if err := p.each("document_categories", "SELECT category_srl, module_srl, parent_srl, COALESCE(title, '') FROM "+p.src.Table("document_categories")+" ORDER BY list_order, category_srl", func(row func(...any) error) error {
		var srl int
		var n node
		if err := row(&srl, &n.module, &n.parent, &n.title); err != nil {
			return err
		}
		n.title = p.text(n.title)
		nodes[srl] = n
		order = append(order, srl)
		return nil
	}); err != nil {
		return err
	}
	for _, srl := range order {
		n := nodes[srl]
		b := boards[n.module]
		if b == nil {
			continue
		}
		title := n.title
		for up, steps := n.parent, 0; up > 0 && steps < 10; steps++ {
			title = nodes[up].title + " / " + title
			up = nodes[up].parent
		}
		b.categories = append(b.categories, category{srl, title})
	}
	return nil
}

func (p *plan) loadFields(boards map[int]*board) error {
	src := p.src
	return p.each("document_extra_keys", "SELECT module_srl, var_idx, "+src.Pick("document_extra_keys", "var_name", "var_type", "var_is_required", "var_default", "var_options", "var_desc")+
		" FROM "+src.Table("document_extra_keys")+" ORDER BY module_srl, var_idx", func(row func(...any) error) error {
		var srl int
		var f field
		var required, fallback, options string
		if err := row(&srl, &f.index, &f.name, &f.own, &required, &fallback, &options, &f.hint); err != nil {
			return err
		}
		b := boards[srl]
		if b == nil {
			return nil
		}
		f.name, f.hint, f.required = p.text(f.name), p.text(f.hint), required == "Y"
		if f.kind = fieldKind(f.own); f.kind == "" {
			p.report.Warn("게시판 %s의 추가 항목 '%s'은(는) 옮기지 않습니다(%s).", b.mid, f.name, f.own)
			return nil
		}
		if len(b.fields) >= models.MaxBoardFields {
			p.report.Warn("게시판 %s의 추가 항목이 %d개를 넘어 '%s'을(를) 옮기지 않습니다.", b.mid, models.MaxBoardFields, f.name)
			return nil
		}
		if f.kind == models.FIELD_SELECT || f.kind == models.FIELD_CHECKBOX {
			if json.Unmarshal([]byte(options), &f.options) != nil || len(f.options) == 0 {
				f.options = strings.Split(fallback, ",")
			}
			for i := range f.options {
				f.options[i] = p.text(f.options[i])
			}
			f.options = slices.DeleteFunc(f.options, func(option string) bool { return option == "" })
			if len(f.options) == 0 {
				f.kind = models.FIELD_TEXT
			}
		}
		b.fields = append(b.fields, f)
		return nil
	})
}

// fieldKind는 추가 항목의 종류다. 빈 값이면 옮기지 않는다.
func fieldKind(kind string) string {
	switch kind {
	case "textarea":
		return models.FIELD_TEXTAREA
	case "homepage", "url":
		return models.FIELD_URL
	case "email_address", "email":
		return models.FIELD_EMAIL
	case "number":
		return models.FIELD_NUMBER
	case "date":
		return models.FIELD_DATE
	case "select", "radio":
		return models.FIELD_SELECT
	case "checkbox":
		return models.FIELD_CHECKBOX
	case "file", "password":
		return "" // 파일은 글의 첨부로 옮긴다
	}
	return models.FIELD_TEXT
}

// loadPoints는 글을 읽고 쓸 때 오르내리는 포인트를 읽는다. 게시판마다 따로 정할 수 있다.
func (p *plan) loadPoints() error {
	names := [4]string{"read_document", "insert_document", "insert_comment", "download_file"}
	var raw string
	_ = p.src.DB.QueryRow("SELECT config FROM " + p.src.Table("module_config") + " WHERE module = 'point' LIMIT 1").Scan(&raw)
	global, _ := unserialize(raw).(map[string]any)
	p.usePoint = global["able_module"] == "Y"
	if !p.usePoint {
		return nil
	}
	for _, b := range p.boards {
		for i, name := range names {
			b.points[i], _ = phpInt(global[name])
		}
	}
	return p.each("module_part_config", "SELECT module_srl, COALESCE(config, '') FROM "+p.src.Table("module_part_config")+" WHERE module = 'point'", func(row func(...any) error) error {
		var srl int
		if err := row(&srl, &raw); err != nil {
			return err
		}
		at, found := p.places[srl]
		own, _ := unserialize(raw).(map[string]any)
		if !found {
			return nil
		}
		for i, name := range names {
			if number, ok := phpInt(own[name]); ok {
				p.boards[at].points[i] = number
			}
		}
		return nil
	})
}

func (p *plan) loadMembers() error {
	src := p.src
	groups, base := make([]int, 0), make(map[int]bool)
	if err := p.each("member_group", "SELECT group_srl, "+src.Pick("member_group", "is_default")+" FROM "+src.Table("member_group")+" ORDER BY list_order, group_srl", func(row func(...any) error) error {
		var srl int
		var usual string
		if err := row(&srl, &usual); err != nil {
			return err
		}
		groups = append(groups, srl)
		base[srl] = usual == "Y"
		return nil
	}); err != nil {
		return err
	}
	grants := make([]*grant, 0)
	for _, b := range p.boards {
		grants = append(grants, &b.access, &b.list, &b.view, &b.write, &b.comment)
	}
	p.groupLevels = rankGroups(groups, base, grants)

	levels := make(map[string]int)
	if err := p.each("member_group_member", "SELECT member_srl, group_srl FROM "+src.Table("member_group_member"), func(row func(...any) error) error {
		var member string
		var group int
		if err := row(&member, &group); err != nil {
			return err
		}
		levels[member] = max(levels[member], p.groupLevels[group])
		return nil
	}); err != nil {
		return err
	}
	points := make(map[string]int)
	if p.usePoint {
		if err := p.each("point", "SELECT member_srl, point FROM "+src.Table("point")+" WHERE point > 0", func(row func(...any) error) error {
			var member string
			var point int64
			if err := row(&member, &point); err != nil {
				return err
			}
			points[member] = int(min(point, math.MaxInt32))
			return nil
		}); err != nil {
			return err
		}
	}
	now := time.Now().Unix()
	return p.each("member", "SELECT member_srl, "+src.Pick("member", "user_id", "password", "nick_name", "email_address", "is_admin", "denied", "status", "regdate", "last_login", "limit_date")+
		" FROM "+src.Table("member")+" ORDER BY member_srl", func(row func(...any) error) error {
		var m importer.Member
		var admin, denied, status, signup, signin, limit string
		if err := row(&m.Key, &m.Login, &m.Password, &m.Nick, &m.Email, &admin, &denied, &status, &signup, &signin, &limit); err != nil {
			return err
		}
		m.Login = strings.TrimSpace(m.Login)
		m.Signup, m.Signin = parseTime(signup), parseTime(signin)
		m.Level, m.Point = max(levelMember, levels[m.Key]), points[m.Key]
		m.Left = status == "DELETED"
		m.Blocked = denied == "Y" || (status != "" && status != "APPROVED") || parseTime(limit) > now
		if admin == "Y" && !m.Left {
			if p.admins++; p.admins == 1 {
				m.Admin = true
			} else {
				m.Level = levelAdmin
				p.report.Warn("최고관리자가 여럿입니다. %s은(는) 최고 레벨 회원으로 옮깁니다. 관리 권한은 게시판마다 다시 정해 주세요.", m.Login)
			}
		}
		if !m.Left {
			m.Signature = readSignature(src.DataDir, m.Key)
			m.Photo = profilePhoto(src.DataDir, m.Key)
			if !m.Admin && !m.Blocked && !utils.KnownPasswordHash(m.Password) {
				p.lost++
			}
		}
		p.members = append(p.members, m)
		return nil
	})
}

// numberPath는 라이믹스가 회원 파일을 나눠 담는 폴더다. 12345번은 345/012/ 아래에 있다.
func numberPath(srl string) string {
	number, err := strconv.ParseUint(srl, 10, 32)
	if err != nil {
		return ""
	}
	folder := fmt.Sprintf("%03d/", number%1000)
	for number >= 1000 {
		number /= 1000
		folder += fmt.Sprintf("%03d/", number%1000)
	}
	return folder
}

func profilePhoto(root, srl string) string {
	for _, extension := range []string{"jpg", "jpeg", "gif", "png", "webp"} {
		relative := "files/member_extra_info/profile_image/" + numberPath(srl) + srl + "." + extension
		if info, err := os.Stat(filepath.Join(root, relative)); err == nil && info.Mode().IsRegular() {
			return relative
		}
	}
	return ""
}

var phpTag = regexp.MustCompile(`(?s)<\?.*?\?>`)

func readSignature(root, srl string) string {
	name := filepath.Join(root, "files/member_extra_info/signature", numberPath(srl), srl+".signature.php")
	info, err := os.Stat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return ""
	}
	raw, err := os.ReadFile(name)
	if err != nil {
		return ""
	}
	return phpTag.ReplaceAllString(string(raw), "")
}

const readBunch = 20000

func (p *plan) loadDocuments() error {
	src := p.src
	last, lastSecond := uint32(0), uint32(0)
	known := make([]map[int]bool, len(p.boards))
	for i, b := range p.boards {
		known[i] = make(map[int]bool)
		for _, c := range b.categories {
			known[i][c.srl] = true
		}
	}
	for {
		count := 0
		if err := p.each("documents", `SELECT document_srl, module_srl, category_srl, is_notice, status, member_srl, regdate, LENGTH(content) FROM `+src.Table("documents")+
			" WHERE document_srl > ? ORDER BY document_srl LIMIT ?", func(row func(...any) error) error {
			var d document
			var module, category, member int
			var notice, status, date string
			var length *int
			if err := row(&d.srl, &module, &category, &notice, &status, &member, &date, &length); err != nil {
				return err
			}
			count++
			last = d.srl
			at, found := p.places[module]
			// 임시 저장한 글과 휴지통의 글은 게시판에 보이지 않으므로 옮기지 않는다.
			if !found || status == "TEMP" || status == "TRASH" {
				if found {
					p.others["임시 저장이거나 지운 글"]++
				} else {
					p.others["게시판이 아닌 곳의 글"]++
				}
				return nil
			}
			b := p.boards[at]
			d.board = at
			if second := parseTime(date); second > 0 {
				lastSecond = uint32(second)
			}
			d.second = lastSecond
			switch {
			case notice == "Y" || notice == "A":
				d.flags |= flagNotice
				if status != "PUBLIC" {
					d.flags = flagSecret
				}
			case status != "PUBLIC" || b.consultation:
				d.flags |= flagSecret // 비밀글, 나만 보기, 예약한 글
			}
			if d.is(flagSecret) {
				p.secret++
			}
			if !known[at][category] {
				b.uncategorized = true
			}
			if member <= 0 {
				p.guests = true
			}
			if member < 0 {
				p.anonymous++
			}
			if length != nil {
				p.longPost = max(p.longPost, *length)
			}
			p.documents = append(p.documents, d)
			return nil
		}, last, readBunch); err != nil {
			return err
		}
		if count < readBunch {
			return nil
		}
	}
}

func (p *plan) findDocument(srl uint32) (int, bool) {
	return slices.BinarySearchFunc(p.documents, srl, func(d document, srl uint32) int { return cmp.Compare(d.srl, srl) })
}

func (p *plan) findReply(srl uint32) *reply {
	at, found := slices.BinarySearchFunc(p.replies, srl, func(r reply, srl uint32) int { return cmp.Compare(r.srl, srl) })
	if !found {
		return nil
	}
	return &p.replies[at]
}

func (p *plan) loadReplies() error {
	src := p.src
	last, lastSecond := uint32(0), uint32(0)
	for {
		count := 0
		if err := p.each("comments", `SELECT comment_srl, document_srl, parent_srl, is_secret, `+src.Pick("comments", "status")+`, member_srl, regdate, LENGTH(content) FROM `+src.Table("comments")+
			" WHERE comment_srl > ? ORDER BY comment_srl LIMIT ?", func(row func(...any) error) error {
			var r reply
			var document uint32
			var secret, status, date string
			var member int
			var length *int
			if err := row(&r.srl, &document, &r.up, &secret, &status, &member, &date, &length); err != nil {
				return err
			}
			count++
			last = r.srl
			at, found := p.findDocument(document)
			if !found {
				p.orphans++
				return nil
			}
			if second := parseTime(date); second > 0 {
				lastSecond = uint32(second)
			}
			r.second, r.post = lastSecond, uint32(at)
			switch status {
			case "", "1":
				if secret == "Y" {
					r.flags |= flagSecret
				}
			case "2", "10":
				r.flags |= flagSecret
			default:
				r.flags |= flagGone
			}
			if member <= 0 || r.is(flagGone) {
				p.guests = true
			}
			if length != nil {
				p.longComment = max(p.longComment, *length)
			}
			p.replies = append(p.replies, r)
			return nil
		}, last, readBunch); err != nil {
			return err
		}
		if count < readBunch {
			break
		}
	}
	// 지운 댓글은 답글이 있을 때만 자리를 남긴다. 뒤에서부터 보면 답글의 답글까지 한 번에 정해진다.
	for i := len(p.replies) - 1; i >= 0; i-- {
		r := &p.replies[i]
		if r.is(flagGone) && !r.is(flagParent) {
			r.flags |= flagSkip
			continue
		}
		if up := p.findReply(r.up); r.up > 0 && up != nil && up.post == r.post && up.srl < r.srl {
			up.flags |= flagParent
		}
	}
	return nil
}

// loadGhosts는 회원 표에서 지워졌지만 글에는 번호가 남은 사람을 찾는다.
func (p *plan) loadGhosts() error {
	known := make(map[string]bool, len(p.members))
	for _, m := range p.members {
		known[m.Key] = true
	}
	for _, table := range []string{"documents", "comments"} {
		if err := p.each(table, "SELECT t.member_srl, MAX(COALESCE(t.nick_name, '')) FROM "+p.src.Table(table)+" t LEFT JOIN "+p.src.Table("member")+
			" m ON m.member_srl = t.member_srl WHERE t.member_srl > 0 AND m.member_srl IS NULL GROUP BY t.member_srl", func(row func(...any) error) error {
			m := importer.Member{Left: true}
			if err := row(&m.Key, &m.Nick); err != nil {
				return err
			}
			m.Login = "member" + m.Key
			if !known[m.Key] {
				known[m.Key] = true
				p.members = append(p.members, m)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// number는 모든 게시판의 글을 날짜순으로 섞어 번호를 매긴다. NUBO의 목록과 첫 화면은 번호순이다.
func (p *plan) number() {
	order := func(size int, second func(int) uint32, skip func(int) bool) []uint32 {
		list := make([]uint32, 0, size)
		for i := range size {
			if !skip(i) {
				list = append(list, uint32(i))
			}
		}
		slices.SortFunc(list, func(a, b uint32) int {
			return cmp.Or(cmp.Compare(second(int(a)), second(int(b))), cmp.Compare(a, b))
		})
		return list
	}
	posts := order(len(p.documents), func(i int) uint32 { return p.documents[i].second }, func(int) bool { return false })
	for uid, at := range posts {
		p.documents[at].uid = uint32(uid + 1)
	}
	comments := order(len(p.replies), func(i int) uint32 { return p.replies[i].second }, func(i int) bool { return p.replies[i].is(flagSkip) })
	for uid, at := range comments {
		p.replies[at].uid = uint32(uid + 1)
	}
	p.posts, p.comments = len(posts), len(comments)
}

// linkThreads는 답글마다 줄기의 처음과 깊이를 정한다. 답글의 번호는 언제나 원래 댓글보다 크다.
func (p *plan) linkThreads() {
	for i := range p.replies {
		r := &p.replies[i]
		if r.is(flagSkip) {
			continue
		}
		up := p.findReply(r.up)
		if r.up == 0 || up == nil || up.post != r.post || up.srl >= r.srl || up.is(flagSkip) {
			r.root = r.uid
			continue
		}
		r.root, r.parent, r.depth = up.root, up.uid, up.depth+1
	}
}
