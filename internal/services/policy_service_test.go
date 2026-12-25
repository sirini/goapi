package services

import (
	"errors"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

func TestPolicyServiceEnforcesForbiddenWordsAndCooldown(t *testing.T) {
	settings := &fakeSiteSettingRepo{values: map[string]string{
		settingForbiddenWords:     "스팸광고, illegal_casino",
		settingPostCooldownSec:    "30",
		settingCommentCooldownSec: "10",
	}}
	svc := NewNuboPolicyService(&repositories.Repository{SiteSetting: settings})
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	svc.nowFn = func() time.Time { return now }

	// Forbidden word rejected for normal user
	if err := svc.CheckPostSubmission(7, 2, "제목", "<p>여기는 스팸광고 입니다</p>"); !errors.Is(err, ErrForbiddenWordDetected) {
		t.Fatalf("expected ErrForbiddenWordDetected, got %v", err)
	}
	// Clean post allowed
	if err := svc.CheckPostSubmission(7, 2, "겨울 산책", "<p>좋은 하루였습니다.</p>"); err != nil {
		t.Fatalf("clean post rejected: %v", err)
	}
	// Immediate second post rejected by cooldown
	if err := svc.CheckPostSubmission(7, 2, "두 번째 글", "<p>연속 작성</p>"); !errors.Is(err, ErrFloodCooldownActive) {
		t.Fatalf("expected ErrFloodCooldownActive, got %v", err)
	}
	// After 31 seconds allowed again
	now = now.Add(31 * time.Second)
	if err := svc.CheckPostSubmission(7, 2, "두 번째 글", "<p>31초 뒤 작성</p>"); err != nil {
		t.Fatalf("post after cooldown rejected: %v", err)
	}
	// Admin (Lv.9) bypasses cooldown
	if err := svc.CheckPostSubmission(1, 9, "공지", "<p>관리자 공지</p>"); err != nil {
		t.Fatalf("admin should bypass policy: %v", err)
	}
}

func TestPolicyServiceValidatesLevelThresholds(t *testing.T) {
	settings := &fakeSiteSettingRepo{}
	svc := NewNuboPolicyService(&repositories.Repository{SiteSetting: settings})

	if _, err := svc.UpdatePolicy(models.CommunityPolicyParam{
		LevelThresholds: "0,100,50",
	}); err == nil {
		t.Fatal("expected error for non-ascending thresholds")
	}

	updated, err := svc.UpdatePolicy(models.CommunityPolicyParam{
		SiteTitle:          "NUBO v2",
		SiteDescription:    "따뜻한 기록 커뮤니티",
		ForbiddenWords:     "spam1, spam2",
		PostCooldownSec:    15,
		CommentCooldownSec: 5,
		LevelThresholds:    "0, 30, 100, 250, 500, 900, 1500, 2500",
		HelpfulRewardPoint: 7,
	})
	if err != nil {
		t.Fatalf("valid policy update failed: %v", err)
	}
	if updated.LevelThresholds != "0,30,100,250,500,900,1500,2500" || updated.HelpfulRewardPoint != 7 {
		t.Fatalf("unexpected updated policy: %+v", updated)
	}
}
