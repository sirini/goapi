package utils

import (
	"strings"
	"testing"
)

// PHP 8.4의 password_hash, hash, hash_pbkdf2와 라이믹스에 든 phpass로 만든 값이다.
func TestMatchPasswordReadsRhymixHashes(t *testing.T) {
	const password = "비밀 a1!"
	for name, stored := range map[string]string{
		"argon2id":     "$argon2id$v=19$m=49152,t=4,p=1$dG5BTlBKcmd6NXk3bEdCcw$duNKtMe8Yf7NOES61o4BMVR9/meXui7iwgAdnDjAgvc",
		"bcrypt":       "$2y$04$QmDt8pesFjoY0HovxjxJ7.YFgf5Ju0vNjLc9OLGNNvfL9rceDG0Iq",
		"pbkdf2":       "sha512:0032768:AbCdEf123456:D59GSH4h3wQATyddxPvyqPkJCWRKlMHz",
		"md5":          "9f4fd0d28c924152c1f9aaba180c1f7c",
		"md5,sha1,md5": "d1bb3133cafee70b4da46414e8976413",
		"sha1":         "c764943990745e16929664dee91cf99c11b12b33",
		"sha512":       "7091a14c845ede5f04f7b26bf5f3ac11468f57f3c5a42c509f0a33e5dbbc16a8b594759fffa4fc2e1c98d35b1f9cc0027a6eafafada109f9416de611e29c1b2f",
		"portable":     "$P$BhukyE9UMSOSRIEyUyADvk/cK3k1Pp0",
	} {
		if matched, _ := MatchPassword(stored, password); !matched || !KnownPasswordHash(stored) {
			t.Errorf("%s: the right password was refused", name)
		}
		if matched, _ := MatchPassword(stored, password+"x"); matched {
			t.Errorf("%s: a wrong password was accepted", name)
		}
		// 해시 자체를 비밀번호로 넣어도 들어갈 수 없다.
		if matched, _ := MatchPassword(stored, stored); matched {
			t.Errorf("%s: the hash itself was accepted", name)
		}
	}
	// 라이믹스는 bcrypt와 argon2 말고는 앞뒤 빈칸과 이어진 빈칸을 줄인다.
	if matched, _ := MatchPassword("9f4fd0d28c924152c1f9aaba180c1f7c", "  비밀  a1! "); !matched {
		t.Error("spaces were not tidied like Rhymix does")
	}
}

func TestMatchPasswordRefusesExpensiveHashes(t *testing.T) {
	for _, stored := range []string{
		"$argon2id$v=19$m=9999999,t=4,p=1$dG5BTlBKcmd6NXk3bEdCcw$duNKtMe8Yf7NOES61o4BMVR9/meXui7iwgAdnDjAgvc",
		"$argon2id$v=19$m=65536,t=99,p=1$dG5BTlBKcmd6NXk3bEdCcw$duNKtMe8Yf7NOES61o4BMVR9/meXui7iwgAdnDjAgvc",
		"sha512:99999999:AbCdEf123456:D59GSH4h3wQATyddxPvyqPkJCWRKlMHz",
		"$P$z" + strings.Repeat("a", 30), "", "imported", "kimsq$1$20100101000000",
	} {
		if matched, _ := MatchPassword(stored, "x"); matched {
			t.Errorf("%q was accepted", stored)
		}
	}
	if KnownPasswordHash("imported") || KnownPasswordHash("") {
		t.Error("an unknown format was reported as known")
	}
}
