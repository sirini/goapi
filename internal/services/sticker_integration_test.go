package services

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

func stickerImages(t *testing.T, count int) [][]byte {
	t.Helper()
	buffer := bytes.Buffer{}
	if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 300, 300))); err != nil {
		t.Fatal(err)
	}
	images := make([][]byte, count)
	for i := range images {
		images[i] = buffer.Bytes()
	}
	return images
}

func TestStickerPacksMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	previous := configs.Env.UploadDir
	configs.Env.UploadDir = t.TempDir()
	t.Cleanup(func() { configs.Env.UploadDir = previous })
	service := NewService(repositories.NewRepository(db))
	boardUid, categoryUid := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	maker := testdb.User(t, db, prefix, "maker", 3, 1)
	fan := testdb.User(t, db, prefix, "fan", 1, 1)
	points := func(user uint) int {
		return testdb.Count(t, db, prefix, "SELECT point FROM {p}user WHERE uid = ?", user)
	}
	if _, err := service.Policy.UpdatePolicy(models.CommunityPolicyParam{LevelThresholds: "0,50,150", MissionPoint: ptr(0)}); err != nil {
		t.Fatal(err)
	}
	submit := func(user uint, name string, count int) (uint, error) {
		return service.Sticker.Submit(models.StickerSubmitParam{UserUid: user, Name: name, Description: "<b>직접</b> 그렸어요", Consent: true, Images: stickerImages(t, count)})
	}
	if _, err := submit(fan, "고양이", 3); !errors.Is(err, ErrStickerLevel) {
		t.Fatalf("low level submit = %v", err)
	}
	if _, err := submit(maker, "고양이", 2); !errors.Is(err, ErrStickerInvalid) {
		t.Fatalf("too few images = %v", err)
	}
	if _, err := service.Sticker.Submit(models.StickerSubmitParam{UserUid: maker, Name: "고양이", Images: stickerImages(t, 3)}); !errors.Is(err, ErrStickerInvalid) {
		t.Fatalf("submit without consent = %v", err)
	}
	broken := stickerImages(t, 3)
	broken[2] = []byte("this is not an image at all")
	if _, err := service.Sticker.Submit(models.StickerSubmitParam{UserUid: maker, Name: "고양이", Consent: true, Images: broken}); err == nil {
		t.Fatal("a broken image was accepted")
	}
	packUid, err := submit(maker, "고양이", 3)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := service.Sticker.Mine(maker)
	if err != nil || len(mine.Made) != 1 || len(mine.Owned) != 0 || len(mine.Made[0].Stickers) != 3 || strings.Contains(mine.Made[0].Description, "<b>") {
		t.Fatalf("pending pack = %+v, %v", mine, err)
	}
	stickerUid, path := mine.Made[0].Stickers[0].Uid, mine.Made[0].Stickers[0].Path
	file, err := utils.UploadFilePath(path)
	if err != nil || !strings.HasPrefix(path, models.StickerPathMark) {
		t.Fatalf("path = %s, %v", path, err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	// 검토 전에는 목록에 나오지 않고 받거나 쓸 수 없다.
	if list, err := service.Sticker.List(models.StickerListParam{Status: models.STICKER_APPROVED}); err != nil || list.Total != 0 || !list.Enabled {
		t.Fatalf("list before review = %+v, %v", list, err)
	}
	if _, err := service.Sticker.Acquire(fan, packUid); !errors.Is(err, repositories.ErrStickerMissing) {
		t.Fatalf("acquire before review = %v", err)
	}
	post, err := service.Board.WritePost(models.EditorWriteParam{Context: t.Context(), BoardUid: boardUid, CategoryUid: categoryUid, UserUid: maker, Title: "title", Content: "<p>본문</p>"})
	if err != nil {
		t.Fatal(err)
	}
	write := func(user uint, content string, sticker uint) (uint, error) {
		return service.Comment.Write(models.CommentWriteParam{BoardUid: boardUid, PostUid: post, UserUid: user, Content: content, StickerUid: sticker})
	}
	if _, err := write(maker, "", stickerUid); err == nil {
		t.Fatal("a pending sticker was used")
	}

	if err := service.Sticker.Review(models.StickerReviewParam{Uid: packUid, Status: models.STICKER_APPROVED, AdminUid: 1}); err != nil {
		t.Fatal(err)
	}
	if testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}notification WHERE to_uid = ? AND type = ?", maker, models.NOTI_STICKER_REVIEWED) != 1 {
		t.Fatal("the creator was not told about the review")
	}
	if err := service.Sticker.Review(models.StickerReviewParam{Uid: packUid, Status: models.STICKER_REJECTED, Reason: "늦은 거절", AdminUid: 1}); !errors.Is(err, repositories.ErrStickerState) {
		t.Fatalf("second review = %v", err)
	}
	if _, err := write(fan, "", stickerUid); !errors.Is(err, repositories.ErrStickerMissing) {
		t.Fatalf("a sticker was used without the pack: %v", err)
	}
	fanBefore, makerBefore := points(fan), points(maker)
	for i, want := range []bool{true, false} {
		if got, err := service.Sticker.Acquire(fan, packUid); err != nil || got != want {
			t.Fatalf("acquire %d = %v, %v", i, got, err)
		}
	}
	if points(fan) != fanBefore-50 || points(maker) != makerBefore+20 {
		t.Fatalf("points: fan %d, maker %d", points(fan)-fanBefore, points(maker)-makerBefore)
	}
	testdb.Exec(t, db, prefix, "UPDATE {p}user SET point = 10 WHERE uid = ?", 1)
	if _, err := service.Sticker.Acquire(1, packUid); !errors.Is(err, repositories.ErrInsufficientPoint) {
		t.Fatalf("acquire without points = %v", err)
	}
	if testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}sticker_owner WHERE user_uid = 1") != 0 {
		t.Fatal("the pack was given without points")
	}

	stored := func(uid uint) string {
		var content string
		if err := db.QueryRow(testdb.Q(prefix, "SELECT content FROM {p}comment WHERE uid = ?"), uid).Scan(&content); err != nil {
			t.Fatal(err)
		}
		return content
	}
	only, err := write(fan, "<p></p>", stickerUid)
	if err != nil || stored(only) != stickerHTML(path) {
		t.Fatalf("sticker comment = %q, %v", stored(only), err)
	}
	if clean := utils.Sanitize(stored(only)); !strings.Contains(clean, path) || !strings.Contains(clean, "nubo-sticker") {
		t.Fatalf("sticker is lost when sanitized: %s", clean)
	}
	// 답글에 인용된 그림과 받지 않은 그림은 지우고, 수정할 때는 원래 있던 것을 남긴다.
	copied := `<blockquote>` + stored(only) + `</blockquote><p>안녕하세요 반갑습니다</p>`
	reply, err := write(maker, copied, 0)
	if err != nil || strings.Contains(stored(reply), models.StickerPathMark) || !strings.Contains(stored(reply), "반갑습니다") {
		t.Fatalf("copied sticker = %q, %v", stored(reply), err)
	}
	other := mine.Made[0].Stickers[1].Path
	if err := service.Comment.Modify(models.CommentModifyParam{CommentWriteParam: models.CommentWriteParam{BoardUid: boardUid, PostUid: post, UserUid: fan,
		Content: "<p>글자를 더했어요</p>" + stored(only) + stickerHTML(other)}, ModifyTargetUid: only}); err != nil {
		t.Fatal(err)
	}
	if got := stored(only); !strings.Contains(got, path) || strings.Contains(got, other) || !strings.Contains(got, "더했어요") {
		t.Fatalf("edited comment = %s", got)
	}
	if err := service.Moderation.ReportContent(models.ContentReportParam{ActionUserUid: fan, TargetType: models.REPORT_TARGET_STICKER, TargetUid: packUid, Reason: models.REPORT_REASON_ILLEGAL}); err != nil {
		t.Fatalf("report = %v", err)
	}

	// 내리면 낸 포인트를 돌려주고 그림을 지운다.
	if err := service.Sticker.Review(models.StickerReviewParam{Uid: packUid, Status: models.STICKER_REMOVED, AdminUid: 1}); !errors.Is(err, ErrStickerReason) {
		t.Fatalf("removal without a reason = %v", err)
	}
	if err := service.Sticker.Review(models.StickerReviewParam{Uid: packUid, Status: models.STICKER_REMOVED, Reason: "저작권 신고", AdminUid: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) || points(fan) != fanBefore {
		t.Fatalf("after removal: file %v, points %d", err, points(fan)-fanBefore)
	}

	// 탈퇴하면 검토 중인 것은 지우고 승인된 것은 만든 사람만 지운다.
	kept, err := submit(maker, "강아지", 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Sticker.Review(models.StickerReviewParam{Uid: kept, Status: models.STICKER_APPROVED, AdminUid: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sticker.Acquire(fan, kept); err != nil {
		t.Fatal(err)
	}
	for range models.StickerMaxPending {
		if _, err := submit(maker, "대기", 3); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := submit(maker, "대기", 3); !errors.Is(err, ErrStickerPending) {
		t.Fatalf("pending limit = %v", err)
	}
	if made, _ := service.Sticker.Mine(maker); service.Sticker.Cancel(fan, made.Made[0].Uid) == nil || service.Sticker.Cancel(maker, made.Made[0].Uid) != nil || service.Sticker.Cancel(maker, kept) == nil {
		t.Fatal("only the creator may cancel an unapproved pack")
	}
	paths, err := repositories.NewRepository(db).User.DeleteAccount(maker)
	if err != nil || len(paths) != 6 {
		t.Fatalf("withdrawal files = %d, %v", len(paths), err)
	}
	if owned, err := service.Sticker.Mine(fan); err != nil || len(owned.Owned) != 1 || owned.Owned[0].Writer.UserUid != 0 || len(owned.Owned[0].Stickers) != 3 {
		t.Fatalf("pack after withdrawal = %+v, %v", owned, err)
	}

	if _, err := service.Policy.UpdatePolicy(models.CommunityPolicyParam{LevelThresholds: "0,50,150", StickerMinLevel: ptr(0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sticker.Acquire(fan, kept); !errors.Is(err, ErrStickerDisabled) {
		t.Fatalf("acquire on a site without stickers = %v", err)
	}
}

func TestBuiltInStickersMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	previous := configs.Env.UploadDir
	configs.Env.UploadDir = t.TempDir()
	t.Cleanup(func() { configs.Env.UploadDir = previous })
	repos := repositories.NewRepository(db)
	service := NewService(repos)
	fan := testdb.User(t, db, prefix, "fan", 1, 1)
	install := func() []models.StickerPack {
		t.Helper()
		if err := InstallBuiltInStickers(repos.Sticker); err != nil {
			t.Fatal(err)
		}
		mine, err := service.Sticker.Mine(fan)
		if err != nil {
			t.Fatal(err)
		}
		return mine.Owned
	}
	install()
	owned := install()
	if len(owned) != 2 || len(owned[0].Stickers) != 16 || len(owned[1].Stickers) != 16 {
		t.Fatalf("built-in packs = %+v", owned)
	}
	for _, pack := range owned {
		if !pack.BuiltIn || !pack.Owned || !strings.Contains(pack.Description, "shared by Google") {
			t.Fatalf("built-in pack = %+v", pack)
		}
	}
	if list, err := service.Sticker.List(models.StickerListParam{Status: models.STICKER_APPROVED}); err != nil || list.Total != 2 || !list.Items[0].BuiltIn || list.Items[0].Holders != 0 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	// 받지 않아도 쓸 수 있고, 받기를 눌러도 포인트를 쓰지 않는다.
	before := testdb.Count(t, db, prefix, "SELECT point FROM {p}user WHERE uid = ?", fan)
	if got, err := service.Sticker.Acquire(fan, owned[0].Uid); err != nil || got || testdb.Count(t, db, prefix, "SELECT point FROM {p}user WHERE uid = ?", fan) != before {
		t.Fatalf("acquire = %v, %v", got, err)
	}
	path, err := repos.Sticker.FindUsableSticker(fan, owned[0].Stickers[0].Uid)
	if err != nil {
		t.Fatal(err)
	}
	file, err := utils.UploadFilePath(path)
	if err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(file); err != nil || !bytes.Contains(content[:64], []byte("ANIM")) {
		t.Fatalf("sticker file: %v", err)
	}
	// 관리자가 내리면 그림을 지우고, 다시 설치해도 되살리지 않는다.
	if err := service.Sticker.Review(models.StickerReviewParam{Uid: owned[0].Uid, Status: models.STICKER_REMOVED, Reason: "쓰지 않음", AdminUid: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) || len(install()) != 1 {
		t.Fatalf("removed built-in pack came back: %v", err)
	}
}

func TestFollowUpMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	followUp := service.FollowUp.(*NuboFollowUpService)
	boardUid, categoryUid := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	writer := testdb.User(t, db, prefix, "writer", 6, 1)
	senior := testdb.User(t, db, prefix, "senior", 5, 1)
	junior := testdb.User(t, db, prefix, "junior", 1, 1)
	write := func(title string) uint {
		uid, err := service.Board.WritePost(models.EditorWriteParam{Context: t.Context(), BoardUid: boardUid, CategoryUid: categoryUid, UserUid: writer, Title: title, Content: "<p>본문</p>"})
		if err != nil {
			t.Fatal(err)
		}
		return uid
	}
	post, second := write("first"), write("second")
	now := time.Now()
	tomorrow := uint64(now.Add(24 * time.Hour).UnixMilli())
	remind := func(user, target uint, at uint64) error {
		return service.FollowUp.SetReminder(models.PostReminderParam{UserUid: user, PostUid: target, RemindAt: at})
	}
	for name, at := range map[string]uint64{"past": 1000, "too far": tomorrow + 400*oneDayMillis} {
		if err := remind(junior, post, at); !errors.Is(err, ErrReminderTime) {
			t.Fatalf("%s reminder = %v", name, err)
		}
	}
	if err := remind(junior, 9999, tomorrow); err == nil {
		t.Fatal("a reminder was saved for a missing post")
	}
	for _, target := range []uint{post, second} {
		if err := remind(junior, target, tomorrow); err != nil {
			t.Fatal(err)
		}
	}
	if err := remind(junior, second, 0); err != nil {
		t.Fatal(err)
	}
	if list, err := service.FollowUp.GetReminders(junior); err != nil || len(list) != 1 || list[0].PostUid != post || list[0].BoardId != "talk" {
		t.Fatalf("reminders = %+v, %v", list, err)
	}
	reminded := func() int {
		return testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}notification WHERE to_uid = ? AND type = ?", junior, models.NOTI_REMINDER)
	}
	if err := service.FollowUp.DeliverReminders(); err != nil || reminded() != 0 {
		t.Fatalf("reminded too early: %v", err)
	}
	followUp.nowFn = func() time.Time { return now.Add(25 * time.Hour) }
	for range 2 {
		if err := service.FollowUp.DeliverReminders(); err != nil {
			t.Fatal(err)
		}
	}
	if reminded() != 1 {
		t.Fatalf("reminders sent = %d", reminded())
	}

	introduce := func(user, target uint, on bool) (models.PostFollowUp, error) {
		return service.FollowUp.SetSpotlight(models.PostSpotlightParam{UserUid: user, PostUid: target, On: on})
	}
	if _, err := introduce(senior, post, true); !errors.Is(err, ErrSpotlightTooSoon) {
		t.Fatalf("fresh post = %v", err)
	}
	followUp.nowFn = func() time.Time { return now.Add(4 * 24 * time.Hour) }
	for name, user := range map[string]uint{"junior": junior, "writer": writer} {
		if _, err := introduce(user, post, true); !errors.Is(err, ErrSpotlightDenied) {
			t.Fatalf("%s = %v", name, err)
		}
	}
	if state, err := service.FollowUp.GetState(senior, post); err != nil || !state.CanSpotlight || state.CanManage {
		t.Fatalf("senior state = %+v, %v", state, err)
	}
	if state, err := introduce(senior, post, true); err != nil || state.SpotlightEnds == 0 || state.CanSpotlight {
		t.Fatalf("spotlight = %+v, %v", state, err)
	}
	if testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}notification WHERE to_uid = ? AND type = ?", writer, models.NOTI_SPOTLIGHT) != 1 {
		t.Fatal("the author was not told")
	}
	if _, err := introduce(senior, post, true); !errors.Is(err, ErrSpotlightRecent) {
		t.Fatalf("repeat = %v", err)
	}
	if _, err := introduce(senior, second, true); !errors.Is(err, ErrSpotlightDaily) {
		t.Fatalf("second post of the day = %v", err)
	}
	shown := func(user uint) int {
		posts, err := service.FollowUp.GetSpotlightPosts(user)
		if err != nil {
			t.Fatal(err)
		}
		return len(posts)
	}
	if shown(0) != 1 {
		t.Fatal("the post is not on the first screen")
	}
	// 목록을 볼 수 없는 방문자에게는 나오지 않는다.
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_list = 3 WHERE uid = ?", boardUid)
	if shown(0) != 0 || shown(senior) != 1 {
		t.Fatal("a restricted board leaked to the first screen")
	}
	if _, err := introduce(senior, post, false); !errors.Is(err, ErrSpotlightDenied) {
		t.Fatalf("member removal = %v", err)
	}
	if state, err := introduce(1, post, false); err != nil || state.SpotlightEnds != 0 || !state.CanSpotlight || shown(senior) != 0 {
		t.Fatalf("manager removal = %+v, %v", state, err)
	}
	if _, err := introduce(1, second, true); err != nil || shown(senior) != 1 {
		t.Fatalf("manager spotlight = %v", err)
	}
	followUp.nowFn = func() time.Time { return now.Add(7 * 24 * time.Hour) }
	if shown(senior) != 0 {
		t.Fatal("the spotlight did not end")
	}
}
