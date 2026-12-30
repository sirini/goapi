package services

import (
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

// 열람자 정보. 비로그인 방문자는 UserUid와 Level이 모두 0이다.
func contentViewer(repos *repositories.Repository, userUid uint) models.ContentViewer {
	viewer := models.ContentViewer{UserUid: userUid}
	switch {
	case userUid == superAdminUid:
		viewer.Level = superAdminLevel
	case userUid > 0:
		viewer.Level, _ = repos.User.GetUserLevelPoint(userUid)
	}
	return viewer
}

// 비밀글은 작성자와 해당 게시판 관리자만 읽을 수 있다. 다른 상태의 글은 여기서 제한하지 않는다.
func canReadSecret(post models.BoardListItem, userUid uint, isAdmin bool) bool {
	if post.Status != models.CONTENT_SECRET || isAdmin {
		return true
	}
	return userUid > 0 && post.Writer.UserUid == userUid
}

// 비밀글에서 제목·본문·대표 이미지를 제거한다. 목록과 상세 보기가 같은 규칙을 쓴다.
func maskSecretPost(post *models.BoardListItem) {
	post.Title = secretPostTitle
	post.Content = secretPostContent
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
			items[i].Content = ""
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
	userLv, _ := repos.User.GetUserLevelPoint(userUid)
	needLv, _ := repos.BoardView.GetNeededLevelPoint(boardUid, models.BOARD_ACTION_VIEW)
	if userLv < needLv {
		return fmt.Errorf("level restriction")
	}
	if status == models.CONTENT_SECRET &&
		!repos.Auth.CheckPermissionByUid(userUid, boardUid) &&
		!repos.BoardView.IsWriter(models.TABLE_POST, postUid, userUid) {
		return fmt.Errorf("you have no permission to access this post")
	}
	return nil
}
