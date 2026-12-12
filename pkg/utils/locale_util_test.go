package utils

import "testing"

func TestNormalizeLocale(t *testing.T) {
	cases := []struct {
		input string
		want  string
		ok    bool
	}{
		{"", "", true},
		{"   ", "", true},
		{"ko", "ko", true},
		{"KO", "ko", true},
		{"en", "en", true},
		{"en_us", "en-US", true},
		{"zh_cn", "zh-CN", true},
		{"zh-hans", "zh-Hans", true},
		{"zh_hans_cn", "zh-Hans-CN", true},
		{"ja-JP", "ja-JP", true},
		{"k", "", false},
		{"korean", "", false},
		{"ko-KR-extra-too-long", "", false},
		{"ko;DROP TABLE", "", false},
		{"../etc", "", false},
	}

	for _, tc := range cases {
		got, ok := NormalizeLocale(tc.input)
		if ok != tc.ok || got != tc.want {
			t.Errorf("NormalizeLocale(%q) = (%q, %v), want (%q, %v)", tc.input, got, ok, tc.want, tc.ok)
		}
	}
}
