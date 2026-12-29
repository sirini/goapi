package rhymix

import (
	"database/sql"
	"flag"
	"os"
	"strings"

	"github.com/sirini/goapi/internal/importer"
)

var product = importer.Product{Name: "라이믹스", Object: "라이믹스를", Command: "import-rhymix", Setting: "import.rhymix"}

const usage = `라이믹스를 NUBO로 옮깁니다 (베타)

  goapi import-rhymix <라이믹스 폴더> --check   무엇이 옮겨지는지 확인만 합니다
  goapi import-rhymix <라이믹스 폴더>           옮깁니다

라이믹스의 DB와 파일은 읽기만 하고 바꾸지 않습니다. NUBO는 새로 설치해 글이 없는 상태여야 합니다.
접속 정보는 라이믹스의 files/config/config.php에서 읽습니다. 다른 서버로 DB를 복사해 왔다면 아래 옵션으로 알려 주세요.
비밀번호는 RX_DB_PASSWORD 환경 변수로도 넘길 수 있습니다.
`

// Run은 import-rhymix 명령이다.
func Run(args []string, openTarget func() (*sql.DB, error), prefix string) error {
	options := Options{Password: os.Getenv("RX_DB_PASSWORD")}
	flags := flag.NewFlagSet(product.Command, flag.ContinueOnError)
	flags.StringVar(&options.Host, "db-host", "", "라이믹스 DB 서버")
	flags.StringVar(&options.Port, "db-port", "", "라이믹스 DB 포트")
	flags.StringVar(&options.Name, "db-name", "", "라이믹스 DB 이름")
	flags.StringVar(&options.User, "db-user", "", "라이믹스 DB 사용자")
	flags.StringVar(&options.Prefix, "prefix", "", "라이믹스 테이블 접두사 (보통 rx_ 또는 xe_)")
	galleries := flags.String("gallery", "", "사진 게시판으로 옮길 게시판 주소. 쉼표로 여럿 적는다 (예: photo,travel)")
	arguments, ok, err := importer.ParseArguments(flags, args, usage)
	if err != nil || !ok {
		return err
	}
	options.Path = arguments.Path
	return importer.RunCommand(product, arguments, prefix, func() (*importer.Source, error) { return openSource(options) }, openTarget,
		func(src *importer.Source, rep *importer.Report) (importer.Site, error) {
			return look(src, rep, strings.FieldsFunc(*galleries, func(r rune) bool { return r == ',' || r == ' ' })...)
		})
}

// Describe는 무엇이 어떻게 옮겨지는지 알린다.
func (p *plan) Describe() {
	rep, src, count := p.report, p.src, importer.Comma
	left, fields := 0, 0
	for _, m := range p.members {
		if m.Left {
			left++
		}
	}
	for _, b := range p.boards {
		fields += len(b.fields)
	}
	rep.Say("")
	if p.title != "" {
		rep.Say("사이트: %s", p.title)
	}
	rep.Say("  회원 %s명 (탈퇴했거나 지워진 회원 %s명 포함)", count(len(p.members)), count(left))
	rep.Say("  게시판 %s개, 글 %s개, 댓글 %s개", count(len(p.boards)), count(p.posts), count(p.comments))
	rep.Say("  첨부 파일 %s개, 추천 %s개, 쪽지 %s개", count(src.Count("files", "isvalid = 'Y'")),
		count(src.Count("document_voted_log", "point > 0")+src.Count("comment_voted_log", "point > 0")), count(src.Count("member_message", "message_type <> 'S'")))
	rep.Say("  투표 %s개, 스크랩 %s개, 추가 입력 항목 %s개", count(src.Count("poll", "")), count(src.Count("member_scrap", "")), count(fields))
	rep.Say("")
	rep.Say("NUBO에 맞게 바뀌는 것")
	rep.Say("  · 회원은 메일 주소나 예전 아이디로, 쓰던 비밀번호 그대로 로그인합니다.")
	if p.admins > 0 {
		rep.Say("  · 최고관리자의 글은 NUBO 관리자의 글이 됩니다. 관리자 비밀번호는 NUBO를 설치할 때 정한 것을 씁니다.")
	}
	rep.Say("  · 그룹별 권한은 레벨로 바뀝니다. 정확히 나눌 수 없는 게시판은 최고 레벨만 쓰도록 잠급니다.")
	if p.secret > 0 {
		rep.Say("  · 비밀글, 나만 보는 글, 상담 게시판의 글 %s개는 글쓴이와 관리자만 읽습니다.", count(p.secret))
	}
	if p.guests {
		rep.Say("  · 비회원과 익명으로 쓴 글은 '손님' 회원의 글이 되고 본문에 이름이 남습니다. 익명 글의 글쓴이는 옮기지 않습니다.")
	}
	if len(p.photoBoards) > 0 {
		list := strings.Join(p.photoBoards, ",")
		rep.Say("")
		rep.Say("글마다 사진이 있는 게시판입니다: %s", list)
		rep.Say("  사진첩처럼 보이게 하려면 옮길 때 --gallery %s 를 붙이세요. 옮긴 뒤에는 목록에 사진이 나오게 바꾸기 어렵습니다.", list)
	}
	rep.Say("")
	rep.Say("옮기지 않는 것")
	rep.Say("  · 회원의 실명, 전화번호, 생일, IP 주소와 회원 추가 항목")
	for _, item := range []struct {
		name  string
		count int
	}{
		{"비추천", src.Count("document_voted_log", "point < 0") + src.Count("comment_voted_log", "point < 0")},
		{"친구 목록", src.Count("member_friend", "")}, {"소셜 로그인 연결", src.Count("sociallogin", "")}, {"글 수정 기록", src.Count("document_histories", "")},
	} {
		if item.count > 0 {
			rep.Say("  · %s %s개", item.name, count(item.count))
		}
	}
	for name, number := range p.others {
		rep.Say("  · %s %s개", name, count(number))
	}
	rep.Say("  · 페이지, 메뉴, 레이아웃, 위젯, 애드온, 서드파티 모듈의 자료")
	if p.lost > 0 {
		rep.Warn("비밀번호 형식을 알 수 없는 회원 %s명은 '비밀번호 찾기'로 다시 정해야 합니다.", count(p.lost))
	}
	if p.orphans > 0 {
		rep.Warn("원글이 없거나 옮기지 않는 글에 달린 댓글 %s개는 옮기지 않습니다.", count(p.orphans))
	}
	for _, b := range p.boards {
		if _, exact := b.levels(p.groupLevels); !exact {
			rep.Warn("게시판 %s의 그룹 권한은 NUBO의 레벨로 정확히 나눌 수 없어 최고 레벨만 쓰도록 잠가서 옮깁니다.", b.mid)
		}
	}
}

// levels는 목록, 읽기, 쓰기, 댓글, 내려받기 레벨이다.
func (b *board) levels(groups map[int]int) (levels [5]int, exact bool) {
	exact = true
	take := func(g grant, unset int) int {
		level, ok := g.levelFor(groups, unset)
		exact = exact && ok
		return level
	}
	access := take(b.access, levelGuest)
	list := max(access, take(b.list, levelGuest))
	view := max(access, take(b.view, levelGuest))
	return [5]int{list, view, max(access, take(b.write, levelGuest)), max(view, take(b.comment, levelGuest)), view}, exact
}
