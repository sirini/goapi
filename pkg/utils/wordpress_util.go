package utils

import (
	"crypto/hmac"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// 워드프레스 6.8부터 쓰는 형식. SHA-384로 줄인 값을 bcrypt로 바꾸고 앞에 $wp를 붙인다.
var wordpressPattern = regexp.MustCompile(`^\$wp\$2[a-z]\$[0-9]{2}\$[./0-9A-Za-z]{53}$`)

func matchWordPressPassword(stored string, password string) bool {
	password = strings.Trim(password, " \t\n\r\x00\x0b")
	if portablePattern.MatchString(stored) {
		return subtle.ConstantTimeCompare([]byte(portableHash(stored, password)), []byte(stored)) == 1
	}
	if !wordpressPattern.MatchString(stored) {
		return false
	}
	digest := hmac.New(sha512.New384, []byte("wp-sha384"))
	digest.Write([]byte(password))
	return bcrypt.CompareHashAndPassword([]byte(stored[len("$wp"):]), []byte(base64.StdEncoding.EncodeToString(digest.Sum(nil)))) == nil
}
