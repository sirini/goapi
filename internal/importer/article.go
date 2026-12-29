package importer

import (
	"html"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// Attachment는 글에 붙은 파일 하나다.
type Attachment struct {
	Source  string // 원본 폴더 아래의 경로
	Name    string
	Caption string
	Note    string // 파일이 없을 때 기록에 덧붙일 말
}

// Article은 본문과 첨부를 함께 바꿀 글 하나다.
type Article struct {
	Base    FileJob // Board, User, Post, Second만 쓴다
	Where   string  // 기록에 적을 위치
	Files   []Attachment
	Links   []string // 본문 끝에 붙일 주소
	Inline  bool     // 첨부를 둘 곳이 없는 댓글이므로 본문 끝에 붙인다
	Gallery bool     // 사진 게시판이므로 사진은 첨부로 둔다
	// Shared이면 본문에 넣은 사진이 첨부 목록에도 있다. 한 번만 옮긴다.
	Shared bool
	// Asset은 본문의 주소에서 원본 폴더 아래의 경로를 꺼낸다. 우리 파일이 아니면 빈 값이다.
	Asset func(address string) string
}

// SavedFile은 새 글에 첨부로 보이는 파일이다.
type SavedFile struct {
	Job           FileJob
	Name, Caption string
}

// Converted는 바뀐 글이다.
type Converted struct {
	Content string
	Files   []SavedFile // 첨부로 보이는 파일
	Jobs    []FileJob   // 복사할 모든 파일
}

// Exists는 원본 폴더에 파일이 있는지 확인한다.
func (w *Writer) Exists(relative string) bool {
	info, err := os.Stat(filepath.Join(w.DataDir, filepath.FromSlash(relative)))
	return err == nil && info.Mode().IsRegular()
}

// ConvertArticle은 본문과 첨부를 함께 바꾼다. convert는 저장된 본문을 HTML로 만들며, token으로 몇 번째 첨부 사진의 새 주소를 얻는다.
func (w *Writer) ConvertArticle(a Article, convert func(b *Body, token func(number int) string) string) Converted {
	result := Converted{}
	files := make([]*SavedFile, len(a.Files))
	listed := make(map[string]int)
	hasPhoto := false
	for i, file := range a.Files {
		if file.Source == "" {
			continue
		}
		if !w.Exists(file.Source) {
			w.Report.MissingFiles.Add(1)
			w.Report.Warn("첨부 파일이 없습니다: %s의 %s.%s", a.Where, file.Name, file.Note)
			continue
		}
		name := strings.TrimSpace(html.UnescapeString(file.Name))
		if name == "" {
			name = path.Base(file.Source)
		} else if path.Ext(name) == "" {
			name += path.Ext(file.Source)
		}
		job := a.Base
		job.Kind, job.Source, job.Name = FileAttach, file.Source, name
		if utils.IsImage(file.Source) && !utils.IsImage(name) {
			job.Name = file.Source
		}
		hasPhoto = hasPhoto || utils.IsImage(job.Name)
		files[i] = &SavedFile{Job: job, Name: utils.CutString(name, 100), Caption: utils.CutString(utils.PlainText(file.Caption), 500)}
		listed[file.Source] = i
	}

	// 사진을 첨부하지 않고 본문에만 넣은 갤러리 글은 그 사진을 첨부로 바꿔야 목록에 사진이 나온다.
	promote := !a.Inline && a.Gallery && !hasPhoto
	inside := make(map[string]FileJob)
	attached := make(map[string]bool) // 이미 첨부로 보이므로 본문에서 뺄 사진
	order := make([]string, 0)
	body := &Body{
		Asset: func(address string, image bool) (string, bool) {
			source := a.Asset(address)
			if source == "" {
				return "", false
			}
			if !w.Exists(source) {
				w.Report.MissingFiles.Add(1)
				w.Report.Warn("본문에 넣은 파일이 없습니다: %s의 %s", a.Where, source)
				return "", false
			}
			job := a.Base
			job.Kind, job.Source, job.Name = FileLink, source, path.Base(source)
			if image && utils.IsImage(job.Name) {
				job.Kind = FileInline
			}
			target := job.Target()
			if at, found := listed[source]; found && a.Shared && files[at] != nil {
				if job.Kind == FileLink {
					// 첨부 목록에도 있는 파일이면 그것을 가리킨다. 댓글의 첨부는 본문 끝에 붙으므로 따로 둔다.
					if !a.Inline {
						return files[at].Job.Target(), true
					}
					files[at] = nil
				} else if a.Gallery && !a.Inline {
					attached[target] = true
					return target, true
				} else {
					files[at] = nil
				}
			}
			if _, found := inside[target]; !found {
				inside[target] = job
				order = append(order, target)
			}
			return target, true
		},
		TakeImage: func(address string) bool {
			if attached[address] {
				return true
			}
			job, found := inside[address]
			if !found || !promote || job.Kind != FileInline {
				return false
			}
			delete(inside, address)
			order = slices.DeleteFunc(order, func(target string) bool { return target == address })
			attached[address] = true
			job.Kind = FileAttach
			files = append(files, &SavedFile{Job: job, Name: utils.CutString(job.Name, 100)})
			w.Report.Promoted.Add(1)
			return true
		},
	}
	token := func(number int) string {
		if number >= len(a.Files) || files[number] == nil || !utils.IsImage(files[number].Job.Name) {
			return ""
		}
		job := files[number].Job
		job.Kind = FileInline
		files[number] = nil
		inside[job.Target()] = job
		order = append(order, job.Target())
		return job.Target()
	}
	result.Content = convert(body, token)

	for _, address := range a.Links {
		if link := SiteLink(address); link != "" {
			escaped := utils.Escape(link)
			result.Content += `<p>링크: <a href="` + escaped + `" target="_blank">` + escaped + `</a></p>`
		}
	}
	for _, file := range files {
		if file == nil {
			continue
		}
		if a.Inline {
			file.Job.Kind = FileLink
			label := utils.Escape(file.Name)
			if utils.IsImage(file.Job.Name) {
				file.Job.Kind = FileInline
				result.Content += `<p><img src="` + file.Job.Target() + `" alt="` + label + `"></p>`
			} else {
				result.Content += `<p>첨부: <a href="` + file.Job.Target() + `" target="_blank">` + label + `</a></p>`
			}
		} else {
			file.Job.File = w.nextFile.Add(1)
			result.Files = append(result.Files, *file)
		}
		result.Jobs = append(result.Jobs, file.Job)
	}
	for _, target := range order {
		if job, found := inside[target]; found {
			result.Jobs = append(result.Jobs, job)
			w.Report.InlineImages.Add(1)
			delete(inside, target)
		}
	}
	return result
}

// PostBulks는 글 한 묶음을 저장할 때 함께 채우는 표들이다.
type PostBulks struct{ Posts, Links, Files, Captions, Jobs *Bulk }

// PostBulks를 새로 만든다.
func (w *Writer) PostBulks() PostBulks {
	return PostBulks{
		Posts:    w.Bulk("INSERT", "post", "uid", "board_uid", "user_uid", "category_uid", "title", "content", "submitted", "modified", "hit", "status"),
		Links:    w.Bulk("INSERT IGNORE", "imported_post", "board", "old_id", "post_uid", "slug_key"),
		Files:    w.Bulk("INSERT", "file", "uid", "board_uid", "post_uid", "name", "path", "timestamp"),
		Captions: w.Bulk("INSERT", "image_description", "file_uid", "post_uid", "description", "written"),
		Jobs:     w.Bulk("INSERT IGNORE", "import_file", FilesColumns...),
	}
}

// AddFiles는 바뀐 글의 첨부와 복사할 파일을 더한다.
func (w *Writer) AddFiles(b PostBulks, saved Converted) {
	for _, file := range saved.Files {
		job := file.Job
		b.Files.Add(job.File, job.Board, job.Post, file.Name, job.Target(), Milli(job.Second))
		if file.Caption != "" {
			b.Captions.Add(job.File, job.Post, file.Caption, 1)
		}
		w.Report.Attachments.Add(1)
	}
	for _, job := range saved.Jobs {
		w.Queue(b.Jobs, job)
	}
}

// CommentBulk는 댓글을 저장할 묶음이다.
func (w *Writer) CommentBulk() *Bulk {
	return w.Bulk("INSERT", "comment", "uid", "reply_uid", "parent_uid", "depth", "board_uid", "post_uid", "user_uid", "content", "submitted", "modified", "status")
}

// CommentStatus는 댓글의 상태다. 비밀글에 달린 댓글은 글과 함께 이미 가려져 있다.
func CommentStatus(secret, secretPost bool) models.Status {
	if secret && !secretPost {
		return models.CONTENT_SECRET
	}
	return models.CONTENT_NORMAL
}
