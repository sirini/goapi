package handlers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/utils"
)

// 성공한 요청이 이 글과 이 글이 있는 목록만 바꿨다고 알린다. 게시판이나 글을 모르면 전부 바뀐 것으로 남는다.
func changedPost(c fiber.Ctx, service *services.Service, boardUid uint, postUid uint) {
	if service.Board == nil || boardUid < 1 || postUid < 1 {
		return
	}
	utils.ChangedPost(c, service.Board.GetBoardConfig(boardUid).Id, postUid)
}

func changedComment(c fiber.Ctx, service *services.Service, boardUid uint, commentUid uint) {
	changedPost(c, service, boardUid, service.Comment.PostUidOf(commentUid))
}
