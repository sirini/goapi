package utils

import (
	"strings"

	"github.com/gofiber/fiber/v3"
)

type changedKey struct{}

type changedScope struct {
	board string
	post  uint
}

// ChangedPost는 성공한 요청이 이 게시판의 이 글만 바꿨다고 알린다. 다른 화면의 저장본은 그대로 쓴다.
func ChangedPost(c fiber.Ctx, boardId string, postUid uint) {
	if boardId != "" && postUid > 0 {
		c.Locals(changedKey{}, changedScope{strings.Clone(boardId), postUid})
	}
}

// ChangedScope는 ChangedPost로 알린 범위를 돌려준다. 알린 적이 없으면 빈 값이다.
func ChangedScope(c fiber.Ctx) (string, uint) {
	scope, _ := c.Locals(changedKey{}).(changedScope)
	return scope.board, scope.post
}
