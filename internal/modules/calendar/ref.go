package calendar

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// MaxIDLength bounds an EventID, encoded (ADR 0080, § References).
const MaxIDLength = 512

// ErrInvalidRef is a reference that is not "<account>[.<stamp>]:<opaque>".
var ErrInvalidRef = errors.New("calendar: invalid event reference")

// Ref is the reference of an event across accounts (ADR 0019):
// "<account>.<stamp>:<id>" for an account that carries a stamp,
// "<account>:<id>" for one written by hand.
func Ref(account, stamp string, id EventID) string {
	if stamp != "" {
		account += "." + stamp
	}
	return account + ":" + string(id)
}

// ParseRef splits a reference on its first ":", then the part before it on
// its first ".": the id is the adapter's, opaque, and never parsed here.
func ParseRef(ref string) (account, stamp string, id EventID, err error) {
	head, rest, ok := strings.Cut(ref, ":")
	if !ok || head == "" || rest == "" {
		return "", "", "", ErrInvalidRef
	}
	account, stamp, _ = strings.Cut(head, ".")
	if account == "" {
		return "", "", "", ErrInvalidRef
	}
	return account, stamp, EventID(rest), nil
}

// EncodeID is the opaque id an adapter gives an event (ADR 0080, §
// References): version, then parts joined by NUL bytes, in base64url
// without padding. A part holding a NUL byte, or an id longer than
// MaxIDLength, is ErrInvalidEvent: the adapter never hands it out.
func EncodeID(version byte, parts ...string) (EventID, error) {
	var b bytes.Buffer
	b.WriteByte(version)
	for i, p := range parts {
		if strings.ContainsRune(p, 0) {
			return "", fmt.Errorf("%w: a part of its id holds a NUL byte", ErrInvalidEvent)
		}
		if i > 0 {
			b.WriteByte(0)
		}
		b.WriteString(p)
	}
	id := base64.RawURLEncoding.EncodeToString(b.Bytes())
	if len(id) > MaxIDLength {
		return "", fmt.Errorf("%w: its id is longer than %d bytes", ErrInvalidEvent, MaxIDLength)
	}
	return EventID(id), nil
}

// DecodeID reads an id EncodeID wrote with version, as n parts. Anything
// else, another version included, is ErrEventNotFound: an id the adapter
// did not hand out names no event.
func DecodeID(id EventID, version byte, n int) ([]string, error) {
	if len(id) == 0 || len(id) > MaxIDLength {
		return nil, ErrEventNotFound
	}
	raw, err := base64.RawURLEncoding.DecodeString(string(id))
	if err != nil || len(raw) == 0 || raw[0] != version {
		return nil, ErrEventNotFound
	}
	parts := strings.Split(string(raw[1:]), "\x00")
	if len(parts) != n {
		return nil, ErrEventNotFound
	}
	return parts, nil
}
