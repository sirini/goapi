package gnuboard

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
	fileAttach  = 1 // 첨부. 사진이면 작은 사진과 촬영 정보도 만든다.
	fileInline  = 2 // 본문 사진. NUBO 편집기처럼 webp로 줄인다.
	fileLink    = 3 // 본문에서 링크한 파일
	fileProfile = 4 // 회원 사진

	// 본문 사진은 편집기 설정이 이보다 작아도 이 너비까지는 지킨다. 그누보드에서 보던 것보다 작아지지 않게 한다.
	inlineWidth = 1200
)

// 옮기는 동안만 쓰는 할 일 목록. 사진 처리는 오래 걸리므로 중단해도 남은 것부터 이어서 한다.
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

var filesColumns = []string{"target", "source", "kind", "board_uid", "user_uid", "post_uid", "file_uid", "timestamp"}

type fileJob struct {
	kind                    int
	source                  string // data 폴더 아래의 경로
	name                    string // 확장자를 정하는 이름
	board, user, post, file uint32
	second                  int64
	saved                   string // 할 일 목록에서 다시 읽은 새 주소
}

// target은 새 주소다. 같은 파일은 언제나 같은 주소가 되므로 이어서 할 때도 겹치지 않는다.
func (j fileJob) target() string {
	if j.saved != "" {
		return j.saved
	}
	category, ext := models.UPLOAD_ATTACH, utils.StoredExtension(j.name)
	key := j.source
	switch j.kind {
	case fileInline:
		category = models.UPLOAD_IMAGE
		if ext != ".gif" {
			ext = ".webp"
		}
	case fileProfile:
		category, ext = models.UPLOAD_PROFILE, ".webp"
	case fileAttach:
		// 같은 파일을 여러 글에 첨부했더라도 글을 지울 때 함께 지워지지 않게 따로 둔다.
		key = fmt.Sprintf("%s|%d", j.source, j.post)
	}
	day := time.Unix(j.second, 0).In(seoul).Format("2006/01/02")
	return "/upload/" + string(category) + "/" + day + "/" + hashName(key) + ext
}

func (w *writer) queue(list *bulk, job fileJob) {
	list.add(job.target(), job.source, job.kind, job.board, job.user, job.post, job.file, milli(job.second))
}

type photoWorker struct {
	db      *sql.DB
	prefix  string
	dataDir string
	report  *report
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
	w.report.say("파일 %s개를 옮깁니다. 멈춰도 같은 명령을 다시 실행하면 이어서 합니다.", comma(total))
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
		channel := make(chan fileJob)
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
			w.report.say("  %s / %s개 (남은 시간 약 %s)", comma(done), comma(total), left.Round(time.Second))
		}
	}
	w.report.say("  파일 %s개 (%s)", comma(int(finished.Load())), time.Since(started).Round(100*time.Millisecond))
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

func (w *photoWorker) next(after string) ([]fileJob, error) {
	rows, err := w.db.Query(w.q(`SELECT target, source, kind, board_uid, user_uid, post_uid, file_uid, timestamp FROM {p}import_file
		WHERE done = 0 AND target > ? ORDER BY target LIMIT 200`), after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := make([]fileJob, 0, 200)
	for rows.Next() {
		var job fileJob
		var stamp int64
		if err := rows.Scan(&job.saved, &job.source, &job.kind, &job.board, &job.user, &job.post, &job.file, &stamp); err != nil {
			return nil, err
		}
		job.second = stamp / 1000
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (w *photoWorker) move(job fileJob) error {
	source := filepath.Join(w.dataDir, filepath.FromSlash(job.source))
	target, err := utils.UploadFilePath(job.saved)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), os.ModePerm); err != nil {
		return err
	}
	var thumb models.BoardThumbnail
	var exif models.BoardExif
	switch job.kind {
	case fileInline, fileProfile:
		width := configs.SIZE_PROFILE.Number()
		if job.kind == fileInline {
			width = max(inlineWidth, configs.SIZE_CONTENT_INSERT.Number())
		}
		// 움직이는 사진은 그대로 두고, 읽지 못하는 사진은 원본을 복사한다.
		if path.Ext(job.saved) == ".gif" || utils.ResizeImage(source, target, width) != nil {
			err = copyFile(source, target)
		}
	default:
		err = copyFile(source, target)
		if err == nil && job.kind == fileAttach && utils.IsImage(job.saved) {
			var broken error
			if thumb, broken = utils.SaveThumbnailImage(target); broken != nil {
				w.report.brokenPhotos.Add(1)
				w.report.warn("작은 사진을 만들지 못했습니다: %s (%v)", job.source, broken)
				thumb = models.BoardThumbnail{}
			} else {
				exif = utils.ExtractExif(target)
			}
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		// 옮기는 사이에 사라진 파일
		w.report.missingFiles.Add(1)
		w.report.warn("파일이 없어졌습니다: %s", job.source)
		err = nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", job.source, err)
	}
	return w.finish(job, thumb, exif)
}

func (w *photoWorker) finish(job fileJob, thumb models.BoardThumbnail, exif models.BoardExif) error {
	tx, err := w.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	switch job.kind {
	case fileInline:
		_, err = tx.Exec(w.q("INSERT INTO {p}image (board_uid, user_uid, path, timestamp) VALUES (?, ?, ?, ?)"), job.board, job.user, job.saved, milli(job.second))
	case fileProfile:
		_, err = tx.Exec(w.q("UPDATE {p}user SET profile = ? WHERE uid = ?"), job.saved, job.user)
	case fileAttach:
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
		if _, err = tx.Exec(w.q("INSERT INTO {p}file_thumbnail (file_uid, post_uid, path, full_path) VALUES (?, ?, ?, ?)"), job.file, job.post, small, large); err != nil {
			return err
		}
		_, err = tx.Exec(w.q(`INSERT INTO {p}exif (file_uid, post_uid, make, model, aperture, iso, focal_length, exposure, width, height, date)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), job.file, job.post, utils.CutString(exif.Make, 20), utils.CutString(exif.Model, 20),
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
