package services

import (
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/templates"
	"github.com/sirini/goapi/pkg/utils"
)

// 한 게시판에서 한 시간에 보내는 메일 수. 글이 쏟아져도 메일 한도를 다 쓰지 않게 한다.
const managerMailPerHour = 20

// 게시판 관리자에게 새 글을 메일로 알린다.
type managerMail struct {
	repos   *repositories.Repository
	mailer  utils.Mailer
	consent *NuboConsentService
	limiter *utils.AttemptLimiter
	// 시험에서 메일이 나갈 때까지 기다릴 수 있게 한다.
	run func(func())
}

func newManagerMail(repos *repositories.Repository, mailer utils.Mailer, consent *NuboConsentService) *managerMail {
	return &managerMail{repos: repos, mailer: mailer, consent: consent,
		limiter: utils.NewAttemptLimiter(managerMailPerHour, time.Hour), run: func(send func()) { go send() }}
}

func (m *managerMail) OnPostCreated(param models.EditorWriteParam, postUid uint) {
	if m == nil {
		return
	}
	config := m.repos.Board.GetBoardConfig(param.BoardUid)
	if !config.Rule.MailNewPost || !m.mailer.Configured() {
		return
	}
	manager := m.repos.Auth.FindMyInfoByUid(config.Admin.Board)
	if manager.Uid < 1 || manager.Blocked || manager.Uid == param.UserUid {
		return
	}
	if !m.limiter.Reserve(strconv.FormatUint(uint64(param.BoardUid), 10), time.Now()) {
		log.Printf("mail: too many new posts on board %d, skipped post %d", param.BoardUid, postUid)
		return
	}
	address, _ := m.consent.CommentMail(manager.Uid, manager.Id)
	if address == "" {
		return
	}
	// 비밀글의 제목과 내용은 메일에 적지 않는다.
	highlight := "비밀글입니다. 내용은 사이트에서 볼 수 있습니다."
	if !param.IsSecret {
		highlight = utils.Unescape(param.Title)
		if excerpt := utils.CutString(utils.PlainText(param.Content), 200); excerpt != "" {
			highlight += " - " + excerpt
		}
	}
	board, writer := utils.Unescape(config.Name), utils.Unescape(m.repos.Auth.FindMyInfoByUid(param.UserUid).Name)
	html, text, err := templates.RenderTransactionalMail(templates.MailContent{
		SiteName:    configs.Env.Title,
		SiteURL:     siteURL(),
		Preheader:   fmt.Sprintf("%s님이 %s 게시판에 글을 올렸습니다.", writer, board),
		Label:       "New post",
		Heading:     "맡으신 게시판에 새 글이 올라왔습니다",
		Greeting:    fmt.Sprintf("안녕하세요, %s님.", utils.Unescape(manager.Name)),
		Body:        fmt.Sprintf("%s님이 %s 게시판에 글을 올렸습니다.", writer, board),
		Highlight:   highlight,
		ActionLabel: "글 보러 가기",
		ActionURL:   fmt.Sprintf("%s/board/%s/%d", siteURL(), config.Id, postUid),
		Notice:      "이 게시판의 관리자에게만 보내는 메일입니다. 게시판 설정에서 끌 수 있습니다.",
	})
	if err != nil {
		log.Printf("mail: failed to render new post notification %d: %v", postUid, err)
		return
	}
	m.run(func() {
		if _, err := m.mailer.Send(models.MailMessage{
			To: address, Subject: fmt.Sprintf("[%s] %s 게시판에 새 글이 올라왔습니다", configs.Env.Title, board), HTML: html, Text: text,
			IdempotencyKey: fmt.Sprintf("new-post-notification/%d", postUid),
			Tags:           map[string]string{"type": "new-post-notification"},
		}); err != nil {
			log.Printf("mail: new post notification %d delivery failed: %v", postUid, err)
		}
	})
}
