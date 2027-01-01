package utils

import (
	"strings"
	"testing"

	"github.com/sirini/goapi/pkg/models"
)

func TestCleanPostMeta(t *testing.T) {
	for cover, keep := range map[string]bool{
		"/upload/images/2027/01/01/0000000a-w1024.webp": true,
		"/upload/thumbnails/a.JPG":                      true,
		"https://bad.example/upload/a.webp":             false,
		"//bad.example/upload/a.webp":                   false,
		"/upload/../goapi.env.webp":                     false,
		`/upload/a.webp" onerror="x`:                    false,
		"/upload/a.svg":                                 false,
	} {
		if got := CleanPostMeta(models.PostMeta{Cover: cover}).Cover; (got == cover) != keep {
			t.Errorf("cover %q became %q", cover, got)
		}
	}
	if got := CleanPostMeta(models.PostMeta{Summary: strings.Repeat("가", 300)}).Summary; len([]rune(got)) != models.MaxPostSummary {
		t.Errorf("summary has %d characters", len([]rune(got)))
	}
}
