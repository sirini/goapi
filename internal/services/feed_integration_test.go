package services

import (
	"errors"
	"slices"
	"testing"

	"github.com/sirini/goapi/pkg/models"
)

// 여러 게시판의 글과 댓글을 한데 모아도 볼 수 없는 것은 새어 나오지 않아야 한다.
func TestFeedMySQL(t *testing.T) {
	p := newPostTools(t)
	writer, reader, friend := p.users["writer"], p.users["reader"], p.users["friend"]
	form := p.form
	open := p.write(form)
	form.IsSecret = true
	secret := p.write(form)
	form = p.form
	form.BoardUid = p.other
	form.CategoryUid = 0
	closed := p.write(form)
	p.exec("UPDATE {p}board SET level_list = 0, level_view = 50 WHERE uid = ?", p.other)
	say := func(post uint, user uint, text string, status models.Status) uint {
		p.exec("INSERT INTO {p}comment (reply_uid, board_uid, post_uid, user_uid, content, submitted, modified, status) SELECT 0, board_uid, uid, ?, ?, 1, 0, ? FROM {p}post WHERE uid = ?", user, text, status, post)
		return uint(p.count("SELECT MAX(uid) FROM {p}comment"))
	}
	plain, hidden := say(open, friend, "plain", models.CONTENT_NORMAL), say(open, friend, "hidden", models.CONTENT_SECRET)
	inSecret, inClosed := say(secret, friend, "in secret", models.CONTENT_NORMAL), say(closed, friend, "in closed", models.CONTENT_NORMAL)
	say(open, friend, "removed", models.CONTENT_REMOVED)

	see := func(viewer uint, param models.FeedParam) []uint {
		t.Helper()
		list, err := p.service.Feed.GetFeed(viewer, param)
		p.must(err)
		uids := make([]uint, 0)
		for _, item := range list.Items {
			uids = append(uids, item.Uid)
		}
		return uids
	}
	same := func(name string, got []uint, want ...uint) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	}
	posts, comments := models.FeedParam{Kind: models.FEED_POSTS}, models.FeedParam{Kind: models.FEED_REPLIES}
	same("guest posts", see(0, posts), closed, open)
	same("writer posts", see(writer, posts), closed, secret, open)
	same("guest comments", see(0, comments), plain)
	same("own comments", see(friend, models.FeedParam{Kind: models.FEED_REPLIES, WriterUid: friend}), hidden, plain)
	same("comments on an own secret post", see(writer, comments), inSecret, plain)
	same("older", see(0, models.FeedParam{Kind: models.FEED_POSTS, Before: closed}), open)
	same("no posts of others", see(0, models.FeedParam{Kind: models.FEED_POSTS, WriterUid: friend}))

	p.exec("UPDATE {p}user SET level = 50 WHERE uid = ?", reader)
	same("comments for a higher level", see(reader, comments), inClosed, plain)
	p.exec("INSERT INTO {p}user_black_list (user_uid, black_uid) VALUES (?, ?)", friend, reader)
	same("comments after a block", see(reader, comments))

	if _, err := p.service.Feed.GetFeed(0, models.FeedParam{Kind: "users"}); !errors.Is(err, ErrFeedKind) {
		t.Fatalf("unknown kind: %v", err)
	}
	for range models.FeedPageSize {
		p.exec("INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, modified, hit, status) SELECT board_uid, user_uid, category_uid, title, content, 1, 0, 0, 0 FROM {p}post WHERE uid = ?", open)
	}
	first, err := p.service.Feed.GetFeed(0, posts)
	p.must(err)
	if len(first.Items) != models.FeedPageSize || !first.HasNext || first.Items[0].Writer.Name != "writer" || first.Items[0].Board.Id != "talk" {
		t.Fatalf("first page = %d, %v, %+v", len(first.Items), first.HasNext, first.Items[0])
	}
}
