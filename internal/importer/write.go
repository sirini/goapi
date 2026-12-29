package importer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// AdminUid는 새로 설치할 때 만든 관리자다. 예전 최고관리자의 글은 이 회원의 글이 된다.
const AdminUid uint32 = 1

// Writer는 새 사이트에 저장하는 일을 돕는다. 옮기는 프로그램마다 자기 작성기에 넣어 쓴다.
type Writer struct {
	DB       *sql.DB
	Prefix   string
	DataDir  string
	Report   *Report
	Workers  int
	Written  atomic.Int64
	nextFile atomic.Uint32
}

// Q는 {p}를 표 접두사로 바꾼다.
func (w *Writer) Q(query string) string { return strings.ReplaceAll(query, "{p}", w.Prefix) }

// Bulk은 여러 줄을 한 번에 저장한다.
type Bulk struct {
	head  string
	width int
	args  []any
	size  int
}

// Bulk는 한 표에 저장할 묶음을 만든다.
func (w *Writer) Bulk(verb, table string, columns ...string) *Bulk {
	return &Bulk{head: verb + " INTO `" + w.Prefix + table + "` (`" + strings.Join(columns, "`, `") + "`) VALUES ", width: len(columns)}
}

// Add는 한 줄을 더한다.
func (b *Bulk) Add(values ...any) {
	b.args = append(b.args, values...)
	for _, value := range values {
		if text, ok := value.(string); ok {
			b.size += len(text)
		}
	}
}

// Rows는 아직 저장하지 않은 줄 수다.
func (b *Bulk) Rows() int { return len(b.args) / b.width }

type executor interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// Save는 모은 줄을 저장하고 비운다.
func (b *Bulk) Save(db executor) error {
	// 한 번에 보내는 양을 서버 한도(보통 16MB 이상)보다 훨씬 작게 나눈다.
	per := max(1, min(500, b.Rows()))
	if b.Rows() > 0 && b.size > 4<<20 {
		per = max(1, per*(4<<20)/b.size)
	}
	mark := "(" + strings.TrimSuffix(strings.Repeat("?,", b.width), ",") + ")"
	for args := range slices.Chunk(b.args, per*b.width) {
		query := b.head + strings.TrimSuffix(strings.Repeat(mark+",", len(args)/b.width), ",")
		if _, err := db.Exec(query, args...); err != nil {
			return err
		}
	}
	b.args, b.size = b.args[:0], 0
	return nil
}

// SaveAll은 여러 묶음을 차례로 저장한다.
func SaveAll(tx executor, list ...*Bulk) error {
	for _, b := range list {
		if err := b.Save(tx); err != nil {
			return err
		}
	}
	return nil
}

// InTx는 한 번에 저장하거나 모두 되돌린다.
func (w *Writer) InTx(work func(*sql.Tx) error) error {
	tx, err := w.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Milli는 초를 NUBO가 쓰는 밀리초로 바꾼다.
func Milli(second int64) int64 { return second * 1000 }

// Parallel은 한 곳에서 차례로 읽고 여러 곳에서 나눠 저장한다. 하나라도 실패하면 모두 멈춘다.
func (w *Writer) Parallel(read func(ctx context.Context, send func(func() error) error) error) error {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	jobs := make(chan func() error, w.Workers)
	var wg sync.WaitGroup
	for range w.Workers {
		wg.Go(func() {
			for job := range jobs {
				if ctx.Err() != nil {
					continue
				}
				if err := job(); err != nil {
					cancel(err)
				}
			}
		})
	}
	err := read(ctx, func(job func() error) error {
		select {
		case jobs <- job:
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	})
	close(jobs)
	wg.Wait()
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}

// InList는 IN (...)에 넣을 물음표와 값이다.
func InList[T any](list []T, value func(T) any) (string, []any) {
	args := make([]any, len(list))
	for i, item := range list {
		args[i] = value(item)
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(list)), ","), args
}

func hashName(text string) string {
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:8])
}
