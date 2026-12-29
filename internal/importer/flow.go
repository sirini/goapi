package importer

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
	stageWriting = "writing"
	stageFiles   = "files"
	stageDone    = "done"

	// Contact는 문제를 알릴 곳이다.
	Contact = "admin@nubohub.org"
)

// Product는 어떤 프로그램에서 옮기는지다.
type Product struct {
	Name    string // 화면에 쓰는 이름. 조사가 붙으므로 Object에 목적격도 적는다.
	Object  string
	Command string
	Setting string // 어디까지 끝났는지 적어 두는 사이트 설정
}

// Site는 살펴본 예전 사이트다.
type Site interface {
	Describe()
	Write(w *Writer) error
	Counts() (posts, comments int)
}

// Arguments는 명령에 적은 값이다.
type Arguments struct {
	Path       string
	Check, Yes bool
	Workers    int
}

// ParseArguments는 폴더를 옵션 앞에 써도 뒤에 써도 되게 읽는다. 도움말만 보았으면 ok가 거짓이다.
func ParseArguments(flags *flag.FlagSet, args []string, usage string) (a Arguments, ok bool, err error) {
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), usage+"\n")
		flags.PrintDefaults()
	}
	flags.BoolVar(&a.Check, "check", false, "저장하지 않고 확인만 합니다")
	flags.BoolVar(&a.Yes, "yes", false, "묻지 않고 바로 옮깁니다")
	flags.IntVar(&a.Workers, "workers", max(2, min(8, runtime.NumCPU()/2)), "동시에 처리할 개수")
	for len(args) > 0 {
		if err := flags.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return a, false, nil
			}
			return a, false, err
		}
		if args = flags.Args(); len(args) == 0 {
			break
		}
		if a.Path != "" {
			return a, false, fmt.Errorf("알 수 없는 값입니다: %s", args[0])
		}
		a.Path, args = args[0], args[1:]
	}
	if a.Workers < 1 || a.Workers > 64 {
		return a, false, fmt.Errorf("--workers는 1부터 64까지 쓸 수 있습니다")
	}
	return a, true, nil
}

// ErrReported는 이미 화면에 알린 실패다.
var ErrReported = errors.New("import failed")

// RunCommand는 기록 파일을 만들고 원본을 열어 옮긴다.
func RunCommand(product Product, a Arguments, prefix string, openSource func() (*Source, error), openTarget func() (*sql.DB, error), look func(*Source, *Report) (Site, error)) error {
	logName := product.Command + "-" + time.Now().Format("20060102-150405") + ".log"
	logFile, err := os.OpenFile(logName, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("기록 파일을 만들 수 없습니다: %w", err)
	}
	defer logFile.Close()
	rep := &Report{Log: logFile, Screen: os.Stdout}

	src, err := openSource()
	if err != nil {
		return err
	}
	defer src.DB.Close()

	var db *sql.DB
	if !a.Check {
		if db, err = openTarget(); err != nil {
			return err
		}
		defer db.Close()
	}
	confirm := func() bool { return a.Yes || ask(os.Stdin, os.Stdout) }
	if err := Import(product, src, db, prefix, rep, a.Workers, confirm, look); err != nil {
		rep.Say("❌ %v", err)
		rep.Say("")
		rep.Say("해결되지 않으면 기록 파일(%s)과 함께 %s 으로 알려 주세요.", logName, Contact)
		rep.Say("기록 파일에는 회원 아이디와 파일 이름이 들어 있으니, 보내기 전에 확인하고 필요하면 지워 주세요.")
		return ErrReported
	}
	rep.Say("기록: %s", logName)
	return nil
}

func ask(in io.Reader, out io.Writer) bool {
	fmt.Fprint(out, "\n이 내용으로 옮길까요? (y/N) ")
	answer, _ := bufio.NewReader(in).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

// Import는 원본을 확인하고, db가 있으면 옮긴다. 파일을 옮기다 멈춘 적이 있으면 그 일부터 이어서 한다.
func Import(product Product, src *Source, db *sql.DB, prefix string, rep *Report, workers int, confirm func() bool, look func(*Source, *Report) (Site, error)) error {
	photos := &photoWorker{db: db, prefix: prefix, dataDir: src.DataDir, report: rep}
	if db != nil {
		stage, err := product.readStage(db, prefix)
		if err != nil {
			return err
		}
		switch stage {
		case stageDone:
			return fmt.Errorf("이 NUBO에는 이미 %s 옮겼습니다. 다시 옮기려면 빈 DB를 새로 만들어 goapi install부터 하세요", product.Object)
		case stageWriting:
			return fmt.Errorf("지난번에 글을 저장하다 멈췄습니다. 반쯤 저장된 내용이 남지 않도록 빈 DB를 새로 만들어 goapi install부터 다시 하세요")
		case stageFiles:
			rep.Say("글은 모두 옮겼습니다. 남은 파일부터 이어서 옮깁니다.")
			if err := photos.run(workers); err != nil {
				return err
			}
			return product.finish(db, prefix, rep)
		}
		if err := checkEmpty(db, prefix); err != nil {
			return err
		}
	}

	rep.Say("%s 살펴봅니다…", product.Object)
	site, err := look(src, rep)
	if err != nil {
		return err
	}
	site.Describe()
	if db == nil {
		rep.Say("")
		rep.Say("확인만 했습니다. 아무것도 저장하지 않았습니다.")
		return nil
	}
	if !confirm() {
		rep.Say("옮기지 않았습니다.")
		return nil
	}
	if err := product.writeStage(db, prefix, stageWriting); err != nil {
		return err
	}
	rep.Say("")
	rep.Say("옮깁니다…")
	if err := site.Write(&Writer{DB: db, Prefix: prefix, DataDir: src.DataDir, Report: rep, Workers: workers}); err != nil {
		return err
	}
	posts, comments := site.Counts()
	if err := verify(db, prefix, rep, posts, comments); err != nil {
		return err
	}
	if err := product.writeStage(db, prefix, stageFiles); err != nil {
		return err
	}
	// 큰 사이트의 글 번호표는 수백 MB다. 메모리를 많이 쓰는 사진 처리에 앞서 비운다.
	site = nil
	debug.FreeOSMemory()
	if err := photos.run(workers); err != nil {
		return err
	}
	return product.finish(db, prefix, rep)
}

// Step은 저장하는 순서의 한 칸이다.
type Step struct {
	Name string
	Work func() error
}

// RunSteps는 차례로 저장하고 걸린 시간을 알린다.
func (w *Writer) RunSteps(steps []Step) error {
	for _, step := range steps {
		started := time.Now()
		w.Written.Store(0)
		if err := step.Work(); err != nil {
			return fmt.Errorf("%s 저장: %w", step.Name, err)
		}
		if count := w.Written.Load(); count > 0 {
			w.Report.Say("  %s %s개 (%s)", step.Name, Comma(int(count)), time.Since(started).Round(100*time.Millisecond))
		}
	}
	return nil
}

func (p Product) readStage(db *sql.DB, prefix string) (string, error) {
	var stage string
	err := db.QueryRow("SELECT setting_value FROM "+prefix+"site_setting WHERE setting_key = ?", p.Setting).Scan(&stage)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("NUBO 설치가 끝나지 않았습니다. goapi install을 먼저 실행하세요: %w", err)
	}
	return stage, nil
}

func (p Product) writeStage(db *sql.DB, prefix, stage string) error {
	_, err := db.Exec("INSERT INTO "+prefix+"site_setting (setting_key, setting_value, updated) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE setting_value = VALUES(setting_value), updated = VALUES(updated)",
		p.Setting, stage, time.Now().UnixMilli())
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
	if err := db.QueryRow("SELECT COUNT(*) FROM "+prefix+"user WHERE uid <> ?", AdminUid).Scan(&others); err != nil {
		return err
	}
	if others > 0 {
		return fmt.Errorf("관리자 말고 다른 회원이 이미 있습니다. 새로 설치한 빈 NUBO로만 옮길 수 있습니다")
	}
	return nil
}

// verify는 저장된 수가 계획과 같은지 다시 센다.
func verify(db *sql.DB, prefix string, rep *Report, posts, comments int) error {
	for _, item := range []struct {
		name, table string
		want        int
	}{{"글", "post", posts}, {"댓글", "comment", comments}} {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + prefix + item.table).Scan(&count); err != nil {
			return err
		}
		if count != item.want {
			rep.Warn("%s이 %s개여야 하는데 %s개입니다. 옮기는 동안 예전 사이트에서 글을 쓰거나 지웠다면 그 차이일 수 있습니다.", item.name, Comma(item.want), Comma(count))
		}
	}
	return nil
}

func (p Product) finish(db *sql.DB, prefix string, rep *Report) error {
	if _, err := db.Exec("DROP TABLE IF EXISTS " + prefix + "import_file"); err != nil {
		return err
	}
	if err := p.writeStage(db, prefix, stageDone); err != nil {
		return err
	}
	rep.Say("")
	rep.Say("✅ %s 옮겼습니다. (베타)", p.Object)
	if count := rep.Attachments.Load() + rep.InlineImages.Load(); count > 0 {
		rep.Say("  첨부 %s개, 본문 파일 %s개", Comma(int(rep.Attachments.Load())), Comma(int(rep.InlineImages.Load())))
	}
	if count := rep.Promoted.Load(); count > 0 {
		rep.Say("  갤러리 본문에만 있던 사진 %s장을 첨부 사진으로 바꿨습니다.", Comma(int(count)))
	}
	if count := rep.MissingFiles.Load(); count > 0 {
		rep.Say("  예전 사이트에 없어서 옮기지 못한 파일 %s개", Comma(int(count)))
	}
	if rep.warnings > 0 {
		rep.Say("  주의할 점 %s건을 기록 파일에 남겼습니다.", Comma(rep.warnings))
	}
	rep.Say("")
	rep.Say("이제 GOAPI와 웹 서버를 켜고(켜져 있었다면 다시 시작하고) 글, 사진, 로그인을 확인해 주세요.")
	rep.Say("이상한 점이 있으면 %s 으로 알려 주세요.", Contact)
	return nil
}
