package gnuboard

import (
	"bufio"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

const (
	// settingKey는 옮기기가 어디까지 끝났는지 적어 두는 사이트 설정이다.
	settingKey   = "import.gnuboard5"
	stageWriting = "writing"
	stageFiles   = "files"
	stageDone    = "done"

	contact = "admin@nubohub.org"
	usage   = `그누보드5를 NUBO로 옮깁니다 (베타)

  goapi import-gnuboard5 <그누보드 폴더> --check   무엇이 옮겨지는지 확인만 합니다
  goapi import-gnuboard5 <그누보드 폴더>           옮깁니다

그누보드의 DB와 파일은 읽기만 하고 바꾸지 않습니다. NUBO는 새로 설치해 글이 없는 상태여야 합니다.
접속 정보는 그누보드의 data/dbconfig.php에서 읽습니다. 다른 서버로 DB를 복사해 왔다면 아래 옵션으로 알려 주세요.
비밀번호는 G5_DB_PASSWORD 환경 변수로도 넘길 수 있습니다.
`
)

// Run은 import-gnuboard5 명령이다.
func Run(args []string, openTarget func() (*sql.DB, error), prefix string) error {
	options := Options{Password: os.Getenv("G5_DB_PASSWORD")}
	flags := flag.NewFlagSet("import-gnuboard5", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), usage+"\n")
		flags.PrintDefaults()
	}
	flags.StringVar(&options.DataDir, "data", "", "그누보드의 data 폴더 (설치 폴더의 data가 아닐 때)")
	flags.StringVar(&options.Host, "db-host", "", "그누보드 DB 서버")
	flags.StringVar(&options.Port, "db-port", "", "그누보드 DB 포트")
	flags.StringVar(&options.Name, "db-name", "", "그누보드 DB 이름")
	flags.StringVar(&options.User, "db-user", "", "그누보드 DB 사용자")
	flags.StringVar(&options.Prefix, "prefix", "", "그누보드 테이블 접두사 (보통 g5_)")
	check := flags.Bool("check", false, "저장하지 않고 확인만 합니다")
	yes := flags.Bool("yes", false, "묻지 않고 바로 옮깁니다")
	workers := flags.Int("workers", max(2, min(8, runtime.NumCPU()/2)), "동시에 처리할 개수")

	// 폴더를 옵션 앞에 써도 뒤에 써도 되게 한다.
	if err := flags.Parse(args); err != nil {
		return ignoreHelp(err)
	}
	if rest := flags.Args(); len(rest) > 0 {
		options.Path = rest[0]
		if err := flags.Parse(rest[1:]); err != nil {
			return ignoreHelp(err)
		}
		if flags.NArg() > 0 {
			return fmt.Errorf("알 수 없는 값입니다: %s", flags.Arg(0))
		}
	}
	if *workers < 1 || *workers > 64 {
		return fmt.Errorf("--workers는 1에서 64 사이여야 합니다")
	}

	logName := "import-gnuboard5-" + time.Now().Format("20060102-150405") + ".log"
	logFile, err := os.OpenFile(logName, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("기록 파일을 만들 수 없습니다: %w", err)
	}
	defer logFile.Close()
	rep := &report{log: logFile, screen: os.Stdout}

	src, err := openSource(options)
	if err != nil {
		return err
	}
	defer src.db.Close()

	var db *sql.DB
	if !*check {
		if db, err = openTarget(); err != nil {
			return err
		}
		defer db.Close()
	}
	confirm := func() bool { return *yes || ask(os.Stdin, os.Stdout) }
	if err := Import(src, db, prefix, rep, *workers, confirm); err != nil {
		rep.say("❌ %v", err)
		rep.say("")
		rep.say("해결되지 않으면 기록 파일(%s)과 함께 %s 으로 알려 주세요.", logName, contact)
		rep.say("기록 파일에는 회원 아이디와 파일 이름이 들어 있으니, 보내기 전에 확인하고 필요하면 지워 주세요.")
		return ErrReported
	}
	rep.say("기록: %s", logName)
	return nil
}

// ErrReported는 이미 화면에 알린 실패다.
var ErrReported = errors.New("import failed")

func ignoreHelp(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

func ask(in io.Reader, out io.Writer) bool {
	fmt.Fprint(out, "\n이 내용으로 옮길까요? (y/N) ")
	answer, _ := bufio.NewReader(in).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

// Import는 원본을 확인하고, db가 있으면 옮긴다. 파일을 옮기다 멈춘 적이 있으면 그 일부터 이어서 한다.
func Import(src *source, db *sql.DB, prefix string, rep *report, workers int, confirm func() bool) error {
	photos := &photoWorker{db: db, prefix: prefix, dataDir: src.dataDir, report: rep}
	if db != nil {
		stage, err := readStage(db, prefix)
		if err != nil {
			return err
		}
		switch stage {
		case stageDone:
			return fmt.Errorf("이 NUBO에는 이미 그누보드5를 옮겼습니다. 다시 옮기려면 빈 DB를 새로 만들어 goapi install부터 하세요")
		case stageWriting:
			return fmt.Errorf("지난번에 글을 저장하다 멈췄습니다. 반쯤 저장된 내용이 남지 않도록 빈 DB를 새로 만들어 goapi install부터 다시 하세요")
		case stageFiles:
			rep.say("글은 모두 옮겼습니다. 남은 파일부터 이어서 옮깁니다.")
			if err := photos.run(workers); err != nil {
				return err
			}
			return finish(db, prefix, rep)
		}
		if err := checkEmpty(db, prefix); err != nil {
			return err
		}
	}

	rep.say("그누보드를 살펴봅니다…")
	p, err := makePlan(src, rep)
	if err != nil {
		return err
	}
	p.describe(src)
	if db == nil {
		rep.say("")
		rep.say("확인만 했습니다. 아무것도 저장하지 않았습니다.")
		return nil
	}
	if !confirm() {
		rep.say("옮기지 않았습니다.")
		return nil
	}
	if err := writeStage(db, prefix, stageWriting); err != nil {
		return err
	}
	rep.say("")
	rep.say("옮깁니다…")
	w := &writer{src: src, db: db, prefix: prefix, plan: p, report: rep, people: make(map[string]uint32), workers: workers}
	if err := w.run(); err != nil {
		return err
	}
	if err := p.verify(db, prefix); err != nil {
		return err
	}
	if err := writeStage(db, prefix, stageFiles); err != nil {
		return err
	}
	// 큰 사이트의 글 번호표는 수백 MB다. 메모리를 많이 쓰는 사진 처리에 앞서 비운다.
	w, p = nil, nil
	debug.FreeOSMemory()
	if err := photos.run(workers); err != nil {
		return err
	}
	return finish(db, prefix, rep)
}

func readStage(db *sql.DB, prefix string) (string, error) {
	var stage string
	err := db.QueryRow("SELECT setting_value FROM "+prefix+"site_setting WHERE setting_key = ?", settingKey).Scan(&stage)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("NUBO 설치가 끝나지 않았습니다. goapi install을 먼저 실행하세요: %w", err)
	}
	return stage, nil
}

func writeStage(db *sql.DB, prefix, stage string) error {
	_, err := db.Exec("INSERT INTO "+prefix+"site_setting (setting_key, setting_value, updated) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE setting_value = VALUES(setting_value), updated = VALUES(updated)",
		settingKey, stage, time.Now().UnixMilli())
	return err
}

// checkEmpty는 이미 쓰고 있는 사이트에 섞이지 않게 막는다.
func checkEmpty(db *sql.DB, prefix string) error {
	for _, table := range []string{"post", "comment", "chat", "imported_member", "imported_post"} {
		var used bool
		if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM " + prefix + table + ")").Scan(&used); err != nil {
			return fmt.Errorf("NUBO 설치가 최신이 아닙니다. goapi install을 먼저 실행하세요: %w", err)
		}
		if used {
			return fmt.Errorf("이 NUBO에는 이미 내용이 있습니다(%s). 새로 설치한 빈 NUBO로만 옮길 수 있습니다", table)
		}
	}
	var others int
	if err := db.QueryRow("SELECT COUNT(*) FROM "+prefix+"user WHERE uid <> ?", adminUid).Scan(&others); err != nil {
		return err
	}
	if others > 0 {
		return fmt.Errorf("관리자 말고 다른 회원이 이미 있습니다. 새로 설치한 빈 NUBO로만 옮길 수 있습니다")
	}
	return nil
}

func (p *plan) describe(src *source) {
	rep := p.report
	left := 0
	for _, m := range p.members {
		if m.left {
			left++
		}
	}
	rep.say("")
	rep.say("사이트: %s", p.title)
	rep.say("  회원 %s명 (탈퇴했거나 지워진 회원 %s명 포함)", comma(len(p.members)), comma(left))
	rep.say("  게시판 %s개, 글 %s개, 댓글 %s개", comma(len(p.boards)), comma(p.posts), comma(p.comments))
	rep.say("  첨부 파일 %s개, 추천 %s개, 쪽지 %s개", comma(src.count("board_file", "bf_file <> ''")), comma(src.count("board_good", "bg_flag = 'good'")), comma(src.count("memo", "")))
	rep.say("")
	rep.say("NUBO에 맞게 바뀌는 것")
	if p.replies-p.answers > 0 {
		rep.say("  · 답변글 %s개는 따로 된 글이 되고 맨 위에 원글 링크가 붙습니다.", comma(p.replies-p.answers))
	}
	if p.answers > 0 {
		rep.say("  · 비밀 답변글 %s개는 원글의 댓글이 됩니다. 질문한 회원이 계속 읽을 수 있습니다.", comma(p.answers))
	}
	if p.secretComment > 0 {
		rep.say("  · 비밀 댓글 %s개는 그대로 글쓴이, 댓글쓴이, 관리자만 읽습니다.", comma(p.secretComment))
	}
	if p.guestPosts > 0 {
		rep.say("  · 비회원 글 %s개는 '손님' 회원의 글이 되고 본문에 이름이 남습니다. 비회원 비밀글은 관리자만 볼 수 있습니다.", comma(p.guestPosts))
	}
	rep.say("  · 회원은 메일 주소나 예전 아이디로, 쓰던 비밀번호 그대로 로그인합니다.")
	rep.say("  · 최고관리자(%s)의 글은 NUBO 관리자의 글이 됩니다. 관리자 비밀번호는 NUBO를 설치할 때 정한 것을 씁니다.", p.admin)
	rep.say("")
	rep.say("옮기지 않는 것")
	rep.say("  · 회원의 실명, 전화번호, 주소, 생일, IP 주소와 포인트 내역(잔액은 옮깁니다)")
	for _, item := range []struct {
		name, table, where string
	}{
		{"스크랩", "scrap", ""}, {"비추천", "board_good", "bg_flag = 'nogood'"}, {"1:1 문의", "qa_content", ""},
		{"내용 관리 페이지", "content", ""}, {"자주 하는 질문", "faq", ""}, {"투표", "poll", ""},
		{"소셜 로그인 연결", "member_social_profiles", ""}, {"영카트 상품", "shop_item", ""}, {"영카트 주문", "shop_order", ""},
	} {
		if count := src.count(item.table, item.where); count > 0 {
			rep.say("  · %s %s개", item.name, comma(count))
		}
	}
	rep.say("  · 스킨, 플러그인, 여분 필드(wr_1~wr_10)")
	if p.orphans > 0 {
		rep.warn("원글이 없는 댓글 %s개는 옮기지 않습니다.", comma(p.orphans))
	}
	for _, b := range p.boards {
		if b.locked != "" {
			rep.warn("게시판 %s은 %s입니다. NUBO에 없는 제한이라 최고 레벨만 보도록 잠가서 옮깁니다.", b.id, b.locked)
		}
	}
}

// verify는 저장된 수가 계획과 같은지 다시 센다.
func (p *plan) verify(db *sql.DB, prefix string) error {
	for _, item := range []struct {
		name, table string
		want        int
	}{{"글", "post", p.posts}, {"댓글", "comment", p.comments}} {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + prefix + item.table).Scan(&count); err != nil {
			return err
		}
		if count != item.want {
			p.report.warn("%s이 %s개여야 하는데 %s개입니다. 옮기는 동안 그누보드에서 글을 쓰거나 지웠다면 그 차이일 수 있습니다.", item.name, comma(item.want), comma(count))
		}
	}
	return nil
}

func finish(db *sql.DB, prefix string, rep *report) error {
	if _, err := db.Exec("DROP TABLE IF EXISTS " + prefix + "import_file"); err != nil {
		return err
	}
	if err := writeStage(db, prefix, stageDone); err != nil {
		return err
	}
	rep.say("")
	rep.say("✅ 그누보드5를 옮겼습니다. (베타)")
	if count := rep.attachments.Load() + rep.inlineImages.Load(); count > 0 {
		rep.say("  첨부 %s개, 본문 파일 %s개", comma(int(rep.attachments.Load())), comma(int(rep.inlineImages.Load())))
	}
	if count := rep.promoted.Load(); count > 0 {
		rep.say("  갤러리 본문에만 있던 사진 %s장을 첨부 사진으로 바꿨습니다.", comma(int(count)))
	}
	if count := rep.missingFiles.Load(); count > 0 {
		rep.say("  그누보드에 없어서 옮기지 못한 파일 %s개", comma(int(count)))
	}
	if rep.warnings > 0 {
		rep.say("  주의할 점 %s건을 기록 파일에 남겼습니다.", comma(rep.warnings))
	}
	rep.say("")
	rep.say("이제 GOAPI와 웹 서버를 켜고(켜져 있었다면 다시 시작하고) 글, 사진, 로그인을 확인해 주세요.")
	rep.say("이상한 점이 있으면 %s 으로 알려 주세요.", contact)
	return nil
}
