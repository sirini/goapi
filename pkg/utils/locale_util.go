package utils

import (
	"regexp"
	"strings"
)

const MaxLocaleLength = 16

var localeTagPattern = regexp.MustCompile(`^[A-Za-z]{2,3}(?:-[A-Za-z0-9]{2,8}){0,2}$`)

// NormalizeLocale validates and canonicalizes a BCP-47-like locale tag (e.g. "ko", "en", "zh-CN").
// An empty string is valid and represents an unset preference (follow browser/site default).
func NormalizeLocale(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", true
	}
	normalized := strings.ReplaceAll(trimmed, "_", "-")
	if len(normalized) > MaxLocaleLength || !localeTagPattern.MatchString(normalized) {
		return "", false
	}

	parts := strings.Split(normalized, "-")
	parts[0] = strings.ToLower(parts[0])
	for i := 1; i < len(parts); i++ {
		part := parts[i]
		switch {
		case len(part) == 4 && isASCIIAlpha(part):
			// Script subtag (e.g. Hans, Hant)
			parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
		case len(part) == 2 && isASCIIAlpha(part):
			// Region subtag (e.g. KR, US, CN, TW)
			parts[i] = strings.ToUpper(part)
		default:
			parts[i] = strings.ToLower(part)
		}
	}
	return strings.Join(parts, "-"), true
}

func isASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
			return false
		}
	}
	return len(s) > 0
}
