package imap

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/emersion/go-imap/v2"

	"github.com/easycraft/kleia/internal/modules/email"
)

// idVersion prefixes every MessageID this adapter produces. A later format
// gets a new prefix; v1 IDs must stay readable.
const idVersion = "v1"

// messageRef is what a MessageID holds: the mailbox, its UIDVALIDITY when
// the ID was produced, and the message's UID.
type messageRef struct {
	mailbox     string
	uidValidity uint32
	uid         imap.UID
}

// id is "v1.<uidvalidity>.<uid>.<base64url(mailbox)>".
func (r messageRef) id() email.MessageID {
	return email.MessageID(fmt.Sprintf("%s.%d.%d.%s", idVersion, r.uidValidity, r.uid,
		base64.RawURLEncoding.EncodeToString([]byte(r.mailbox))))
}

func parseID(id email.MessageID) (messageRef, error) {
	fields := strings.Split(string(id), ".")
	if len(fields) != 4 || fields[0] != idVersion {
		return messageRef{}, fmt.Errorf("%w: unknown format", email.ErrInvalidMessageID)
	}
	validity, errV := strconv.ParseUint(fields[1], 10, 32)
	uid, errU := strconv.ParseUint(fields[2], 10, 32)
	mailbox, errM := base64.RawURLEncoding.DecodeString(fields[3])
	if errV != nil || errU != nil || errM != nil || validity == 0 || uid == 0 || len(mailbox) == 0 {
		return messageRef{}, fmt.Errorf("%w: malformed", email.ErrInvalidMessageID)
	}
	return messageRef{mailbox: string(mailbox), uidValidity: uint32(validity), uid: imap.UID(uid)}, nil
}
