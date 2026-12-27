package utils

import (
	"strings"
	"testing"
)

func TestPasswordFormats(t *testing.T) {
	const old = "MTIzNDU2Nzg5MA==$1$bf9ce54f09b8fbf9d0b28a52ca04d8b1ce333121856c488c76cea70b$abababababababababababababababababababababababababababababababab"
	if ok, err := PasswordVerify(old, "123456"); err != nil || !ok {
		t.Fatal("cannot verify existing password", err)
	}
	password := strings.Repeat("密", 40)
	first, err := PasswordHash(password)
	if err != nil || !strings.HasPrefix(first, "$argon2id$") {
		t.Fatal("new password format", err)
	}
	second, err := PasswordHash(password)
	if err != nil || first == second {
		t.Fatal("expected independent salts", err)
	}
	if ok, err := PasswordVerify(first, password); !ok || err != nil {
		t.Fatal("password rejected", err)
	}
	for _, bad := range []string{"", "bad", "$$$", first + "!", strings.Replace(first, "m=19456", "m=0", 1), strings.Replace(old, "$1$", "$9999$", 1)} {
		if ok, _ := PasswordVerify(bad, password); ok {
			t.Fatal("accepted malformed digest")
		}
	}
	for _, digest := range []string{old, first} {
		if ok, err := PasswordVerify(digest, password+"!"); ok || err != nil {
			t.Fatal("password mismatch", err)
		}
	}
}
