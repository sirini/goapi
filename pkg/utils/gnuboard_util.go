package utils

import (
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// matchGnuboardPassword는 그누보드5가 저장한 세 가지 비밀번호 형식을 확인한다.
//   - sha256:반복수:salt:해시 (5.4 이후)
//   - *40자리 (그 이전. MySQL 4.1 이후의 PASSWORD())
//   - 16자리 (아주 오래된 사이트. MySQL OLD_PASSWORD())
func matchGnuboardPassword(stored string, password string) bool {
	password = strings.TrimSpace(password)
	if password == "" {
		return false
	}
	if matchGnuboardHash(stored, password) {
		return true
	}
	// 그누보드는 따옴표와 역슬래시 앞에 역슬래시를 붙인 값을 해시로 만든다.
	escaped := strings.NewReplacer(`\`, `\\`, `'`, `\'`, `"`, `\"`).Replace(password)
	return escaped != password && matchGnuboardHash(stored, escaped)
}

func matchGnuboardHash(stored string, password string) bool {
	switch {
	case strings.HasPrefix(stored, "sha256:"):
		parts := strings.Split(stored, ":")
		if len(parts) != 4 {
			return false
		}
		rounds, err := strconv.Atoi(parts[1])
		if err != nil || rounds < 1 || rounds > 5_000_000 {
			return false
		}
		want, err := base64.StdEncoding.DecodeString(parts[3])
		if err != nil || len(want) < 16 || len(want) > 64 {
			return false
		}
		got, err := pbkdf2.Key(sha256.New, password, []byte(parts[2]), rounds, len(want))
		return err == nil && subtle.ConstantTimeCompare(got, want) == 1
	case len(stored) == 41 && stored[0] == '*':
		first := sha1.Sum([]byte(password))
		second := sha1.Sum(first[:])
		return subtle.ConstantTimeCompare([]byte(strings.ToUpper(hex.EncodeToString(second[:]))), []byte(strings.ToUpper(stored[1:]))) == 1
	case len(stored) == 16:
		return subtle.ConstantTimeCompare([]byte(oldMySQLPassword(password)), []byte(strings.ToLower(stored))) == 1
	}
	return false
}

// oldMySQLPassword는 MySQL의 OLD_PASSWORD()와 같은 값을 만든다.
func oldMySQLPassword(password string) string {
	var first, second, add uint32 = 1345345333, 0x12345671, 7
	for i := range len(password) {
		if password[i] == ' ' || password[i] == '\t' {
			continue
		}
		value := uint32(password[i])
		first ^= ((first&63)+add)*value + first<<8
		second += second<<8 ^ first
		add += value
	}
	return fmt.Sprintf("%08x%08x", first&0x7fffffff, second&0x7fffffff)
}

// ImportedSlugKey는 글 제목으로 된 옛 주소를 짧은 값으로 바꾼다. 옮길 때와 찾을 때 같은 값이 나와야 한다.
func ImportedSlugKey(slug string) string {
	digest := sha1.Sum([]byte(strings.ToLower(strings.Trim(slug, "/ "))))
	return hex.EncodeToString(digest[:])
}
