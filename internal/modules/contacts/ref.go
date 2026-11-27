package contacts

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// MaxIDLength bounds a ContactID, encoded (ADR 0081, § References).
const MaxIDLength = 512

// ErrInvalidRef is a reference that is not "<account>[.<stamp>]:<id>".
var ErrInvalidRef = errors.New("contacts: invalid reference")

// Ref is the reference of a contact across accounts (ADR 0019):
// "<account>.<stamp>:<id>" for an account that carries a stamp,
// "<account>:<id>" for one written by hand.
func Ref(account, stamp string, id ContactID) string {
	return GroupRef(account, stamp, string(id))
}

// GroupRef is the reference of a group across accounts:
// "<account>[.<stamp>]:<group id>", the group id as the source gives it.
func GroupRef(account, stamp, group string) string {
	if stamp != "" {
		account += "." + stamp
	}
	return account + ":" + group
}

// ParseRef splits a contact reference on its first ":", then the part
// before it on its first ".": the id is the adapter's, opaque, and never
// parsed here.
func ParseRef(ref string) (account, stamp string, id ContactID, err error) {
	account, stamp, rest, err := ParseGroupRef(ref)
	return account, stamp, ContactID(rest), err
}

// ParseGroupRef splits a group reference as ParseRef does.
func ParseGroupRef(ref string) (account, stamp, group string, err error) {
	head, rest, ok := strings.Cut(ref, ":")
	if !ok || head == "" || rest == "" {
		return "", "", "", ErrInvalidRef
	}
	account, stamp, _ = strings.Cut(head, ".")
	if account == "" {
		return "", "", "", ErrInvalidRef
	}
	return account, stamp, rest, nil
}

// EncodeID is the opaque id an adapter gives a contact (ADR 0081, §
// References): version, then parts joined by NUL bytes, in base64url
// without padding. A part holding a NUL byte, or an id longer than
// MaxIDLength, is ErrInvalidContact: the adapter never hands it out.
func EncodeID(version byte, parts ...string) (ContactID, error) {
	var b bytes.Buffer
	b.WriteByte(version)
	for i, p := range parts {
		if strings.ContainsRune(p, 0) {
			return "", fmt.Errorf("%w: a part of its id holds a NUL byte", ErrInvalidContact)
		}
		if i > 0 {
			b.WriteByte(0)
		}
		b.WriteString(p)
	}
	id := base64.RawURLEncoding.EncodeToString(b.Bytes())
	if len(id) > MaxIDLength {
		return "", fmt.Errorf("%w: its id is longer than %d bytes", ErrInvalidContact, MaxIDLength)
	}
	return ContactID(id), nil
}

// DecodeID reads an id EncodeID wrote with version, as n parts, none
// empty. Anything else, another version included, is ErrContactNotFound:
// an id the adapter did not hand out names no contact.
func DecodeID(id ContactID, version byte, n int) ([]string, error) {
	if len(id) == 0 || len(id) > MaxIDLength {
		return nil, ErrContactNotFound
	}
	raw, err := base64.RawURLEncoding.DecodeString(string(id))
	if err != nil || len(raw) == 0 || raw[0] != version {
		return nil, ErrContactNotFound
	}
	parts := strings.Split(string(raw[1:]), "\x00")
	if len(parts) != n {
		return nil, ErrContactNotFound
	}
	for _, p := range parts {
		if p == "" {
			return nil, ErrContactNotFound
		}
	}
	return parts, nil
}
