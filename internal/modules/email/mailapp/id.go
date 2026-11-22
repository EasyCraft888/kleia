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

// messageRef is what a MessageID holds: the mailbox and the app's id of the
// message in it.
type messageRef struct {
	Mailbox string `json:"m"`
	ID      string `json:"i"`
}

// encodeID is the MessageID of a message: base64url of {m, i}.
func encodeID(mailbox, id string) email.MessageID {
	data, _ := json.Marshal(messageRef{Mailbox: mailbox, ID: id}) // strings always marshal
	return email.MessageID(base64.RawURLEncoding.EncodeToString(data))
}

// decodeID reads a MessageID back; one that does not decode, or holds an
// empty, overlong or control-laden part, is ErrInvalidMessageID.
func decodeID(id email.MessageID) (messageRef, error) {
	data, err := base64.RawURLEncoding.DecodeString(string(id))
	if err != nil || len(data) > 4*maxPart {
		return messageRef{}, fmt.Errorf("%w: not an app message id", email.ErrInvalidMessageID)
	}
	var r messageRef
	if err := json.Unmarshal(data, &r); err != nil || !valid(r.Mailbox) || !valid(r.ID) {
		return messageRef{}, fmt.Errorf("%w: not an app message id", email.ErrInvalidMessageID)
	}
	return r, nil
}

// valid tells whether s may be a part of a message's id: not empty, not
// over maxPart, no control character.
func valid(s string) bool {
	return s != "" && len(s) <= maxPart && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}
