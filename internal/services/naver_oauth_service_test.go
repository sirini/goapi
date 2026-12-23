package services

import (
	"testing"

	"github.com/sirini/goapi/internal/repositories"
)

type naverNonceRepo struct {
	repositories.OAuthIdentityRepository
	owner  uint
	digest string
}

func (r *naverNonceRepo) SaveNonce(_, _ string, uid uint, digest string, _ int64) error {
	r.owner, r.digest = uid, digest
	return nil
}
func (r *naverNonceRepo) ConsumeNonce(provider, purpose string, uid uint, digest string, _ int64) (bool, error) {
	ok := provider == "naver" && purpose == "link" && uid == r.owner && digest == r.digest
	if ok {
		r.digest = ""
	}
	return ok, nil
}

func TestNaverLinkStateBelongsToOneMemberAndWorksOnce(t *testing.T) {
	service := NewNuboOAuthService(&repositories.Repository{OAuthIdentity: &naverNonceRepo{}})
	state, err := service.IssueNaverLinkState(7)
	if err != nil || !IsNaverLinkState(state) {
		t.Fatalf("state = %q, err = %v", state, err)
	}
	for _, forged := range []string{"", "link.", "link.7", "link.0.x", "link.8" + state[len("link.7"):], state + "x"} {
		if _, ok, _ := service.ConsumeNaverLinkState(forged); ok {
			t.Fatalf("forged state %q was accepted", forged)
		}
	}
	if uid, ok, err := service.ConsumeNaverLinkState(state); uid != 7 || !ok || err != nil {
		t.Fatalf("uid=%d ok=%v err=%v", uid, ok, err)
	}
	if _, ok, _ := service.ConsumeNaverLinkState(state); ok {
		t.Fatal("state was accepted twice")
	}
}
