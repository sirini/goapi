package repositories

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

// 제목·본문 검색. 최신 글부터 번호 구간을 나누어 훑으며 찾은 글 번호를 쌓아 둔다.
//   - 목록은 보여 줄 만큼 찾으면 바로 멈춘다. 흔한 말은 앞의 몇 구간에서 끝난다.
//   - 전체 개수는 쪽 수를 셈하는 데만 쓰이므로 지금까지의 비율로 어림하고, 나머지는 뒤에서 마저 센다. 찾은 것이 적을 때만 잠깐 기다린다.
//   - 같은 검색을 다시 하거나 쪽을 넘기면 이어서 쓴다.
var searchCountPatience = 20 * time.Millisecond

// 드문 말은 글을 끝까지 훑어야 한다. 한 번에 이만큼만 찾고, 다 찾지 못했으면 찾은 만큼 먼저 답한다.
// 같은 요청을 다시 보내면 이어서 찾는다.
var searchFindPatience = 300 * time.Millisecond

const (
	searchLifetime = 5 * time.Minute
	maxSearches    = 300
	// 이보다 뒤쪽을 보려면 저장한 번호로는 모자라므로 처음부터 SQL로 찾는다.
	maxSearchUids = 10_000
	// 이만큼 찾았으면 전체 개수를 어림하려고 더 기다리지 않는다.
	enoughToGuess = 10
)

type searchKey struct {
	db       *sql.DB
	boardUid uint
	option   models.Search
	keyword  string
	// 게시판 하나에서 분류를 골라 찾을 때만 쓴다.
	categoryUid uint
	// 통합 검색에서 함께 찾을 게시판들. 이때 boardUid는 0이다.
	boards string
	// 게시판 관리자는 비밀글도 찾는다. 회원 자신의 비밀글은 따로 더한다.
	secrets bool
}

type postSearch struct {
	mu      sync.Mutex
	key     searchKey
	started time.Time
	uids    []uint // 최신순. maxSearchUids개까지만 담는다.
	total   uint   // 지금까지 찾은 개수
	top     uint   // 살펴본 가장 새 번호
	next    uint   // 이 번호보다 작은 글은 아직 보지 않았다. 1이면 끝났다.
	step    uint
	counted bool // 개수를 한 번 기다려 세었다. 그 뒤로는 기다리지 않고 지금까지 센 값으로 답한다.
}

type postSearches struct {
	mu   sync.Mutex
	all  map[searchKey]*postSearch
	slot chan struct{} // 뒤에서 마저 세는 일은 한 번에 하나만 한다.
	// 지금 결과를 기다리는 사람 수. 있으면 뒤에서 세는 일은 쉰다.
	waiting atomic.Int32
}

var searches = &postSearches{all: make(map[searchKey]*postSearch), slot: make(chan struct{}, 1)}

func (s *postSearches) get(key searchKey) *postSearch {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.all[key]; found != nil && time.Since(found.started) < found.lifetime() {
		return found
	}
	if len(s.all) >= maxSearches {
		clear(s.all)
	}
	s.all[key] = &postSearch{key: key, started: time.Now(), step: 2000}
	return s.all[key]
}

// 이미 지나친 글에 새 댓글이 달려도 다시 보지 않으므로 댓글 검색은 짧게 쓴다.
func (s *postSearch) lifetime() time.Duration {
	if s.key.option == models.SEARCH_COMMENT {
		return time.Minute
	}
	return searchLifetime
}

// 댓글을 고치거나 지우거나 비밀로 바꾸면 그 댓글로 찾은 결과를 버린다.
func (s *postSearches) resetComments(db *sql.DB) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.all {
		if key.db == db && key.option == models.SEARCH_COMMENT {
			delete(s.all, key)
		}
	}
}

func (s *postSearches) holds(search *postSearch) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all[search.key] == search
}

// 글을 고치거나 상태, 게시판이 바뀌면 이미 지나친 글이 새로 맞을 수 있으므로 버린다.
func (s *postSearches) reset(db *sql.DB) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.all {
		if key.db == db {
			delete(s.all, key)
		}
	}
}

func (s *postSearch) condition() (string, []any) {
	status, args := "status = ?", []any{models.CONTENT_NORMAL}
	if s.key.secrets {
		status, args = "status IN (?, ?)", append(args, models.CONTENT_SECRET)
	}
	if s.key.categoryUid > 0 {
		status, args = status+" AND category_uid = ?", append(args, s.key.categoryUid)
	}
	clause, textArgs := textCondition(s.key.option, s.key.keyword, s.key.secrets)
	return fmt.Sprintf("board_uid IN (%s) AND %s AND %s", s.boards(), status, clause), append(args, textArgs...)
}

// 글 표(p)에서 이 말이 든 글을 찾는 조건. 댓글은 누구나 읽을 수 있는 것만 보고, secrets이면 비밀 댓글도 본다.
func textCondition(option models.Search, keyword string, secrets bool) (string, []any) {
	like := "%" + keyword + "%"
	switch option {
	case models.SEARCH_TITLE_CONTENT:
		return "(p.title LIKE ? OR p.content LIKE ?)", []any{like, like}
	case models.SEARCH_COMMENT:
		status, args := "k.status = ?", []any{models.CONTENT_NORMAL}
		if secrets {
			status, args = "k.status IN (?, ?)", append(args, models.CONTENT_SECRET)
		}
		return fmt.Sprintf("EXISTS (SELECT 1 FROM %s%s AS k WHERE k.post_uid = p.uid AND %s AND k.content LIKE ?)",
			configs.Env.Prefix, models.TABLE_COMMENT, status), append(args, like)
	}
	return fmt.Sprintf("p.%s LIKE ?", option.String()), []any{like}
}

func (s *postSearch) boards() string {
	if s.key.boards != "" {
		return s.key.boards
	}
	return fmt.Sprint(s.key.boardUid)
}

func (s *postSearch) hint() string {
	// 게시판 하나의 본문은 그 게시판 글만, 여러 게시판의 본문은 번호순으로 읽는다.
	if s.key.boards != "" && s.key.option != models.SEARCH_TITLE {
		return "/*+ INDEX(p PRIMARY) */"
	}
	return searchHint("p", s.key.option)
}

// 제목은 색인만 읽고 찾는다. 본문은 글을 읽어야 한다.
func searchHint(alias string, option models.Search) string {
	if option == models.SEARCH_TITLE {
		return fmt.Sprintf("/*+ INDEX(%s idx_post_title_search) */", alias)
	}
	return boardListHint(alias)
}

// from 이상 below 미만에서 맞는 글 번호. room개까지만 번호를 담고 개수는 모두 센다.
func (s *postSearch) scan(from uint, below uint, room int) ([]uint, uint, error) {
	condition, args := s.condition()
	table := fmt.Sprintf("%s%s AS p", configs.Env.Prefix, models.TABLE_POST)
	args = append(args, from, below)
	if room <= 0 {
		var count uint
		err := s.key.db.QueryRow(fmt.Sprintf("SELECT %s COUNT(*) FROM %s WHERE %s AND uid >= ? AND uid < ?",
			s.hint(), table, condition), args...).Scan(&count)
		return nil, count, err
	}
	// 거꾸로 읽으면 DB가 앞으로 읽을 자리를 미리 가져오지 못해 훨씬 느리다. 읽은 뒤에 뒤집는다.
	rows, err := s.key.db.Query(fmt.Sprintf("SELECT %s uid FROM %s WHERE %s AND uid >= ? AND uid < ?",
		s.hint(), table, condition), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var uids []uint
	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			return nil, 0, err
		}
		uids = append(uids, uid)
	}
	slices.SortFunc(uids, func(a, b uint) int { return cmp.Compare(b, a) })
	return uids[:min(room, len(uids))], uint(len(uids)), rows.Err()
}

// 지난번 이후에 올라온 글을 앞에 더한다. 처음이면 시작할 자리를 정한다.
func (s *postSearch) catchUp() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var top uint
	query, args := "SELECT COALESCE(MAX(uid), 0) FROM %s%s", []any{}
	if s.key.boards == "" {
		query, args = "SELECT "+boardListHint("p")+" COALESCE(MAX(uid), 0) FROM %s%s AS p WHERE board_uid = ?", append(args, s.key.boardUid)
	}
	if err := s.key.db.QueryRow(fmt.Sprintf(query, configs.Env.Prefix, models.TABLE_POST), args...).Scan(&top); err != nil {
		return err
	}
	if s.next == 0 {
		s.top, s.next = top, top+1
		return nil
	}
	if top <= s.top {
		return nil
	}
	uids, count, err := s.scan(s.top+1, top+1, maxSearchUids)
	if err != nil {
		return err
	}
	s.uids, s.total, s.top = append(uids, s.uids...), s.total+count, top
	if len(s.uids) > maxSearchUids {
		s.uids = s.uids[:maxSearchUids]
	}
	return nil
}

// 다음 구간을 살펴본다. 한 구간이 5~20ms쯤 걸리도록 크기를 맞춘다.
// 사람이 기다리는 동안에는 이웃한 두 구간을 함께 읽어 시간을 줄인다. 첫 구간에서 끝나는 흔한 말은 하나만 읽는다.
func (s *postSearch) advance(hurry bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.next <= 1 {
		return nil
	}
	start := func(below uint) uint {
		if below > s.step {
			return below - s.step
		}
		return 1
	}
	type part struct {
		from, below uint
		uids        []uint
		count       uint
		err         error
	}
	parts := []part{{from: start(s.next), below: s.next}}
	if from := parts[0].from; hurry && s.next <= s.top && from > 1 {
		parts = append(parts, part{from: start(from), below: from})
	}
	started, room := time.Now(), maxSearchUids-len(s.uids)
	var wg sync.WaitGroup
	for i := range parts[1:] {
		wg.Go(func() {
			p := &parts[i+1]
			p.uids, p.count, p.err = s.scan(p.from, p.below, room)
		})
	}
	parts[0].uids, parts[0].count, parts[0].err = s.scan(parts[0].from, parts[0].below, room)
	wg.Wait()
	for _, p := range parts {
		if p.err != nil {
			return p.err
		}
		s.uids = append(s.uids, p.uids[:min(len(p.uids), maxSearchUids-len(s.uids))]...)
		s.total, s.next = s.total+p.count, p.from
	}
	if took := time.Since(started); took < 5*time.Millisecond {
		s.step *= 2
	} else if took > 20*time.Millisecond && s.step > 500 {
		s.step /= 2
	}
	return nil
}

func (s *postSearch) state() (found int, total uint, done bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.uids), s.total, s.next == 1 || s.top == 0
}

// enough가 될 때까지, 또는 정한 시간이 지날 때까지 살펴본다. 시간이 모자라 더 나올 수 있으면 true를 돌려준다.
func (s *postSearch) lookUntil(enough func(uids []uint) bool) (bool, error) {
	searches.waiting.Add(1)
	defer searches.waiting.Add(-1)
	if err := s.catchUp(); err != nil {
		return false, err
	}
	for deadline := time.Now().Add(searchFindPatience); ; {
		s.mu.Lock()
		finished := s.next == 1 || s.top == 0 || enough(s.uids)
		s.mu.Unlock()
		if finished {
			return false, nil
		}
		// 아무리 바빠도 물을 때마다 한 구간은 나아간다.
		if err := s.advance(true); err != nil {
			return false, err
		}
		if !time.Now().Before(deadline) {
			_, _, done := s.state()
			return !done, nil
		}
	}
}

// 앞에서 offset개를 건너뛴 limit개
func (s *postSearch) find(offset uint, limit uint) ([]uint, bool, error) {
	more, err := s.lookUntil(func(uids []uint) bool { return uint(len(uids)) >= offset+limit })
	if err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found := uint(len(s.uids))
	first := min(offset, found)
	return slices.Clone(s.uids[first:min(first+limit, found)]), more && found < offset+limit, nil
}

// since보다 오래된 limit개. 저장한 번호로 답할 수 없을 만큼 뒤쪽이면 ok가 false다.
func (s *postSearch) findBelow(since uint, limit uint) (uids []uint, more bool, ok bool, err error) {
	below := func(uids []uint) []uint {
		first, _ := slices.BinarySearchFunc(uids, since, func(uid uint, since uint) int {
			if uid >= since {
				return -1
			}
			return 1
		})
		return uids[first:min(first+int(limit), len(uids))]
	}
	full := func(uids []uint) bool { return len(uids) >= maxSearchUids || uint(len(below(uids))) >= limit }
	if more, err = s.lookUntil(full); err != nil {
		return nil, false, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	uids = slices.Clone(below(s.uids))
	enough := uint(len(uids)) >= limit
	return uids, more && !enough, enough || len(s.uids) < maxSearchUids, nil
}

func (s *postSearch) count() uint {
	if err := s.catchUp(); err != nil {
		return 0
	}
	s.mu.Lock()
	// 충분히 찾았으면 그 비율로 어림한다. 거의 다 본 작은 게시판은 마저 세어 정확한 값을 준다.
	counted := s.counted || len(s.uids) >= enoughToGuess && s.next > 4*s.step
	s.counted = true
	s.mu.Unlock()
	for deadline := time.Now().Add(searchCountPatience); ; {
		if _, total, done := s.state(); done {
			return total
		}
		if counted {
			break
		}
		if err := s.advance(true); err != nil || !time.Now().Before(deadline) {
			break
		}
	}
	go s.finish()
	s.mu.Lock()
	defer s.mu.Unlock()
	if seen := s.top + 1 - s.next; s.next > 1 && seen > 0 {
		return max(s.total, uint(float64(s.total)*float64(s.top)/float64(seen)))
	}
	return s.total
}

// 남은 구간을 뒤에서 센다. 다른 일을 방해하지 않게 쉬어 가며 한다.
func (s *postSearch) finish() {
	select {
	case searches.slot <- struct{}{}:
		defer func() { <-searches.slot }()
	default:
		return
	}
	for {
		if _, _, done := s.state(); done || time.Since(s.started) > s.lifetime() || !searches.holds(s) {
			return
		}
		if searches.waiting.Load() > 0 {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		started := time.Now()
		if err := s.advance(false); err != nil {
			return
		}
		time.Sleep(4 * time.Since(started))
	}
}

func isTextSearch(param models.BoardListParam) bool {
	return len(param.Keyword) > 0 && !param.Trade.Active() &&
		param.Option.LooksThroughText()
}

func (r *NuboBoardRepository) textSearch(param models.BoardListParam) *postSearch {
	return searches.get(searchKey{
		db: r.db, boardUid: param.BoardUid, option: param.Option, keyword: param.Keyword,
		categoryUid: param.CategoryUid, secrets: param.SearchAllSecrets})
}

// 회원이 자기 비밀글을 찾을 때 더하는 조건. 한 사람의 글만 보므로 따로 저장하지 않는다.
func ownSecretCondition(param models.BoardListParam) (string, []any, bool) {
	if param.SearchAllSecrets || param.UserUid < 1 {
		return "", nil, false
	}
	clause, textArgs := textCondition(param.Option, param.Keyword, false)
	condition, args := "p.user_uid = ? AND p.board_uid = ? AND p.status = ?", []any{param.UserUid, param.BoardUid, models.CONTENT_SECRET}
	if param.CategoryUid > 0 {
		condition, args = condition+" AND p.category_uid = ?", append(args, param.CategoryUid)
	}
	return condition + " AND " + clause, append(args, textArgs...), true
}

func (r *NuboBoardRepository) ownSecrets(param models.BoardListParam) ([]uint, error) {
	condition, args, ok := ownSecretCondition(param)
	if !ok {
		return nil, nil
	}
	rows, err := r.db.Query(fmt.Sprintf("SELECT /*+ INDEX(p user_uid) */ p.uid FROM %s%s AS p WHERE %s ORDER BY p.uid DESC",
		configs.Env.Prefix, models.TABLE_POST, condition), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var uids []uint
	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		uids = append(uids, uid)
	}
	return uids, rows.Err()
}

func (r *NuboBoardRepository) countTextSearch(param models.BoardListParam) uint {
	own, err := r.ownSecrets(param)
	if err != nil {
		return 0
	}
	return r.textSearch(param).count() + uint(len(own))
}

// 한 쪽에 보일 글 번호와, 오래된 글에서 더 나올 수 있는지. 저장한 번호로 답할 수 없을 만큼 뒤쪽이면 ok가 false다.
func (r *NuboBoardRepository) findTextSearch(param models.BoardListParam, limit uint, offset uint) (uids []uint, more bool, ok bool, err error) {
	if offset+limit > maxSearchUids {
		return nil, false, false, nil
	}
	own, err := r.ownSecrets(param)
	if err != nil {
		return nil, false, false, err
	}
	if len(own) == 0 {
		uids, more, err = r.textSearch(param).find(offset, limit)
		return uids, more, true, err
	}
	uids, more, err = r.textSearch(param).find(0, offset+limit)
	if err != nil {
		return nil, false, false, err
	}
	merged := make([]uint, 0, len(uids)+len(own))
	for len(uids) > 0 || len(own) > 0 {
		if len(own) == 0 || len(uids) > 0 && uids[0] > own[0] {
			merged, uids = append(merged, uids[0]), uids[1:]
		} else {
			merged, own = append(merged, own[0]), own[1:]
		}
	}
	first := min(offset, uint(len(merged)))
	return merged[first:min(first+limit, uint(len(merged)))], more, true, nil
}

func uidList(uids []uint) string {
	texts := make([]string, len(uids))
	for i, uid := range uids {
		texts[i] = fmt.Sprint(uid)
	}
	return strings.Join(texts, ",")
}
