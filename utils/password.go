package utils

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Only accept the parameters we issue. Never allocate memory based on a stored cost.
const passwordPrefix = "$argon2id$v=19$m=19456,t=2,p=1$"

// Bound Argon2 working memory across simultaneous login and registration requests.
var passwordSlots = make(chan struct{}, 4)

var errPasswordFormat = errors.New("invalid password hash format")

func passwordKey(pass string, salt []byte) []byte {
	passwordSlots <- struct{}{}
	defer func() { <-passwordSlots }()
	return argon2.IDKey([]byte(pass), salt, 2, 19*1024, 1, 32)
}

func PasswordHash(pass string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	encode := base64.RawStdEncoding.EncodeToString
	return passwordPrefix + encode(salt) + "$" + encode(passwordKey(pass, salt)), nil
}

func PasswordNeedsUpgrade(digest string) bool {
	return !strings.HasPrefix(digest, passwordPrefix)
}

func PasswordVerify(digest, pass string) (bool, error) {
	if PasswordNeedsUpgrade(digest) {
		return verifyLegacyPassword(digest, pass)
	}
	s, k, ok := strings.Cut(strings.TrimPrefix(digest, passwordPrefix), "$")
	if !ok || len(s) != 22 || len(k) != 43 {
		return false, errPasswordFormat
	}
	decode := base64.RawStdEncoding.Strict().DecodeString
	salt, err := decode(s)
	if err != nil || len(salt) != 16 {
		return false, errPasswordFormat
	}
	key, err := decode(k)
	if err != nil || len(key) != 32 {
		return false, errPasswordFormat
	}
	return subtle.ConstantTimeCompare(passwordKey(pass, salt), key) == 1, nil
}

// Read-only compatibility for pre-Argon2 accounts. The old writer generated
// 1..19 doublings. Stream the repeated first block instead of allocating it.
func verifyLegacyPassword(digest, pass string) (bool, error) {
	const local = "ahfw*&TGdsfnbi*^Wt"
	parts := strings.Split(digest, "$")
	if len(parts) != 4 || len(parts[0]) == 0 || len(parts[0]) > 132 || len(parts[2]) != 56 || len(parts[3]) != 64 {
		return false, errPasswordFormat
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil || n < 1 || n > 19 || strconv.Itoa(n) != parts[1] {
		return false, errPasswordFormat
	}
	secret, salt := parts[0], parts[3]
	input := secret + pass + salt + secret + pass + salt + pass + pass + salt
	value := local
	start := sha512.New()
	for range 501 {
		start.Write([]byte(input + value))
		value = hex.EncodeToString(start.Sum(nil))
	}
	middle := sha256.New()
	block := []byte(value)
	for range 1 << (n + 1) {
		middle.Write(block)
	}
	middle.Write([]byte(secret))
	value = hex.EncodeToString(middle.Sum(nil))
	for range 500 {
		middle.Write([]byte(value + secret))
		value = hex.EncodeToString(middle.Sum(nil))
	}
	check := sha256.Sum224([]byte(value + local))
	return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(check[:])), []byte(parts[2])) == 1, nil
}
