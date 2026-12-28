package gnuboard

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	flagPost uint8 = 1 << iota
	flagSecret
	// 비밀 답변글. NUBO의 비밀글은 질문한 사람도 볼 수 없으므로 원글의 댓글로 옮긴다.
	flagAnswer
	flagSkip
)

// row는 게시판 표의 한 줄에서 번호를 정하는 데 필요한 값만 담는다. 글이 많아도 메모리에 모두 올린다.
type row struct {
	wr, parentWr      uint32
	num, group        int32
	second            uint32
	uid, root, parent uint32
	depth             uint16
	flags             uint8
	reply             [10]byte
}

func (r *row) is(flag uint8) bool { return r.flags&flag != 0 }
func (r *row) replyKey() string   { return strings.TrimRight(string(r.reply[:]), "\x00") }

type board struct {
	id, subject, group, admin, skin string
	categories                      []string
	useCategory                     bool
	uncategorized                   bool   // 분류를 고르지 않은 글이 있다
	levels                          [5]int // 목록, 읽기, 쓰기, 댓글, 내려받기
	points                          [4]int // 읽기, 쓰기, 댓글, 내려받기
	pageRows                        int
	notices                         map[uint32]bool
	locked                          string // 회원제 그룹처럼 NUBO에 없는 제한이면 그 이유
	kind                            models.Board

	uid         uint32
	categoryUid map[string]uint32
	rows        []row
	longPost    int // 가장 긴 본문의 바이트 수
	longComment int
}

func (b *board) find(wr uint32) *row {
	i, found := slices.BinarySearchFunc(b.rows, wr, func(r row, wr uint32) int { return cmp.Compare(r.wr, wr) })
	if !found {
		return nil
	}
	return &b.rows[i]
}

func (b *board) table() string { return "write_" + b.id }

type member struct {
	id, password, nick, email, signature string
	level, point                         int
	signup, signin                       int64
	left, blocked, ghost                 bool
}

type plan struct {
	title, admin  string
	usePoint      bool
	slugs         bool
	groups        []group
	boards        []*board
	members       []member
	posts         int
	comments      int
	answers       int
	replies       int
	secretComment int
	orphans       int
	guestPosts    int
	report        *report
}

type group struct {
	id, admin string
	closed    bool
}

// makePlan은 원본을 읽기만 하고 무엇을 어떤 번호로 옮길지 정한다.
func makePlan(src *source, rep *report) (*plan, error) {
	p := &plan{report: rep}
	var usePoint, rewrite string
	err := src.db.QueryRow("SELECT "+src.pick("config", "cf_title", "cf_admin", "cf_use_point", "cf_bbs_rewrite")+" FROM "+src.table("config")+" LIMIT 1").
		Scan(&p.title, &p.admin, &usePoint, &rewrite)
	if err != nil {
		return nil, fmt.Errorf("기본환경 설정을 읽지 못했습니다: %w", err)
	}
	p.usePoint = usePoint == "1"
	mode, _ := strconv.Atoi(rewrite)
	p.slugs = mode > 1
	if err := p.loadMembers(src); err != nil {
		return nil, fmt.Errorf("회원을 읽지 못했습니다: %w", err)
	}
	if err := p.loadBoards(src); err != nil {
		return nil, fmt.Errorf("게시판 설정을 읽지 못했습니다: %w", err)
	}
	for _, b := range p.boards {
		if err := p.scanBoard(src, b); err != nil {
			return nil, fmt.Errorf("%s 게시판을 읽지 못했습니다: %w", b.id, err)
		}
		p.moveSecretAnswers(b)
	}
	if err := p.loadGhosts(src); err != nil {
		return nil, err
	}
	p.number()
	for _, b := range p.boards {
		b.linkThreads()
	}
	return p, nil
}

func (p *plan) loadMembers(src *source) error {
	rows, err := src.db.Query("SELECT " + src.pick("member", "mb_id", "mb_password", "mb_nick", "mb_email", "mb_signature",
		"mb_level", "mb_point", "mb_datetime", "mb_today_login", "mb_leave_date", "mb_intercept_date") +
		" FROM " + src.table("member") + " ORDER BY mb_no")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m member
		var signup, signin, left, blocked string
		if err := rows.Scan(&m.id, &m.password, &m.nick, &m.email, &m.signature, &m.level, &m.point, &signup, &signin, &left, &blocked); err != nil {
			return err
		}
		if m.id = strings.TrimSpace(m.id); m.id == "" {
			continue
		}
		m.signup, m.signin = parseTime(signup), parseTime(signin)
		m.left, m.blocked = strings.TrimSpace(left) != "", strings.TrimSpace(blocked) != ""
		p.members = append(p.members, m)
	}
	return rows.Err()
}

func (p *plan) loadBoards(src *source) error {
	rows, err := src.db.Query("SELECT " + src.pick("group", "gr_id", "gr_admin", "gr_use_access") + " FROM " + src.table("group") + " ORDER BY gr_id")
	if err != nil {
		return err
	}
	closed := make(map[string]bool)
	for rows.Next() {
		var g group
		var access string
		if err := rows.Scan(&g.id, &g.admin, &access); err != nil {
			_ = rows.Close()
			return err
		}
		g.closed = access == "1"
		closed[g.id] = g.closed
		p.groups = append(p.groups, g)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = src.db.Query("SELECT " + src.pick("board", "bo_table", "gr_id", "bo_subject", "bo_admin", "bo_skin", "bo_category_list", "bo_use_category",
		"bo_list_level", "bo_read_level", "bo_write_level", "bo_comment_level", "bo_download_level",
		"bo_read_point", "bo_write_point", "bo_comment_point", "bo_download_point", "bo_page_rows", "bo_notice", "bo_use_cert") +
		" FROM " + src.table("board") + " ORDER BY gr_id, bo_table")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		b := &board{notices: make(map[uint32]bool), categoryUid: make(map[string]uint32)}
		var categories, useCategory, notices, cert string
		if err := rows.Scan(&b.id, &b.group, &b.subject, &b.admin, &b.skin, &categories, &useCategory,
			&b.levels[0], &b.levels[1], &b.levels[2], &b.levels[3], &b.levels[4],
			&b.points[0], &b.points[1], &b.points[2], &b.points[3], &b.pageRows, &notices, &cert); err != nil {
			return err
		}
		if !tableNamePattern.MatchString(b.id) || !src.has(b.table()) {
			p.report.warn("게시판 %s은 글을 담은 표가 없어 건너뜁니다.", b.id)
			continue
		}
		b.useCategory = useCategory == "1"
		for _, name := range strings.Split(categories, "|") {
			if name = strings.TrimSpace(name); name != "" && !slices.Contains(b.categories, name) {
				b.categories = append(b.categories, name)
			}
		}
		for _, wr := range strings.Split(notices, ",") {
			if number, err := strconv.ParseUint(strings.TrimSpace(wr), 10, 32); err == nil && number > 0 {
				b.notices[uint32(number)] = true
			}
		}
		if closed[b.group] {
			b.locked = "접근 회원을 따로 정한 그룹"
		} else if cert != "" {
			b.locked = "본인 확인이 필요한 게시판"
		}
		b.kind = boardKind(b.skin)
		p.boards = append(p.boards, b)
	}
	return rows.Err()
}

// 스킨 이름은 theme/gallery처럼 앞에 다른 말이 붙을 수 있다.
func boardKind(skin string) models.Board {
	skin = strings.ToLower(skin)
	for _, candidate := range []struct {
		word string
		kind models.Board
	}{{"gall", models.BOARD_GALLERY}, {"photo", models.BOARD_GALLERY}, {"webzine", models.BOARD_WEBZINE}, {"blog", models.BOARD_BLOG}} {
		if strings.Contains(skin, candidate.word) {
			return candidate.kind
		}
	}
	return models.BOARD_BOARD
}

func (p *plan) scanBoard(src *source, b *board) error {
	const bunch = 20000
	var last, lastSecond uint32
	table := src.table(b.table())
	seen := make(map[string]bool)
	for {
		rows, err := src.db.Query(`SELECT wr_id, wr_parent, wr_num, wr_reply, wr_is_comment, wr_comment, wr_comment_reply, wr_datetime,
			FIND_IN_SET('secret', wr_option) > 0, LENGTH(wr_content), mb_id = '', IF(wr_is_comment = 0, ca_name, '')
			FROM `+table+` WHERE wr_id > ? ORDER BY wr_id LIMIT ?`, last, bunch)
		if err != nil {
			return err
		}
		count := 0
		for rows.Next() {
			var r row
			var reply, commentReply, datetime, category string
			var isComment, secret, guest bool
			var length int
			var wrComment int32
			if err := rows.Scan(&r.wr, &r.parentWr, &r.num, &reply, &isComment, &wrComment, &commentReply, &datetime, &secret, &length, &guest, &category); err != nil {
				_ = rows.Close()
				return err
			}
			count++
			last = r.wr
			// 날짜가 잘못된 글은 바로 앞 글의 시각을 따른다.
			if second := parseTime(datetime); second > 0 {
				lastSecond = uint32(second)
			}
			r.second = lastSecond
			if secret {
				r.flags |= flagSecret
			}
			if isComment {
				r.group = wrComment
				copy(r.reply[:], commentReply)
				b.longComment = max(b.longComment, length)
			} else {
				r.flags |= flagPost
				copy(r.reply[:], reply)
				b.longPost = max(b.longPost, length)
				if guest {
					p.guestPosts++
				}
				if name := strings.TrimSpace(category); name != "" {
					seen[name] = true
				} else {
					b.uncategorized = true
				}
			}
			b.rows = append(b.rows, r)
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if count < bunch {
			break
		}
	}
	// 설정에서 지운 분류도 글에 남아 있으면 되살린다.
	left := make([]string, 0)
	for name := range seen {
		if !slices.Contains(b.categories, name) {
			left = append(left, name)
		}
	}
	slices.Sort(left)
	b.categories = append(b.categories, left...)
	return nil
}

// moveSecretAnswers는 비밀 답변글과 그 댓글을 원글 아래로 보낸다. 그래야 질문한 사람이 계속 읽을 수 있다.
func (p *plan) moveSecretAnswers(b *board) {
	roots := make(map[int32]uint32)
	answers := false
	for i := range b.rows {
		r := &b.rows[i]
		if !r.is(flagPost) {
			continue
		}
		if r.reply[0] == 0 {
			roots[r.num] = r.wr
		} else {
			p.replies++
			answers = answers || r.is(flagSecret)
		}
	}
	if answers {
		for i := range b.rows {
			r := &b.rows[i]
			if r.is(flagPost) && r.is(flagSecret) && r.reply[0] != 0 && roots[r.num] > 0 {
				r.flags = r.flags&^flagPost | flagAnswer
				r.parentWr = roots[r.num]
				p.answers++
			}
		}
	}
	for i := range b.rows {
		r := &b.rows[i]
		if r.is(flagPost | flagAnswer) {
			continue
		}
		parent := b.find(r.parentWr)
		if parent == nil || !parent.is(flagPost|flagAnswer) {
			r.flags |= flagSkip
			p.orphans++
			continue
		}
		if r.is(flagSecret) {
			p.secretComment++
		}
	}
}

// loadGhosts는 회원 표에서 지워졌지만 글에는 아이디가 남은 사람을 찾는다.
func (p *plan) loadGhosts(src *source) error {
	known := make(map[string]bool, len(p.members))
	for _, m := range p.members {
		known[strings.ToLower(m.id)] = true
	}
	for _, b := range p.boards {
		rows, err := src.db.Query("SELECT mb_id, MAX(wr_name) FROM " + src.table(b.table()) + " WHERE mb_id <> '' GROUP BY mb_id")
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				_ = rows.Close()
				return err
			}
			if key := strings.ToLower(strings.TrimSpace(id)); !known[key] {
				known[key] = true
				p.members = append(p.members, member{id: strings.TrimSpace(id), nick: name, left: true, ghost: true})
			}
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

// number는 모든 게시판의 글을 날짜순으로 섞어 번호를 매긴다. NUBO의 목록과 첫 화면은 번호순이다.
func (p *plan) number() {
	type ref struct {
		second, index uint32
		board         uint16
	}
	posts, comments := make([]ref, 0), make([]ref, 0)
	for at, b := range p.boards {
		for i := range b.rows {
			switch entry := (ref{b.rows[i].second, uint32(i), uint16(at)}); {
			case b.rows[i].is(flagSkip):
			case b.rows[i].is(flagPost):
				posts = append(posts, entry)
			default:
				comments = append(comments, entry)
			}
		}
	}
	for _, list := range [][]ref{posts, comments} {
		slices.SortFunc(list, func(a, b ref) int {
			return cmp.Or(cmp.Compare(a.second, b.second), cmp.Compare(a.board, b.board), cmp.Compare(a.index, b.index))
		})
		for i, entry := range list {
			p.boards[entry.board].rows[entry.index].uid = uint32(i + 1)
		}
	}
	p.posts, p.comments = len(posts), len(comments)
}

// linkThreads는 'AAB' 같은 답글 표시를 직계 부모와 깊이로 바꾼다.
func (b *board) linkThreads() {
	order := make([]uint32, 0)
	for i := range b.rows {
		if r := &b.rows[i]; !r.is(flagPost | flagAnswer | flagSkip) {
			order = append(order, uint32(i))
		}
		if r := &b.rows[i]; r.is(flagAnswer) {
			r.root = r.uid
		}
	}
	slices.SortFunc(order, func(x, y uint32) int {
		a, c := &b.rows[x], &b.rows[y]
		return cmp.Or(cmp.Compare(a.parentWr, c.parentWr), cmp.Compare(a.group, c.group), slices.Compare(a.reply[:], c.reply[:]), cmp.Compare(a.wr, c.wr))
	})
	// 앞에서부터 읽으면 부모가 항상 먼저 나온다. 지금 줄기에 있는 댓글만 기억한다.
	stack := make([]*row, 0, 11)
	for at, index := range order {
		r := &b.rows[index]
		if at > 0 {
			if previous := &b.rows[order[at-1]]; previous.parentWr != r.parentWr || previous.group != r.group {
				stack = stack[:0]
			}
		}
		key := r.replyKey()
		for len(stack) > 0 {
			if top := stack[len(stack)-1].replyKey(); len(top) < len(key) && strings.HasPrefix(key, top) {
				break
			}
			stack = stack[:len(stack)-1]
		}
		switch post := b.find(r.parentWr); {
		case len(stack) > 0:
			up := stack[len(stack)-1]
			r.root, r.parent, r.depth = up.root, up.uid, up.depth+1
		case post.is(flagAnswer):
			// 답변글이 댓글이 되었으므로 거기 달린 댓글은 그 아래 답글이 된다.
			r.root, r.parent, r.depth = post.uid, post.uid, 1
		default:
			r.root = r.uid
		}
		stack = append(stack, r)
	}
	// 답변글의 댓글은 원글로 함께 옮긴다. 부모를 찾은 뒤에 바꿔야 한다.
	for _, index := range order {
		r := &b.rows[index]
		if post := b.find(r.parentWr); post.is(flagAnswer) {
			r.parentWr = post.parentWr
		}
	}
}

// cutEscaped는 이스케이프한 뒤에도 max 글자를 넘지 않게 자른다. &amp; 가운데가 잘리지 않는다.
func cutEscaped(text string, max int) string {
	text = strings.TrimSpace(text)
	for limit := max; ; limit-- {
		escaped := utils.Escape(utils.CutString(text, limit))
		if utf8.RuneCountInString(escaped) <= max {
			return escaped
		}
	}
}
