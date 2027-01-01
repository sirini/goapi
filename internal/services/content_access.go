package services

import (
	"errors"
	"fmt"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

const (
	secretPostTitle   = "A Secret Post"
	secretPostContent = "Unauthorized access: secret post"

	// 최고 관리자는 게시판 레벨 설정과 무관하게 모든 게시판을 열람한다.
	superAdminUid   uint = 1
	superAdminLevel int  = 255

	// 공개 조회 API에서 한 번에 가져갈 수 있는 최대 항목 수
	maxPublicBunch uint = 100
	// 글 아래에 함께 보여 주는 앞뒤 글은 이보다 많이 주지 않는다.
	maxNearbyPosts uint = 21
)

var ErrLevel = errors.New("level restriction")

// 열람자 정보. 비로그인 방문자는 UserUid와 Level이 모두 0이다.
func contentViewer(repos *repositories.Repository, userUid uint) models.ContentViewer {
	viewer := models.ContentViewer{UserUid: userUid}
	switch {
	case userUid == superAdminUid:
		viewer.Level = superAdminLevel
	case userUid > 0:
		viewer.Level, _ = repos.User.GetUserLevelPoint(userUid)
		viewer.Level = min(viewer.Level, models.MaxLevel)
		viewer.Open = openBoards(repos, userUid)
	}
	return viewer
}

// 게시판에서 어떤 일을 할 수 있는지 확인하고 회원의 레벨과 포인트, 그 일에 드는 포인트를 준다. 포인트가 모자란지는 부르는 쪽에서 본다.
func checkBoardAction(repos *repositories.Repository, boardUid uint, userUid uint, action models.BoardAction) (level int, point int, cost int, err error) {
	level, point = repos.User.GetUserLevelPoint(userUid)
	need, cost := repos.BoardView.GetNeededLevelPoint(boardUid, action)
	return level, point, cost, checkLevel(repos, boardUid, userUid, level, need)
}

func checkLevel(repos *repositories.Repository, boardUid uint, userUid uint, level int, need int) error {
	if need != models.GROUP_ONLY_LEVEL {
		if level < need {
			return ErrLevel
		}
		return nil
	}
	if !isInvited(repos, boardGates(repos)[boardUid], boardUid, userUid) {
		return ErrGroupOnly
	}
	return nil
}

// 회원 그룹에 맡긴 일인데 그 그룹이 아닌지만 본다. 그룹에서 빠진 회원이 전에 쓴 글을 고치거나 소식을 받지 않게 한다.
func checkGate(repos *repositories.Repository, boardUid uint, userUid uint, action models.BoardAction) error {
	if repos.MemberGroup == nil {
		return nil
	}
	if need, _ := repos.BoardView.GetNeededLevelPoint(boardUid, action); need != models.GROUP_ONLY_LEVEL {
		return nil
	}
	return checkLevel(repos, boardUid, userUid, 0, models.GROUP_ONLY_LEVEL)
}

// 비밀글은 작성자와 해당 게시판 관리자만 읽을 수 있다. 다른 상태의 글은 여기서 제한하지 않는다.
func canReadSecret(post models.BoardListItem, userUid uint, isAdmin bool) bool {
	if post.Status != models.CONTENT_SECRET || isAdmin {
		return true
	}
	return userUid > 0 && post.Writer.UserUid == userUid
}

// 비밀글에서 제목·본문·요약·대표 이미지를 제거한다. 목록과 상세 보기가 같은 규칙을 쓴다.
func maskSecretPost(post *models.BoardListItem) {
	post.Title = secretPostTitle
	post.Content = secretPostContent
	post.Summary = ""
	post.Cover = ""
	post.HasImage, post.HasFile = false, false
}

// 목록 응답에서 열람자가 볼 수 없는 내용을 제거한다.
// canReadBody가 false이면 목록 권한만 있고 본문 보기 권한(레벨·포인트)이 없으므로 본문을 비운다.
func protectListItems(items []models.BoardListItem, userUid uint, isAdmin bool, canReadBody bool) {
	for i := range items {
		if !canReadSecret(items[i], userUid, isAdmin) {
			maskSecretPost(&items[i])
			continue
		}
		isWriter := userUid > 0 && items[i].Writer.UserUid == userUid
		if !canReadBody && !isAdmin && !isWriter {
			items[i].Content, items[i].Summary = "", ""
		}
	}
}

// 글에 딸린 기능(댓글·리액션·다운로드)이 글 보기와 같은 열람 자격을 요구하도록 한 곳에서 검사한다.
// 보기 포인트는 검사하지 않는다. 이미 포인트를 내고 글을 연 회원의 잔액이 부족할 수 있기 때문이다.
func checkPostAccess(repos *repositories.Repository, boardUid uint, postUid uint, userUid uint) error {
	status := repos.Comment.GetPostStatus(postUid)
	if postUid < 1 || status == models.CONTENT_REMOVED {
		return fmt.Errorf("post is not available")
	}
	if repos.BoardView.CheckBannedByWriter(postUid, userUid) {
		return fmt.Errorf("you have been blocked by writer")
	}
	if _, _, _, err := checkBoardAction(repos, boardUid, userUid, models.BOARD_ACTION_VIEW); err != nil {
		return err
	}
	if status == models.CONTENT_SECRET &&
		!repos.Auth.CheckPermissionByUid(userUid, boardUid) &&
		!repos.BoardView.IsWriter(models.TABLE_POST, postUid, userUid) {
		return fmt.Errorf("you have no permission to access this post")
	}
	return nil
}
