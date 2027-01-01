package utils

import (
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// 라이믹스는 XE와 제로보드, 다른 게시판에서 옮겨 온 비밀번호를 그대로 두고 로그인할 때 형식을 알아내 확인한다.
// 여기서는 그 가운데 실제로 쓰였을 만한 것을 확인한다. 한 번 로그인하면 bcrypt로 바뀐다.
var (
	argonPattern    = regexp.MustCompile(`^\$argon2id\$v=19\$m=([0-9]{1,7}),t=([0-9]{1,2}),p=([0-9]{1,2})\$([A-Za-z0-9+/]+)\$([A-Za-z0-9+/]+)$`)
	pbkdf2Pattern   = regexp.MustCompile(`^(sha1|sha256|sha512):([0-9]{1,8}):([^:]+):([A-Za-z0-9+/=]+)$`)
	portablePattern = regexp.MustCompile(`^\$[PH]\$[./0-9A-Za-z]{31}$`)
	hexPattern      = regexp.MustCompile(`^(?:[0-9a-f]{16}|[0-9a-f]{32}|[0-9a-f]{40}|[0-9a-f]{64}|[0-9a-f]{96}|[0-9a-f]{128})$`)
	bcryptPattern   = regexp.MustCompile(`^\$2[a-z]\$[0-9]{2}\$[./0-9A-Za-z]{53}$`)
	mysqlPattern    = regexp.MustCompile(`^\*[0-9A-Fa-f]{40}$`)
)

// KnownPasswordHash는 예전 사이트의 비밀번호 해시를 MatchPassword가 확인할 수 있는 형식인지 알려 준다.
func KnownPasswordHash(stored string) bool {
	for _, pattern := range []*regexp.Regexp{bcryptPattern, wordpressPattern, argonPattern, pbkdf2Pattern, portablePattern, hexPattern, mysqlPattern} {
		if pattern.MatchString(stored) {
			return true
		}
	}
	return false
}

func matchRhymixPassword(stored string, password string) bool {
	if found := argonPattern.FindStringSubmatch(stored); found != nil {
		return matchArgon2(found, password)
	}
	// 나머지 형식은 앞뒤 빈칸을 지우고 이어진 빈칸을 하나로 줄인 다음 해시로 만들었다.
	password = strings.Join(strings.FieldsFunc(password, func(r rune) bool { return strings.ContainsRune(" \t\n\r\v\f", r) }), " ")
	if password == "" {
		return false
	}
	if found := pbkdf2Pattern.FindStringSubmatch(stored); found != nil {
		return matchPBKDF2(found, password)
	}
	if portablePattern.MatchString(stored) {
		return subtle.ConstantTimeCompare([]byte(portableHash(stored, password)), []byte(stored)) == 1
	}
	if !hexPattern.MatchString(stored) {
		return false
	}
	text := []byte(password)
	same := func(digest []byte) bool {
		return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(digest)), []byte(stored)) == 1
	}
	switch len(stored) {
	case 32:
		single := md5.Sum(text)
		// 제로보드XE 1.0은 md5(sha1(md5()))를 썼다.
		second := sha1.Sum([]byte(hex.EncodeToString(single[:])))
		third := md5.Sum([]byte(hex.EncodeToString(second[:])))
		return same(single[:]) || same(third[:])
	case 40:
		digest := sha1.Sum(text)
		return same(digest[:])
	case 64:
		digest := sha256.Sum256(text)
		return same(digest[:])
	case 96:
		digest := sha512.Sum384(text)
		return same(digest[:])
	case 128:
		digest := sha512.Sum512(text)
		return same(digest[:])
	}
	return false
}

func matchArgon2(found []string, password string) bool {
	memory, _ := strconv.ParseUint(found[1], 10, 32)
	rounds, _ := strconv.ParseUint(found[2], 10, 32)
	threads, _ := strconv.ParseUint(found[3], 10, 8)
	salt, saltErr := base64.RawStdEncoding.DecodeString(found[4])
	want, wantErr := base64.RawStdEncoding.DecodeString(found[5])
	// 라이믹스가 만드는 값은 많아야 100MB, 20번이다. 잘못된 값이 서버의 메모리를 다 쓰지 못하게 한다.
	if saltErr != nil || wantErr != nil || memory < 8 || memory > 128<<10 || rounds < 1 || rounds > 20 || threads < 1 || threads > 16 || len(want) < 16 || len(want) > 64 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, uint32(rounds), uint32(memory), uint8(threads), uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func matchPBKDF2(found []string, password string) bool {
	digest := map[string]func() hash.Hash{"sha1": sha1.New, "sha256": sha256.New, "sha512": sha512.New}[found[1]]
	rounds, _ := strconv.Atoi(found[2])
	want, err := base64.StdEncoding.DecodeString(found[4])
	if err != nil || rounds < 1 || rounds > 5_000_000 || len(want) < 16 || len(want) > 64 {
		return false
	}
	got, err := pbkdf2.Key(digest, password, []byte(found[3]), rounds, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

const portableDigits = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// portableHash는 워드프레스 등에서 쓰던 phpass의 $P$ 해시를 만든다.
func portableHash(stored string, password string) string {
	power := strings.IndexByte(portableDigits, stored[3])
	if power < 7 || power > 22 {
		return ""
	}
	digest := md5.Sum([]byte(stored[4:12] + password))
	for range 1 << power {
		digest = md5.Sum(append(digest[:], password...))
	}
	var out strings.Builder
	for i := 0; i < len(digest); i += 3 {
		value, bytes := uint(digest[i]), 1
		for next := 1; next < 3 && i+next < len(digest); next++ {
			value |= uint(digest[i+next]) << (8 * next)
			bytes++
		}
		for range bytes + 1 {
			out.WriteByte(portableDigits[value&0x3f])
			value >>= 6
		}
	}
	return stored[:12] + out.String()
}

var unsafeBoardID = regexp.MustCompile(`[^A-Za-z0-9_]`)

// ImportedBoardID는 라이믹스의 게시판 주소를 NUBO에서 쓸 수 있는 이름으로 바꾼다. 옮길 때와 옛 주소를 찾을 때 같은 값이 나와야 한다.
func ImportedBoardID(mid string) string {
	id := unsafeBoardID.ReplaceAllString(mid, "_")
	return id[:min(30, len(id))]
}
