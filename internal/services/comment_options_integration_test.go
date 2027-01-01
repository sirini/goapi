package services

import (
	"errors"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func TestSecretAndClosedCommentsMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	boardUid, categoryUid := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	users := make(map[string]uint)
	for _, name := range []string{"writer", "asker", "helper", "other"} {
		users[name] = testdb.User(t, db, prefix, name, 1, 1)
	}
	form := models.EditorWriteParam{Context: t.Context(), BoardUid: boardUid, CategoryUid: categoryUid, UserUid: users["writer"], Title: "title", Content: "<p>본문</p>"}
	post, err := service.Board.WritePost(form)
	if err != nil {
		t.Fatal(err)
	}
	param := func(user string, secret *bool) models.CommentWriteParam {
		return models.CommentWriteParam{BoardUid: boardUid, PostUid: post, UserUid: users[user], Content: "<p>" + user + " writes here</p>", IsSecret: secret}
	}
	question, err := service.Comment.Write(param("asker", ptr(true)))
	if err != nil {
		t.Fatal(err)
	}
	// 이 항목을 모르는 앱이 비밀 댓글에 답해도 인용한 내용이 드러나지 않는다.
	answer, err := service.Comment.Reply(models.CommentReplyParam{CommentWriteParam: param("helper", nil), ReplyTargetUid: question})
	if err != nil {
		t.Fatal(err)
	}
	open, err := service.Comment.Write(param("other", nil))
	if err != nil {
		t.Fatal(err)
	}
	hidden := func(viewer uint) map[uint]bool {
		t.Helper()
		result, err := service.Comment.List(models.CommentListParam{BoardUid: boardUid, PostUid: post, UserUid: viewer, Page: 1, Limit: 20})
		if err != nil || len(result.Comments) != 3 {
			t.Fatalf("comments = %d, %v", len(result.Comments), err)
		}
		found := make(map[uint]bool)
		for _, comment := range result.Comments {
			found[comment.Uid] = comment.Hidden
			if comment.Hidden && comment.Content != secretCommentContent {
				t.Fatalf("hidden comment %d still has its text", comment.Uid)
			}
		}
		return found
	}
	for viewer, want := range map[uint][2]bool{
		0: {true, true}, users["other"]: {true, true}, users["asker"]: {false, false},
		users["helper"]: {true, false}, users["writer"]: {false, false}, 1: {false, false},
	} {
		got := hidden(viewer)
		if got[question] != want[0] || got[answer] != want[1] || got[open] {
			t.Fatalf("viewer %d sees hidden = %v, want %v", viewer, got, want)
		}
	}

	modify := func(secret *bool) {
		t.Helper()
		if err := service.Comment.Modify(models.CommentModifyParam{CommentWriteParam: param("asker", secret), ModifyTargetUid: question}); err != nil {
			t.Fatal(err)
		}
	}
	modify(nil)
	if !hidden(users["other"])[question] {
		t.Fatal("an app that does not know the option opened a secret comment")
	}
	modify(ptr(false))
	if hidden(users["other"])[question] {
		t.Fatal("the comment should be open to everyone now")
	}

	change := func(closed *bool) {
		t.Helper()
		next := form
		next.CommentsClosed = closed
		if err := service.Board.ModifyPost(models.EditorModifyParam{PostUid: post, EditorWriteParam: next}); err != nil {
			t.Fatal(err)
		}
	}
	change(ptr(true))
	change(nil)
	view, err := service.Board.LoadPost(boardUid, post, users["writer"], "")
	if err != nil || !view.Post.CommentsClosed {
		t.Fatalf("closed = %v, %v", view.Post.CommentsClosed, err)
	}
	if _, err := service.Comment.Write(param("other", nil)); !errors.Is(err, ErrCommentsClosed) {
		t.Fatalf("closed post accepted a comment: %v", err)
	}
	if _, err := service.Comment.Reply(models.CommentReplyParam{CommentWriteParam: param("asker", nil), ReplyTargetUid: open}); !errors.Is(err, ErrCommentsClosed) {
		t.Fatalf("closed post accepted a reply: %v", err)
	}
	change(ptr(false))
	if _, err := service.Comment.Write(param("other", nil)); err != nil {
		t.Fatal(err)
	}
}
