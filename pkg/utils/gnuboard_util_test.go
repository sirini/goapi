package utils

import "testing"

func TestMatchPasswordAcceptsGnuboardHashes(t *testing.T) {
	for _, item := range []struct{ name, stored, password string }{
		// 그누보드는 역슬래시를 붙인 it\\'s 1!로 해시를 만든다.
		{"PBKDF2", "sha256:12000:QUJDREVGR0hJSktMTU5PUFFSU1RVVldY:T+xZFrRxyT2ZdulvgzXswRBdoN1nQv/8", "it's 1!"},
		{"PASSWORD()", "*2470C0C06DEE42FD1618BB99005ADCA2EC9D1E19", "password"},
		{"OLD_PASSWORD()", "5d2e19393cc5ef67", "password"},
	} {
		if matched, legacy := MatchPassword(item.stored, item.password); !matched || !legacy {
			t.Errorf("%s: not accepted", item.name)
		}
		if matched, _ := MatchPassword(item.stored, item.password+"x"); matched {
			t.Errorf("%s: wrong password accepted", item.name)
		}
	}
	for _, stored := range []string{"", "imported", "sha256:0:a:b", "sha256:999999999:a:QUJDREVGR0hJSktMTU5PUFFSU1RVVldY", "sha256:1:a:", "*short"} {
		if matched, _ := MatchPassword(stored, "imported"); matched {
			t.Errorf("%q must never match", stored)
		}
	}
}
