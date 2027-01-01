package utils

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// MatchPassword는 저장된 해시와 입력한 비밀번호가 맞는지 확인한다.
// TSBOARD 시절의 SHA-256 해시이면 legacy가 true이므로 bcrypt로 옮겨야 한다.
func MatchPassword(storedHash string, password string) (matched bool, legacy bool) {
	if password == "" {
		return false, false
	}
	if len(storedHash) == 60 && strings.HasPrefix(storedHash, "$2") {
		return bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(password)) == nil, false
	}
	if len(storedHash) == sha256.Size*2 {
		digest := sha256.Sum256([]byte(password))
		same := subtle.ConstantTimeCompare([]byte(hex.EncodeToString(digest[:])), []byte(storedHash)) == 1
		return same, same
	}
	same := matchGnuboardPassword(storedHash, password) || matchRhymixPassword(storedHash, password) || matchWordPressPassword(storedHash, password)
	return same, same
}
