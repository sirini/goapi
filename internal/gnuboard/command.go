package gnuboard

import (
	"database/sql"
	"flag"
	"os"

	"github.com/sirini/goapi/internal/importer"
)

var product = importer.Product{Name: "그누보드5", Object: "그누보드5를", Command: "import-gnuboard5", Setting: "import.gnuboard5"}

const usage = `그누보드5를 NUBO로 옮깁니다 (베타)

  goapi import-gnuboard5 <그누보드 폴더> --check   무엇이 옮겨지는지 확인만 합니다
  goapi import-gnuboard5 <그누보드 폴더>           옮깁니다

그누보드의 DB와 파일은 읽기만 하고 바꾸지 않습니다. NUBO는 새로 설치해 글이 없는 상태여야 합니다.
접속 정보는 그누보드의 data/dbconfig.php에서 읽습니다. 다른 서버로 DB를 복사해 왔다면 아래 옵션으로 알려 주세요.
비밀번호는 G5_DB_PASSWORD 환경 변수로도 넘길 수 있습니다.
`

// Run은 import-gnuboard5 명령이다.
func Run(args []string, openTarget func() (*sql.DB, error), prefix string) error {
	options := Options{Password: os.Getenv("G5_DB_PASSWORD")}
	flags := flag.NewFlagSet(product.Command, flag.ContinueOnError)
	flags.StringVar(&options.DataDir, "data", "", "그누보드의 data 폴더 (설치 폴더의 data가 아닐 때)")
	flags.StringVar(&options.Host, "db-host", "", "그누보드 DB 서버")
	flags.StringVar(&options.Port, "db-port", "", "그누보드 DB 포트")
	flags.StringVar(&options.Name, "db-name", "", "그누보드 DB 이름")
	flags.StringVar(&options.User, "db-user", "", "그누보드 DB 사용자")
	flags.StringVar(&options.Prefix, "prefix", "", "그누보드 테이블 접두사 (보통 g5_)")
	arguments, ok, err := importer.ParseArguments(flags, args, usage)
	if err != nil || !ok {
		return err
	}
	options.Path = arguments.Path
	return importer.RunCommand(product, arguments, prefix, func() (*importer.Source, error) { return openSource(options) }, openTarget, look)
}

func look(src *importer.Source, rep *importer.Report) (importer.Site, error) {
	return makePlan(src, rep)
}

// Counts는 옮길 글과 댓글 수다.
func (p *plan) Counts() (posts, comments int) { return p.posts, p.comments }

// Describe는 무엇이 어떻게 옮겨지는지 알린다.
func (p *plan) Describe() {
	src := p.src
	rep := p.report
	left := 0
	for _, m := range p.members {
		if m.left {
			left++
		}
	}
	rep.Say("")
	rep.Say("사이트: %s", p.title)
	rep.Say("  회원 %s명 (탈퇴했거나 지워진 회원 %s명 포함)", importer.Comma(len(p.members)), importer.Comma(left))
	rep.Say("  게시판 %s개, 글 %s개, 댓글 %s개", importer.Comma(len(p.boards)), importer.Comma(p.posts), importer.Comma(p.comments))
	rep.Say("  첨부 파일 %s개, 추천 %s개, 쪽지 %s개", importer.Comma(src.Count("board_file", "bf_file <> ''")), importer.Comma(src.Count("board_good", "bg_flag = 'good'")), importer.Comma(src.Count("memo", "")))
	rep.Say("")
	rep.Say("NUBO에 맞게 바뀌는 것")
	if p.replies-p.answers > 0 {
		rep.Say("  · 답변글 %s개는 따로 된 글이 되고 맨 위에 원글 링크가 붙습니다.", importer.Comma(p.replies-p.answers))
	}
	if p.answers > 0 {
		rep.Say("  · 비밀 답변글 %s개는 원글의 댓글이 됩니다. 질문한 회원이 계속 읽을 수 있습니다.", importer.Comma(p.answers))
	}
	if p.secretComment > 0 {
		rep.Say("  · 비밀 댓글 %s개는 그대로 글쓴이, 댓글쓴이, 관리자만 읽습니다.", importer.Comma(p.secretComment))
	}
	if p.guestPosts > 0 {
		rep.Say("  · 비회원 글 %s개는 '손님' 회원의 글이 되고 본문에 이름이 남습니다. 비회원 비밀글은 관리자만 볼 수 있습니다.", importer.Comma(p.guestPosts))
	}
	rep.Say("  · 회원은 메일 주소나 예전 아이디로, 쓰던 비밀번호 그대로 로그인합니다.")
	rep.Say("  · 최고관리자(%s)의 글은 NUBO 관리자의 글이 됩니다. 관리자 비밀번호는 NUBO를 설치할 때 정한 것을 씁니다.", p.admin)
	rep.Say("")
	rep.Say("옮기지 않는 것")
	rep.Say("  · 회원의 실명, 전화번호, 주소, 생일, IP 주소와 포인트 내역(잔액은 옮깁니다)")
	for _, item := range []struct {
		name, table, where string
	}{
		{"스크랩", "scrap", ""}, {"비추천", "board_good", "bg_flag = 'nogood'"}, {"1:1 문의", "qa_content", ""},
		{"내용 관리 페이지", "content", ""}, {"자주 하는 질문", "faq", ""}, {"투표", "poll", ""},
		{"소셜 로그인 연결", "member_social_profiles", ""}, {"영카트 상품", "shop_item", ""}, {"영카트 주문", "shop_order", ""},
	} {
		if count := src.Count(item.table, item.where); count > 0 {
			rep.Say("  · %s %s개", item.name, importer.Comma(count))
		}
	}
	rep.Say("  · 스킨, 플러그인, 여분 필드(wr_1~wr_10)")
	if p.orphans > 0 {
		rep.Warn("원글이 없는 댓글 %s개는 옮기지 않습니다.", importer.Comma(p.orphans))
	}
	for _, b := range p.boards {
		if b.locked != "" {
			rep.Warn("게시판 %s은 %s입니다. NUBO에 없는 제한이라 최고 레벨만 보도록 잠가서 옮깁니다.", b.id, b.locked)
		}
	}
}
