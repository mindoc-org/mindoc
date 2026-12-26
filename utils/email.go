package utils

import (
	"net/mail"
	"regexp"

	"github.com/mindoc-org/mindoc/conf"
)

var accountEmail = regexp.MustCompile(conf.RegexpEmail)

// ValidEmail accepts a single bare mailbox, without comments or a display name.
func ValidEmail(email string) bool {
	if !accountEmail.MatchString(email) {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email
}
