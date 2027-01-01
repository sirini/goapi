package importer

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	// 파일의 종류
	FileAttach  = 1 // 첨부. 사진이면 작은 사진과 촬영 정보도 만든다.
	FileInline  = 2 // 본문 사진. NUBO 편집기처럼 webp로 줄인다.
	FileLink    = 3 // 본문에서 링크한 파일
	FileProfile = 4 // 회원 사진
	FileCover   = 5 // 표지. 첨부 사진처럼 세 가지 크기를 만든다.

	// 본문 사진은 편집기 설정이 이보다 작아도 이 너비까지는 지킨다. 예전 사이트에서 보던 것보다 작아지지 않게 한다.
	inlineWidth = 1200
)

// filesTable은 옮기는 동안만 쓰는 할 일 목록. 사진 처리는 오래 걸리므로 중단해도 남은 것부터 이어서 한다.
const filesTable = "CREATE TABLE IF NOT EXISTS {p}import_file (" + `
	target VARCHAR(255) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
	source VARCHAR(700) NOT NULL,
	kind TINYINT UNSIGNED NOT NULL,
	board_uid INT UNSIGNED NOT NULL DEFAULT 0,
	user_uid INT UNSIGNED NOT NULL DEFAULT 0,
	post_uid INT UNSIGNED NOT NULL DEFAULT 0,
	file_uid INT UNSIGNED NOT NULL DEFAULT 0,
	timestamp BIGINT UNSIGNED NOT NULL DEFAULT 0,
	done TINYINT UNSIGNED NOT NULL DEFAULT 0,
	PRIMARY KEY (target),
	KEY idx_import_file_done (done, target)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`

// FilesColumns는 할 일 목록의 칸이다.
var FilesColumns = []string{"target", "source", "kind", "board_uid", "user_uid", "post_uid", "file_uid", "timestamp"}

// FileJob은 옮길 파일 하나다.
type FileJob struct {
	Kind                    int
	Source                  string // 원본 폴더 아래의 경로
	Name                    string // 확장자를 정하는 이름
	Board, User, Post, File uint32
	Second                  int64
	saved                   string // 할 일 목록에서 다시 읽은 새 주소
}

// Target은 새 주소다. 같은 파일은 언제나 같은 주소가 되므로 이어서 할 때도 겹치지 않는다.
func (j FileJob) Target() string {
	if j.saved != "" {
		return j.saved
	}
	category, ext := models.UPLOAD_ATTACH, utils.StoredExtension(j.Name)
	key := j.Source
	switch j.Kind {
	case FileInline:
		category = models.UPLOAD_IMAGE
		if ext != ".gif" {
			ext = ".webp"
		}
	case FileProfile:
		category, ext = models.UPLOAD_PROFILE, ".webp"
	case FileCover:
		// 본문에도 같은 사진이 있으면 화면이 이름의 앞 여덟 글자로 알아본다(웹의 app/utils/postMeta.ts).
		return "/upload/" + string(models.UPLOAD_THUMB) + "/" + j.day() + "/t" + hashName(key)[:8] + ".webp"
	case FileAttach:
		// 같은 파일을 여러 글에 첨부했더라도 글을 지울 때 함께 지워지지 않게 따로 둔다.
		key = fmt.Sprintf("%s|%d", j.Source, j.Post)
	}
	return "/upload/" + string(category) + "/" + j.day() + "/" + hashName(key) + ext
}

func (j FileJob) day() string { return time.Unix(j.Second, 0).In(Seoul).Format("2006/01/02") }

// Queue는 파일을 할 일 목록에 더한다.
func (w *Writer) Queue(list *Bulk, job FileJob) {
	list.Add(job.Target(), job.Source, job.Kind, job.Board, job.User, job.Post, job.File, Milli(job.Second))
}

type photoWorker struct {
	db      *sql.DB
	prefix  string
	dataDir string
	report  *Report
}

func (w *photoWorker) q(query string) string { return strings.ReplaceAll(query, "{p}", w.prefix) }

// run은 남은 파일을 모두 옮긴다.
func (w *photoWorker) run(workers int) error {
	var total int
	if err := w.db.QueryRow(w.q("SELECT COUNT(*) FROM {p}import_file WHERE done = 0")).Scan(&total); err != nil {
		return err
	}
	if total == 0 {
		return nil
	}
	workers = min(workers, photoWorkers(availableMemory()))
	w.report.Say("파일 %s개를 옮깁니다. 멈춰도 같은 명령을 다시 실행하면 이어서 합니다.", Comma(total))
	var finished atomic.Int64
	started, shown := time.Now(), time.Now()
	last := ""
	for {
		jobs, err := w.next(last)
		if err != nil {
			return err
		}
		if len(jobs) == 0 {
			break
		}
		last = jobs[len(jobs)-1].saved
		channel := make(chan FileJob)
		var wg sync.WaitGroup
		var failed atomic.Pointer[error]
		for range workers {
			wg.Go(func() {
				for job := range channel {
					if failed.Load() != nil {
						continue
					}
					if err := w.move(job); err != nil {
						failed.CompareAndSwap(nil, &err)
					}
					finished.Add(1)
				}
			})
		}
		for _, job := range jobs {
			channel <- job
		}
		close(channel)
		wg.Wait()
		if err := failed.Load(); err != nil {
			return *err
		}
		if time.Since(shown) > 10*time.Second {
			shown = time.Now()
			done := int(finished.Load())
			left := time.Duration(float64(time.Since(started)) / float64(done) * float64(total-done))
			w.report.Say("  %s / %s개 (남은 시간 약 %s)", Comma(done), Comma(total), left.Round(time.Second))
		}
	}
	w.report.Say("  파일 %s개 (%s)", Comma(int(finished.Load())), time.Since(started).Round(100*time.Millisecond))
	return nil
}

// photoMemory는 1,200만 화소 사진 한 장을 줄일 때 쓰는 메모리다.
const photoMemory = 256 << 20

// photoWorkers는 남은 메모리의 절반 안에서 한꺼번에 처리할 사진 수를 정한다. 0은 알 수 없다는 뜻이다.
func photoWorkers(available uint64) int {
	if available == 0 {
		return 2
	}
	return max(1, int(available/2/photoMemory))
}

func availableMemory() uint64 {
	info, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(info)) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "MemAvailable:" {
			kilobytes, _ := strconv.ParseUint(fields[1], 10, 64)
			return kilobytes << 10
		}
	}
	return 0
}

func (w *photoWorker) next(after string) ([]FileJob, error) {
	rows, err := w.db.Query(w.q(`SELECT target, source, kind, board_uid, user_uid, post_uid, file_uid, timestamp FROM {p}import_file
		WHERE done = 0 AND target > ? ORDER BY target LIMIT 200`), after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := make([]FileJob, 0, 200)
	for rows.Next() {
		var job FileJob
		var stamp int64
		if err := rows.Scan(&job.saved, &job.Source, &job.Kind, &job.Board, &job.User, &job.Post, &job.File, &stamp); err != nil {
			return nil, err
		}
		job.Second = stamp / 1000
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (w *photoWorker) move(job FileJob) error {
	source, missing := SourceFile(w.dataDir, job.Source)
	target, err := utils.UploadFilePath(job.saved)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), os.ModePerm); err != nil {
		return err
	}
	var thumb models.BoardThumbnail
	var exif models.BoardExif
	switch {
	case missing != nil:
		err = os.ErrNotExist
	case job.Kind == FileInline || job.Kind == FileProfile:
		width, resize := configs.SIZE_PROFILE.Number(), utils.ResizeImage
		if job.Kind == FileInline {
			width, resize = max(inlineWidth, configs.SIZE_CONTENT_INSERT.Number()), utils.ShrinkImage
		}
		// 움직이는 사진은 그대로 두고, 읽지 못하는 사진은 원본을 복사한다.
		if path.Ext(job.saved) == ".gif" || resize(source, target, width) != nil {
			err = copyFile(source, target)
		}
	case job.Kind == FileCover:
		if broken := utils.SaveThumbnails(source, target, filepath.Join(filepath.Dir(target), "f"+filepath.Base(target)[1:])); broken != nil {
			w.report.Warn("표지를 만들지 못했습니다: %s (%v)", job.Source, broken)
			if _, err := w.db.Exec(w.q("UPDATE {p}post_meta SET cover = '' WHERE cover = ?"), job.saved); err != nil {
				return err
			}
		}
	default:
		err = copyFile(source, target)
		if err == nil && job.Kind == FileAttach && utils.IsImage(job.saved) {
			var broken error
			if thumb, broken = utils.SaveThumbnailImage(target); broken != nil {
				w.report.BrokenPhotos.Add(1)
				w.report.Warn("작은 사진을 만들지 못했습니다: %s (%v)", job.Source, broken)
				thumb = models.BoardThumbnail{}
			} else {
				exif = utils.ExtractExif(target)
			}
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		// 옮기는 사이에 사라진 파일
		w.report.MissingFiles.Add(1)
		w.report.Warn("파일이 없어졌습니다: %s", job.Source)
		err = nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", job.Source, err)
	}
	return w.finish(job, thumb, exif)
}

func (w *photoWorker) finish(job FileJob, thumb models.BoardThumbnail, exif models.BoardExif) error {
	tx, err := w.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	switch job.Kind {
	case FileInline:
		_, err = tx.Exec(w.q("INSERT INTO {p}image (board_uid, user_uid, path, timestamp, name) VALUES (?, ?, ?, ?, ?)"), job.Board, job.User, job.saved, Milli(job.Second), inlineName(job.Name))
	case FileProfile:
		_, err = tx.Exec(w.q("UPDATE {p}user SET profile = ? WHERE uid = ?"), job.saved, job.User)
	case FileAttach:
		if thumb.Small == "" {
			break
		}
		var small, large string
		if small, err = utils.PublicUploadPath(thumb.Small); err != nil {
			return err
		}
		if large, err = utils.PublicUploadPath(thumb.Large); err != nil {
			return err
		}
		if _, err = tx.Exec(w.q("INSERT INTO {p}file_thumbnail (file_uid, post_uid, path, full_path) VALUES (?, ?, ?, ?)"), job.File, job.Post, small, large); err != nil {
			return err
		}
		_, err = tx.Exec(w.q(`INSERT INTO {p}exif (file_uid, post_uid, make, model, aperture, iso, focal_length, exposure, width, height, date)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), job.File, job.Post, utils.CutString(exif.Make, 20), utils.CutString(exif.Model, 20),
			exif.Aperture, exif.ISO, exif.FocalLength, exif.Exposure, exif.Width, exif.Height, exif.Date)
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(w.q("UPDATE {p}import_file SET done = 1 WHERE target = ?"), job.saved); err != nil {
		return err
	}
	return tx.Commit()
}

// SourceFile은 원본 폴더 안에 있는 파일의 실제 경로다. 폴더 밖을 가리키는 경로와 링크는 없는 파일로 본다.
// 원본 사이트가 전에 공격을 받았다면 서버의 다른 파일을 가리키는 링크가 남아 있을 수 있다.
func SourceFile(root, relative string) (string, error) {
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	name, err := filepath.EvalSymlinks(filepath.Join(base, filepath.FromSlash(relative)))
	if err != nil {
		return "", err
	}
	if inside, err := filepath.Rel(base, name); err != nil || !filepath.IsLocal(inside) {
		return "", os.ErrNotExist
	}
	if info, err := os.Stat(name); err != nil || !info.Mode().IsRegular() {
		return "", errors.Join(err, os.ErrNotExist)
	}
	return name, nil
}

func copyFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// 사진 보관함에서 찾을 때 쓰는 이름. 파일 이름이 너무 길면 앞부분만 남긴다.
func inlineName(name string) string {
	clean, _ := utils.CleanLine(utils.CutString(name, models.MaxPhotoText), models.MaxPhotoText)
	return clean
}
