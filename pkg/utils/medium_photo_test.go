package utils

import "testing"

func TestMediumPhotoPath(t *testing.T) {
	for small, want := range map[string]string{
		"/upload/thumbnails/2026/12/28/t73b8c905.webp":  "/upload/thumbnails/2026/12/28/m73b8c905.webp",
		"/upload/thumbnails/2026/12/28/f73b8c905.webp":  "",
		"/upload/thumbnails/2024/07/06/fWTzE5xDDv.avif": "",
		"/upload/thumbnails/2024/07/06/tWTzE5xDDv.webp": "",
		"": "",
	} {
		if got := MediumPhotoPath(small); got != want {
			t.Errorf("MediumPhotoPath(%q) = %q, want %q", small, got, want)
		}
	}
}
