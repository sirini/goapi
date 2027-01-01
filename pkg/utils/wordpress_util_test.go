package utils

import "testing"

// 워드프레스 7.2가 만든 값이다.
func TestWordPressPasswords(t *testing.T) {
	for _, c := range []struct{ stored, password string }{
		{"$wp$2y$12$hVvuCHsj0pAsPNpbzVlnieE4xtHa7gUFTy84xroo8ZBuvKnKSuGru", "correct horse  staple"},
		{"$P$BaMTIFXXAeMuWzaOKf4skV4YS61Buf.", "correct horse  staple"},
	} {
		if matched, legacy := MatchPassword(c.stored, c.password); !matched || !legacy || !KnownPasswordHash(c.stored) {
			t.Errorf("맞는 비밀번호를 거절했습니다: %s", c.stored[:8])
		}
		if matched, _ := MatchPassword(c.stored, c.password+"x"); matched {
			t.Errorf("틀린 비밀번호를 받았습니다: %s", c.stored[:8])
		}
	}
}
