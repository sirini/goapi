package wordpress

import (
	"cmp"
	"fmt"
	"html"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// 워드프레스의 역할을 NUBO의 레벨로 바꾼 값. 글은 작성자부터 쓸 수 있다.
const (
	levelReader = 1
	levelWriter = 7
	levelEditor = 8
	levelAdmin  = 9
)

const readBunch = 500

// post는 옮길 글이다. 본문은 저장할 때 다시 읽는다.
type post struct {
	id, uid, author uint32
	second          int64
	secret, notice  bool
}

type comment struct {
	id, uid, up, member uint32
	post                int // posts에서의 자리
	second              int64
	root, parent, depth uint32
}

type category struct {
	id, parent uint32
	name, slug string
	title      string // "상위 / 하위"
}

type plan struct {
	src    *importer.Source
	report *importer.Report
	board  string // 글을 옮길 블로그의 주소

	title, info string
	hosts       map[string]bool // 이 사이트가 쓰던 주소
	zone        *time.Location
	pageRows    int
	sticky      map[uint32]bool

	members    []importer.Member
	admins     int
	writers    bool // 관리자 말고도 글을 쓰던 사람이 있다
	categories map[uint32]*category
	order      []uint32 // 글이 있는 분류를 이름 차례로
	loose      bool     // 분류가 없는 글이 있다
	tags       map[uint32]string
	terms      map[uint32][]uint32 // 글 번호 → 분류와 태그
	primary    map[uint32]uint32   // 플러그인으로 정한 대표 분류
	files      map[uint32]picture
	children   map[uint32][]uint32 // 글 번호 → 그 글에서 올린 사진
	covers     map[uint32]uint32   // 글 번호 → 대표 사진
	views      map[uint32]int64
	patterns   map[uint32]string

	posts       []post
	pages       []uint32
	drafts      []uint32
	comments    []comment
	guests      bool
	secret      int
	pings       int
	waiting     int
	orphans     int
	longPost    int
	longComment int
	blocks      int
	codes       map[string]int // 풀지 못하는 숏코드 → 글 수
	others      map[string]int // 옮기지 않는 글 종류
	lost        int
}

// look은 원본을 읽기만 하고 무엇을 어떤 번호로 옮길지 정한다.
func look(src *importer.Source, rep *importer.Report, board string) (importer.Site, error) {
	p := &plan{src: src, report: rep, board: board, hosts: make(map[string]bool), zone: importer.Seoul, sticky: make(map[uint32]bool),
		categories: make(map[uint32]*category), tags: make(map[uint32]string), terms: make(map[uint32][]uint32), primary: make(map[uint32]uint32),
		files: make(map[uint32]picture), children: make(map[uint32][]uint32), covers: make(map[uint32]uint32), views: make(map[uint32]int64),
		patterns: make(map[uint32]string), codes: make(map[string]int), others: make(map[string]int)}
	for _, step := range []struct {
		name string
		work func() error
	}{{"사이트 설정", p.loadSite}, {"올린 파일", p.loadFiles}, {"글의 덧붙은 값", p.loadMeta}, {"분류와 태그", p.loadTerms}, {"글", p.loadPosts}, {"회원", p.loadMembers}, {"댓글", p.loadComments}} {
		if err := step.work(); err != nil {
			return nil, fmt.Errorf("%s 정보를 읽지 못했습니다: %w", step.name, err)
		}
	}
	if len(p.posts)+len(p.pages)+len(p.drafts) == 0 {
		return nil, fmt.Errorf("옮길 글이 하나도 없습니다")
	}
	p.sortCategories()
	p.number()
	return p, nil
}

func (p *plan) Counts() (posts, comments int) { return len(p.posts), len(p.comments) }

func (p *plan) loadSite() error {
	src := p.src
	if err := src.Each("options", "SELECT option_name, option_value FROM "+src.Table("options")+
		" WHERE option_name IN ('siteurl', 'home', 'blogname', 'blogdescription', 'timezone_string', 'gmt_offset', 'posts_per_page', 'sticky_posts')", func(row func(...any) error) error {
		var name, value string
		if err := row(&name, &value); err != nil {
			return err
		}
		switch name {
		case "siteurl", "home":
			if parsed, err := url.Parse(value); err == nil {
				p.hosts[strings.ToLower(strings.TrimPrefix(parsed.Hostname(), "www."))] = true
			}
		case "blogname":
			p.title = strings.TrimSpace(html.UnescapeString(value))
		case "blogdescription":
			p.info = strings.TrimSpace(html.UnescapeString(value))
		case "timezone_string":
			if zone, err := time.LoadLocation(value); err == nil && value != "" {
				p.zone = zone
			}
		case "gmt_offset":
			if hours, err := strconv.ParseFloat(value, 64); err == nil && hours != 0 {
				p.zone = time.FixedZone("site", int(hours*3600))
			}
		case "posts_per_page":
			p.pageRows, _ = strconv.Atoi(value)
		case "sticky_posts":
			list, _ := importer.Unserialize(value).(map[string]any)
			for _, item := range list {
				if id, ok := importer.PHPInt(item); ok {
					p.sticky[uint32(id)] = true
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return src.Each("posts", "SELECT ID, post_content FROM "+src.Table("posts")+" WHERE post_type = 'wp_block' AND post_status = 'publish'", func(row func(...any) error) error {
		var id uint32
		var content string
		err := row(&id, &content)
		p.patterns[id] = content
		return err
	})
}

func (p *plan) loadFiles() error {
	src := p.src
	return src.Each("posts", "SELECT a.ID, a.post_parent, a.post_excerpt, f.meta_value, COALESCE(MAX(t.meta_value), '') FROM "+src.Table("posts")+" a JOIN "+src.Table("postmeta")+
		" f ON f.post_id = a.ID AND f.meta_key = '_wp_attached_file' LEFT JOIN "+src.Table("postmeta")+" t ON t.post_id = a.ID AND t.meta_key = '_wp_attachment_image_alt'"+
		" WHERE a.post_type = 'attachment' GROUP BY a.ID, a.post_parent, a.post_excerpt, a.menu_order, f.meta_value ORDER BY a.menu_order, a.ID", func(row func(...any) error) error {
		var id, parent uint32
		var file picture
		if err := row(&id, &parent, &file.caption, &file.file, &file.alt); err != nil {
			return err
		}
		if p.files[id].file != "" {
			return nil
		}
		p.files[id] = file
		if parent > 0 && utils.IsImage(file.file) {
			p.children[parent] = append(p.children[parent], id)
		}
		return nil
	})
}

func (p *plan) loadMeta() error {
	return p.src.Each("postmeta", "SELECT post_id, meta_key, meta_value FROM "+p.src.Table("postmeta")+" WHERE meta_key IN ('_thumbnail_id', '_yoast_wpseo_primary_category', 'rank_math_primary_category',"+
		" 'views', 'post_views_count', '_post_views', 'wpb_post_views_count') AND meta_value IS NOT NULL", func(row func(...any) error) error {
		var id uint32
		var key, value string
		if err := row(&id, &key, &value); err != nil {
			return err
		}
		number, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || number < 1 {
			return nil
		}
		switch key {
		case "_thumbnail_id":
			p.covers[id] = uint32(number)
		case "_yoast_wpseo_primary_category", "rank_math_primary_category":
			p.primary[id] = uint32(number)
		default:
			p.views[id] = max(p.views[id], min(number, 1<<31))
		}
		return nil
	})
}

func (p *plan) loadTerms() error {
	src := p.src
	if err := src.Each("terms", "SELECT t.term_id, t.name, t.slug, x.taxonomy, x.parent FROM "+src.Table("terms")+" t JOIN "+src.Table("term_taxonomy")+" x ON x.term_id = t.term_id WHERE x.taxonomy IN ('category', 'post_tag')", func(row func(...any) error) error {
		c := &category{}
		var kind string
		if err := row(&c.id, &c.name, &c.slug, &kind, &c.parent); err != nil {
			return err
		}
		c.name = strings.TrimSpace(html.UnescapeString(c.name))
		if kind == "category" {
			p.categories[c.id] = c
		} else {
			p.tags[c.id] = c.name
		}
		return nil
	}); err != nil {
		return err
	}
	for _, c := range p.categories {
		c.title = c.name
		for up, steps := p.categories[c.parent], 0; up != nil && steps < 10; up, steps = p.categories[up.parent], steps+1 {
			c.title = up.name + " / " + c.title
		}
	}
	return src.Each("term_relationships", "SELECT r.object_id, x.term_id FROM "+src.Table("term_relationships")+" r JOIN "+src.Table("term_taxonomy")+
		" x ON x.term_taxonomy_id = r.term_taxonomy_id WHERE x.taxonomy IN ('category', 'post_tag') ORDER BY r.object_id, x.term_id", func(row func(...any) error) error {
		var post, term uint32
		err := row(&post, &term)
		p.terms[post] = append(p.terms[post], term)
		return err
	})
}

// categoryOf는 글의 대표 분류다. NUBO의 글은 분류가 하나이므로 나머지는 태그가 된다.
func (p *plan) categoryOf(id uint32) *category {
	var first *category
	for _, term := range p.terms[id] {
		if c := p.categories[term]; c != nil {
			if p.primary[id] == term {
				return c
			}
			if first == nil {
				first = c
			}
		}
	}
	return first
}

// tagsOf는 글의 태그와 대표가 아닌 분류의 이름이다.
func (p *plan) tagsOf(id uint32) []string {
	names, chosen := make([]string, 0), p.categoryOf(id)
	for _, term := range p.terms[id] {
		if name := p.tags[term]; name != "" {
			names = append(names, name)
		} else if c := p.categories[term]; c != nil && c != chosen {
			names = append(names, c.name)
		}
	}
	return names
}

func (p *plan) sortCategories() {
	used := make(map[uint32]bool)
	for _, item := range p.posts {
		if c := p.categoryOf(item.id); c != nil {
			used[c.id] = true
		} else {
			p.loose = true
		}
	}
	for id := range used {
		p.order = append(p.order, id)
	}
	slices.SortFunc(p.order, func(a, b uint32) int {
		return cmp.Or(cmp.Compare(p.categories[a].title, p.categories[b].title), cmp.Compare(a, b))
	})
}

// typeNames는 옮기지 않는 글 종류 가운데 많이 쓰는 것의 이름이다.
var typeNames = map[string]string{"product": "우커머스 상품", "shop_order": "우커머스 주문", "product_variation": "우커머스 상품 옵션", "forum": "bbPress 게시판", "topic": "bbPress 글", "reply": "bbPress 답글", "tribe_events": "일정"}

func (p *plan) loadPosts() error {
	src := p.src
	if err := src.Each("posts", "SELECT post_type, COUNT(*) FROM "+src.Table("posts")+" WHERE post_status NOT IN ('trash', 'auto-draft', 'inherit') AND post_type NOT IN ('post', 'page', 'attachment', 'revision',"+
		" 'nav_menu_item', 'custom_css', 'customize_changeset', 'oembed_cache', 'user_request') AND post_type NOT LIKE 'wp\\_%' AND post_type NOT LIKE 'acf-%' GROUP BY post_type", func(row func(...any) error) error {
		var kind string
		var count int
		err := row(&kind, &count)
		name := typeNames[kind]
		if name == "" {
			name = "'" + kind + "' 종류의 글"
		}
		p.others[name] = count
		return err
	}); err != nil {
		return err
	}
	var last uint32
	for {
		count := 0
		if err := src.Each("posts", "SELECT ID, post_author, post_type, post_status, post_password <> '', COALESCE(CAST(post_date_gmt AS CHAR), ''), COALESCE(CAST(post_date AS CHAR), ''), post_content FROM "+src.Table("posts")+
			" WHERE ID > ? AND post_type IN ('post', 'page') ORDER BY ID LIMIT ?", func(row func(...any) error) error {
			var item post
			var kind, status, utc, local, content string
			if err := row(&item.id, &item.author, &kind, &status, &item.secret, &utc, &local, &content); err != nil {
				return err
			}
			count++
			last = item.id
			draft := status == "draft" || status == "pending" || status == "future"
			if !draft && status != "publish" && status != "private" {
				return nil // 휴지통, 저절로 만든 빈 글
			}
			if draft && strings.TrimSpace(content) == "" {
				return nil
			}
			expanded, plain := p.expand(content, item.id)
			if !plain {
				p.blocks++
			}
			for _, name := range leftCodes(expanded) {
				p.codes[name]++
			}
			switch {
			case kind == "page" && !draft:
				p.pages = append(p.pages, item.id)
			case kind == "page":
				p.others["쓰다 만 페이지"]++
			case draft:
				p.drafts = append(p.drafts, item.id)
			default:
				item.second = parseTime(utc, local, p.zone)
				item.secret = item.secret || status == "private"
				item.notice = p.sticky[item.id] && !item.secret
				if item.secret {
					p.secret++
				}
				p.longPost = max(p.longPost, len(expanded)*2)
				p.posts = append(p.posts, item)
			}
			return nil
		}, last, readBunch); err != nil {
			return err
		}
		if count < readBunch {
			return nil
		}
	}
}

func (p *plan) loadMembers() error {
	src := p.src
	wrote := make(map[uint32]int)
	for _, item := range p.posts {
		wrote[item.author]++
	}
	roles, notes := make(map[uint32]map[string]any), make(map[uint32]string)
	if err := src.Each("usermeta", "SELECT user_id, meta_key, meta_value FROM "+src.Table("usermeta")+" WHERE meta_key IN (?, 'description') AND meta_value IS NOT NULL", func(row func(...any) error) error {
		var id uint32
		var key, value string
		if err := row(&id, &key, &value); err != nil {
			return err
		}
		if key == "description" {
			notes[id] = value
		} else {
			roles[id], _ = importer.Unserialize(value).(map[string]any)
		}
		return nil
	}, src.Prefix+"capabilities"); err != nil {
		return err
	}
	if err := src.Each("users", "SELECT ID, user_login, user_pass, user_email, display_name, COALESCE(CAST(user_registered AS CHAR), '') FROM "+src.Table("users")+" ORDER BY ID", func(row func(...any) error) error {
		var m importer.Member
		var id uint32
		var signup string
		if err := row(&id, &m.Login, &m.Password, &m.Email, &m.Nick, &signup); err != nil {
			return err
		}
		m.Key, m.Signature = strconv.FormatUint(uint64(id), 10), notes[id]
		m.Signup = parseTime(signup, signup, time.UTC)
		role := roles[id]
		switch {
		case role["administrator"] != nil:
			m.Level = levelAdmin
			p.admins++
		case role["editor"] != nil:
			m.Level = levelEditor
		case role["author"] != nil || wrote[id] > 0:
			m.Level = levelWriter
		default:
			m.Level = levelReader
		}
		if m.Level >= levelWriter && m.Level < levelAdmin {
			p.writers = true
		}
		p.members = append(p.members, m)
		return nil
	}); err != nil {
		return err
	}
	// 글을 가장 많이 쓴 관리자가 NUBO의 관리자가 된다.
	chief := -1
	for i, m := range p.members {
		id, _ := strconv.ParseUint(m.Key, 10, 32)
		if m.Level != levelAdmin {
			continue
		}
		if chief < 0 {
			chief = i
			continue
		}
		best, _ := strconv.ParseUint(p.members[chief].Key, 10, 32)
		if wrote[uint32(id)] > wrote[uint32(best)] {
			chief = i
		}
	}
	for i := range p.members {
		m := &p.members[i]
		if i == chief {
			m.Admin = true
			continue
		}
		if m.Level == levelAdmin {
			p.report.Warn("관리자가 여럿입니다. %s은(는) 최고 레벨 회원으로 옮깁니다. 관리 권한은 관리 화면에서 다시 정해 주세요.", m.Login)
		}
		if !utils.KnownPasswordHash(m.Password) {
			p.lost++
		}
	}
	return nil
}

func (p *plan) findPost(id uint32) (int, bool) {
	return slices.BinarySearchFunc(p.posts, id, func(item post, id uint32) int { return cmp.Compare(item.id, id) })
}

func (p *plan) loadComments() error {
	src := p.src
	known := make(map[uint32]bool, len(p.members))
	for _, m := range p.members {
		id, _ := strconv.ParseUint(m.Key, 10, 32)
		known[uint32(id)] = true
	}
	return src.Each("comments", "SELECT comment_ID, comment_post_ID, comment_parent, user_id, comment_approved, comment_type, COALESCE(CAST(comment_date_gmt AS CHAR), ''), COALESCE(CAST(comment_date AS CHAR), ''), LENGTH(comment_content) FROM "+
		src.Table("comments")+" ORDER BY comment_ID", func(row func(...any) error) error {
		var c comment
		var post uint32
		var approved, kind, utc, local string
		var length int
		if err := row(&c.id, &post, &c.up, &c.member, &approved, &kind, &utc, &local, &length); err != nil {
			return err
		}
		switch {
		case kind != "" && kind != "comment":
			p.pings++
			return nil
		case approved == "0":
			p.waiting++
			return nil
		case approved != "1":
			return nil // 스팸과 휴지통
		}
		at, found := p.findPost(post)
		if !found {
			p.orphans++
			return nil
		}
		c.post, c.second = at, parseTime(utc, local, p.zone)
		if !known[c.member] {
			c.member = 0
			p.guests = true
		}
		// 이름과 줄바꿈 태그가 붙으므로 넉넉히 잡는다.
		p.longComment = max(p.longComment, length*2)
		p.comments = append(p.comments, c)
		return nil
	})
}

// number는 글과 댓글에 날짜순으로 번호를 매기고 답글의 줄기를 잇는다. NUBO의 목록과 첫 화면은 번호순이다.
func (p *plan) number() {
	order := make([]int, len(p.posts))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(p.posts[a].second, p.posts[b].second), cmp.Compare(a, b))
	})
	for uid, at := range order {
		p.posts[at].uid = uint32(uid + 1)
	}

	places := make(map[uint32]int, len(p.comments))
	parents := make([]int, len(p.comments))
	for i := range p.comments {
		c := &p.comments[i]
		parents[i] = -1
		// 승인하지 않았거나 지운 댓글에 단 답글은 새 줄기가 된다.
		if up, found := places[c.up]; found && p.comments[up].post == c.post {
			parents[i] = up
			c.second = max(c.second, p.comments[up].second)
		}
		places[c.id] = i
	}
	threads := make([]int, len(p.comments))
	for i := range threads {
		threads[i] = i
	}
	slices.SortFunc(threads, func(a, b int) int {
		return cmp.Or(cmp.Compare(p.comments[a].second, p.comments[b].second), cmp.Compare(a, b))
	})
	for uid, at := range threads {
		c := &p.comments[at]
		c.uid, c.root = uint32(uid+1), uint32(uid+1)
		if parents[at] >= 0 {
			up := &p.comments[parents[at]]
			c.root, c.parent, c.depth = up.root, up.uid, up.depth+1
		}
	}
}

func (p *plan) levels() [5]int {
	write := levelAdmin
	if p.writers {
		write = levelWriter
	}
	return [5]int{0, 0, write, levelReader, 0}
}

func (p *plan) status(item *post) models.Status {
	switch {
	case item.secret:
		return models.CONTENT_SECRET
	case item.notice:
		return models.CONTENT_NOTICE
	}
	return models.CONTENT_NORMAL
}
