package mailapp

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/modules/email"
)

// maxPart bounds each part of a message's id: the mailbox's name and the
// app's id of the message.
const maxPart = 512

// maxStoreID bounds a StoreID, the id of a classic Outlook account: far
// longer than an EntryID, since that of a data file holds its path in
// UTF-16 and that of an Exchange mailbox its DN.
const maxStoreID = 4096

// messageRef is what a MessageID holds: the mailbox and the app's id of the
// message in it.
type messageRef struct {
	Mailbox string `json:"m"`
	ID      string `json:"i"`
}

// ids is the form of the message ids of a kind.
type ids interface {
	// encode is the MessageID of a message of the mailbox; false when the
	// app's id cannot be one.
	encode(mailbox, id string) (email.MessageID, bool)
	// decode reads a MessageID back, or fails with ErrInvalidMessageID.
	decode(id email.MessageID) (messageRef, error)
}

// appleIDs: base64url of {m, i}, the mailbox and Mail's id in it.
type appleIDs struct{}

func (appleIDs) encode(mailbox, id string) (email.MessageID, bool) {
	if !valid(mailbox) || !valid(id) {
		return "", false
	}
	data, _ := json.Marshal(messageRef{Mailbox: mailbox, ID: id}) // strings always marshal
	return email.MessageID(base64.RawURLEncoding.EncodeToString(data)), true
}

func (appleIDs) decode(id email.MessageID) (messageRef, error) {
	var r messageRef
	if !unpack(id, &r) || !valid(r.Mailbox) || !valid(r.ID) {
		return messageRef{}, fmt.Errorf("%w: not an app message id", email.ErrInvalidMessageID)
	}
	return r, nil
}

// outlookIDs: base64url of {e}, Outlook's EntryID, which names the message
// in its store whatever its folder.
type outlookIDs struct{}

// entryRef is what a classic Outlook MessageID holds.
type entryRef struct {
	EntryID string `json:"e"`
}

func (outlookIDs) encode(_, id string) (email.MessageID, bool) {
	if !entryID(id) {
		return "", false
	}
	data, _ := json.Marshal(entryRef{EntryID: id}) // a string always marshals
	return email.MessageID(base64.RawURLEncoding.EncodeToString(data)), true
}

func (outlookIDs) decode(id email.MessageID) (messageRef, error) {
	var r entryRef
	if !unpack(id, &r) || !entryID(r.EntryID) {
		return messageRef{}, fmt.Errorf("%w: not an Outlook message id", email.ErrInvalidMessageID)
	}
	return messageRef{ID: r.EntryID}, nil
}

// unpack decodes base64url JSON into v, bounded.
func unpack(id email.MessageID, v any) bool {
	data, err := base64.RawURLEncoding.DecodeString(string(id))
	if err != nil || len(data) > 4*maxPart {
		return false
	}
	return json.Unmarshal(data, v) == nil
}

// valid tells whether s may be a part of a message's id: not empty, not
// over maxPart, no control character.
func valid(s string) bool {
	return s != "" && len(s) <= maxPart && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// entryID tells whether s has the form of an EntryID as Outlook writes it:
// hexadecimal digits, not over maxPart.
func entryID(s string) bool {
	return hex(s, maxPart)
}

// storeID tells whether s has the form of a StoreID as Outlook writes it:
// hexadecimal digits, not over maxStoreID.
func storeID(s string) bool {
	return hex(s, maxStoreID)
}

// hex tells whether s is hexadecimal digits, at least one and at most n.
func hex(s string, n int) bool {
	return s != "" && len(s) <= n && strings.Trim(s, "0123456789abcdefABCDEF") == ""
}
