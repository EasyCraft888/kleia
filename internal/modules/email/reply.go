package email

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ReplyLookupTimeout bounds the one read of the original's headers that
// email.send makes, before the approval, for a reply (ADR 0026).
const ReplyLookupTimeout = 15 * time.Second

// MaxReferences is the most ids a reply's References header holds: the
// first of the thread and the most recent ones.
const MaxReferences = 20

// MaxMessageIDLength bounds a message id, angle brackets included. Folded
// at its spaces, a header of such ids keeps every line under the 998
// octets of RFC 5322 §2.1.1.
const MaxMessageIDLength = 250

// The approval details of a reply: the original's sender (its display
// name, else its address), subject and date (RFC 3339, UTC). They are plain
// text, cleaned (detailText), shown and never journaled.
const (
	DetailReplyFrom    = "replyFrom"
	DetailReplySubject = "replySubject"
	DetailReplyDate    = "replyDate"
)

// maxDetailRunes bounds one approval detail of a reply.
const maxDetailRunes = 200

// Errors of replying.
var (
	// ErrCannotReply: the original has no valid Message-ID; the reply is
	// refused rather than sent out of its thread.
	ErrCannotReply = errors.New("email: the message cannot be replied to: it has no valid Message-ID")
	// ErrThreadReserved: the model set thread, which the assistant fills in.
	ErrThreadReserved = errors.New("email: thread is filled in by the assistant from inReplyTo; never set it")
	// ErrReplyAccount: the reply names another account than the original's.
	ErrReplyAccount = errors.New("email: a reply leaves from the account of the message it answers; omit account")
	// ErrInvalidThread: the approved threading does not match inReplyTo, or
	// holds an id of an invalid form.
	ErrInvalidThread = errors.New("email: invalid thread")
)

// messageIDRe is a message id as a reply writes it: "<left@right>", in
// printable ASCII, with no "<", ">" or space, and no "@" on the left.
var messageIDRe = regexp.MustCompile(`^<[!-;=?A-~]+@[!-;=?-~]+>$`)

// ValidMessageID tells whether id is a message id a reply may write in its
// headers: of the form of messageIDRe, at most MaxMessageIDLength octets.
// It never holds a line break.
func ValidMessageID(id string) bool {
	return len(id) <= MaxMessageIDLength && messageIDRe.MatchString(id)
}

// validIDs keeps the ids of a valid form, in order.
func validIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if ValidMessageID(id) {
			out = append(out, id)
		}
	}
	return out
}

// replyThread is the threading of a reply to h (RFC 5322 §3.6.4):
// In-Reply-To is the original's Message-ID; References the original's
// References, else its In-Reply-To when it names a single id, then its
// Message-ID, each id once, and at most MaxReferences: the first and the
// most recent. Ids of an invalid form are dropped; an original without a
// valid Message-ID cannot be replied to.
func replyThread(h Headers) (inReplyTo string, refs []string, err error) {
	if !ValidMessageID(h.MessageID) {
		return "", nil, ErrCannotReply
	}
	parent := validIDs(h.References)
	if len(parent) == 0 {
		if ids := validIDs(h.InReplyTo); len(ids) == 1 {
			parent = ids
		}
	}
	seen := map[string]bool{h.MessageID: true}
	for _, id := range parent {
		if !seen[id] {
			seen[id] = true
			refs = append(refs, id)
		}
	}
	refs = append(refs, h.MessageID)
	if len(refs) > MaxReferences {
		refs = append(refs[:1], refs[len(refs)-(MaxReferences-1):]...)
	}
	return h.MessageID, refs, nil
}

// replySubject is the subject prefixed with "Re: ", unless it already
// starts with "Re:", in any case, after any leading white space.
func replySubject(subject string) string {
	if head := strings.TrimLeftFunc(subject, unicode.IsSpace); len(head) >= 3 && strings.EqualFold(head[:3], "re:") {
		return subject
	}
	return "Re: " + subject
}

// replyDetails are the approval details of a reply to h, cleaned.
func replyDetails(h Headers) map[string]string {
	from := h.From.Name
	if strings.TrimSpace(from) == "" {
		from = h.From.Email
	}
	date := ""
	if !h.Date.IsZero() {
		date = h.Date.UTC().Format(time.RFC3339)
	}
	return map[string]string{
		DetailReplyFrom:    detailText(from),
		DetailReplySubject: detailText(h.Subject),
		DetailReplyDate:    date,
	}
}

// detailText is external text made safe to show on one line: valid UTF-8,
// C0 and C1 controls and the line and paragraph separators (U+2028,
// U+2029) turned into spaces, the bidi marks, overrides and isolates
// (U+200E, U+200F, U+061C, U+202A–U+202E, U+2066–U+2069) removed, spaces
// collapsed, at most maxDetailRunes runes.
func detailText(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20, r >= 0x7f && r <= 0x9f, r == 0x2028, r == 0x2029:
			return ' '
		case r == 0x200e, r == 0x200f, r == 0x061c, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxDetailRunes {
		s = string([]rune(s)[:maxDetailRunes])
	}
	return s
}
