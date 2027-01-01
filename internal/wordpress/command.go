package wordpress

import (
	"cmp"
	"database/sql"
	"flag"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/pkg/models"
)

var product = importer.Product{Name: "워드프레스", Object: "워드프레스를", Command: "import-wordpress", Setting: "import.wordpress"}

const usage = `워드프레스를 NUBO로 옮깁니다 (베타)

  goapi import-wordpress <워드프레스 폴더> --check   무엇이 옮겨지는지 확인만 합니다
  goapi import-wordpress <워드프레스 폴더>           옮깁니다

워드프레스의 DB와 파일은 읽기만 하고 바꾸지 않습니다. NUBO는 새로 설치해 글이 없는 상태여야 합니다.
접속 정보는 wp-config.php에서 읽습니다. 환경 변수로 정하는 사이트이거나 다른 서버로 DB를 복사해 왔다면 아래 옵션으로 알려 주세요.
비밀번호는 WP_DB_PASSWORD 환경 변수로도 넘길 수 있습니다.
`

var boardName = regexp.MustCompile(`^[A-Za-z0-9_]{2,30}$`)

// Run은 import-wordpress 명령이다.
func Run(args []string, openTarget func() (*sql.DB, error), prefix string) error {
	options := Options{Password: os.Getenv("WP_DB_PASSWORD")}
	flags := flag.NewFlagSet(product.Command, flag.ContinueOnError)
	flags.StringVar(&options.Uploads, "uploads", "", "올린 파일이 있는 폴더 (wp-content/uploads가 아닐 때)")
	flags.StringVar(&options.Host, "db-host", "", "워드프레스 DB 서버")
	flags.StringVar(&options.Port, "db-port", "", "워드프레스 DB 포트")
	flags.StringVar(&options.Name, "db-name", "", "워드프레스 DB 이름")
	flags.StringVar(&options.User, "db-user", "", "워드프레스 DB 사용자")
	flags.StringVar(&options.Prefix, "prefix", "", "워드프레스 테이블 접두사 (보통 wp_)")
	board := flags.String("board", "blog", "글을 옮길 블로그의 주소. /board/blog 의 blog 자리다")
	arguments, ok, err := importer.ParseArguments(flags, args, usage)
	if err != nil || !ok {
		return err
	}
	if !boardName.MatchString(*board) {
		return fmt.Errorf("--board에는 영문, 숫자, 밑줄을 2자부터 30자까지 쓸 수 있습니다")
	}
	options.Path = arguments.Path
	return importer.RunCommand(product, arguments, prefix, func() (*importer.Source, error) { return openSource(options) }, openTarget,
		func(src *importer.Source, rep *importer.Report) (importer.Site, error) { return look(src, rep, *board) })
}

// Describe는 무엇이 어떻게 옮겨지는지 알린다.
func (p *plan) Describe() {
	rep, count := p.report, importer.Comma
	photos := 0
	for _, file := range p.files {
		if file.file != "" {
			photos++
		}
	}
	rep.Say("")
	if p.title != "" {
		rep.Say("사이트: %s", p.title)
	}
	rep.Say("  회원 %s명", count(len(p.members)))
	rep.Say("  글 %s개, 페이지 %s개, 쓰던 글 %s개, 댓글 %s개", count(len(p.posts)), count(len(p.pages)), count(len(p.drafts)), count(len(p.comments)))
	rep.Say("  글이 있는 분류 %s개, 태그 %s개, 미디어 파일 %s개", count(len(p.order)), count(len(p.tags)), count(photos))
	rep.Say("")
	rep.Say("NUBO에 맞게 바뀌는 것")
	rep.Say("  · 모든 글은 블로그 하나(/board/%s)로 모입니다.", p.board)
	if len(p.pages) > 0 {
		rep.Say("  · 페이지는 사이트 화면(/page/이름)이 됩니다. 메뉴에는 관리 화면에서 직접 넣어 주세요.")
	}
	rep.Say("  · 분류가 여럿인 글은 대표 분류 하나만 남고 나머지는 태그가 됩니다. 하위 분류는 '상위 / 하위' 이름이 됩니다.")
	rep.Say("  · 대표 사진은 표지로, 요약문은 글의 요약으로, 고정한 글은 공지로 옮깁니다.")
	if p.secret > 0 {
		rep.Say("  · 비공개 글과 비밀번호를 건 글 %s개는 비밀글이 됩니다. 글쓴이와 관리자만 읽습니다.", count(p.secret))
	}
	if len(p.drafts) > 0 {
		rep.Say("  · 쓰던 글은 글쓴이의 임시 저장함에 넣습니다(한 사람에 %d개까지). 블로그 주인이 예약한 글은 그 시각에 NUBO에서 올라갑니다.", models.MaxPostDrafts)
	}
	if p.guests {
		rep.Say("  · 비회원 댓글은 '손님' 회원의 댓글이 되고 이름이 남습니다. 메일 주소와 홈페이지 주소는 옮기지 않습니다.")
	}
	rep.Say("  · 회원은 메일 주소나 예전 아이디로, 쓰던 비밀번호 그대로 로그인합니다.")
	if p.admins > 0 {
		rep.Say("  · 글을 가장 많이 쓴 관리자의 글은 NUBO 관리자의 글이 됩니다. 관리자 비밀번호는 NUBO를 설치할 때 정한 것을 씁니다.")
	}
	if p.writers {
		rep.Say("  · NUBO의 블로그에는 블로그 주인만 새 글을 씁니다. 여러 사람이 쓰려면 옮긴 뒤 게시판 수정에서 타입을 '게시판'으로 바꾸세요. 편집자와 글쓴이는 쓸 수 있는 레벨(%d 이상)로 옮깁니다.", levelWriter)
	}
	rep.Say("")
	rep.Say("옮기지 않는 것")
	rep.Say("  · 테마, 메뉴, 위젯, 플러그인과 그 자료, 글 수정 기록")
	if p.pings+p.waiting > 0 {
		rep.Say("  · 트랙백과 핑백 %s개, 승인을 기다리는 댓글 %s개, 스팸", count(p.pings), count(p.waiting))
	}
	for _, name := range slices.Sorted(maps.Keys(p.others)) {
		rep.Say("  · %s %s개", name, count(p.others[name]))
	}
	if len(p.codes) > 0 {
		names := slices.SortedFunc(maps.Keys(p.codes), func(a, b string) int { return cmp.Or(cmp.Compare(p.codes[b], p.codes[a]), cmp.Compare(a, b)) })
		list := make([]string, 0, 10)
		for _, name := range names[:min(10, len(names))] {
			list = append(list, fmt.Sprintf("[%s] 글 %s개", name, count(p.codes[name])))
		}
		rep.Warn("플러그인이 그리던 대괄호 표시(숏코드)는 글자 그대로 남습니다: %s", strings.Join(list, ", "))
	}
	if p.orphans > 0 {
		rep.Warn("글이 아닌 곳에 달린 댓글 %s개는 옮기지 않습니다.", count(p.orphans))
	}
	if p.lost > 0 {
		rep.Warn("비밀번호 형식을 알 수 없는 회원 %s명은 '비밀번호 찾기'로 다시 정해야 합니다.", count(p.lost))
	}
	if p.src.Count("blogs", "") > 1 {
		rep.Warn("여러 사이트를 묶어 쓰는 워드프레스입니다. 첫 사이트만 옮깁니다.")
	}
}
