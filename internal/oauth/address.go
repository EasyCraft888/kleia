package oauth

import (
	"net/mail"
	"strings"
)

// MicrosoftAddress is the address of the Microsoft account signed in, as
// Graph's /me reports it: its mail when that is a bare address
// (local@domain), else its user principal name when that is one. ok is
// false when neither is. The email and calendar sign-ins share this rule,
// so that both read the same address of one account.
func MicrosoftAddress(mailAddress, userPrincipalName string) (address string, ok bool) {
	for _, a := range []string{mailAddress, userPrincipalName} {
		if plainAddress(a) {
			return a, true
		}
	}
	return "", false
}

// plainAddress tells whether s is a bare address, local@domain.
func plainAddress(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s && strings.Contains(s, "@")
}
