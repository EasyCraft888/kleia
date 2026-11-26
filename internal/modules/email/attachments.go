package email

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// The attachments of the indexed mail (E24-6, ADR 0068 § Attachments):
// each attachment of a mail the email sources keep is an item of the feed
// of its own, its reference the mail's then "#" and its rank in the mail,
// its metadata the mail's. The feed hands its bytes to the indexer, which
// reads its text as it reads a document of an indexed folder.

// AttachmentReader is a Mailbox that reads the attachments of its
// messages, for the index. An inline part (an image of the HTML body) is
// not an attachment.
type AttachmentReader interface {
	// Attachments describes the attachments of a message, by the ID a
	// listing returned, in the order of the message, without their bytes.
	Attachments(ctx context.Context, id MessageID) ([]AttachmentPart, error)
	// ReadAttachment reads the decoded bytes of the attachment of a
	// message at its 1-based index, and only them: never the whole
	// message.
	ReadAttachment(ctx context.Context, id MessageID, index int) ([]byte, error)
}

// AttachmentSession is an AttachmentReader that reads over one connection:
// it logs in once, then read reads through r until it returns. An error of
// the connection fails the session; an error of read is returned as it is.
type AttachmentSession interface {
	AttachmentSession(ctx context.Context, read func(r AttachmentReader) error) error
}

// AttachmentPart is an attachment of a message: its 1-based rank among
// the attachments of the message, and what it is. Size is its decoded size
// as estimated from what the server announces (three quarters of a
// base64 part), before any download.
type AttachmentPart struct {
	Index int
	Attachment
}

// AttachmentRef is the reference of the attachment of a mail at index, in
// the index: the mail's reference, "#" and the index.
func AttachmentRef(mailRef string, index int) string {
	return mailRef + "#" + strconv.Itoa(index)
}

// attachmentSuffix ends the reference of an attachment.
var attachmentSuffix = regexp.MustCompile(`#([1-9][0-9]*)$`)

// SplitAttachmentRef is the reference of the mail of an attachment's
// reference, and the attachment's index; false for a mail's reference.
func SplitAttachmentRef(ref string) (mailRef string, index int, ok bool) {
	m := attachmentSuffix.FindStringSubmatch(ref)
	if m == nil {
		return ref, 0, false
	}
	index, err := strconv.Atoi(m[1])
	if err != nil {
		return ref, 0, false
	}
	return strings.TrimSuffix(ref, m[0]), index, true
}

// attachmentCache keeps the attachments the listing described, for the
// read of the same pass: a new mail's attachments are asked for once.
type attachmentCache struct {
	mu    sync.Mutex
	parts map[string]AttachmentPart // by reference
}

func (c *attachmentCache) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.parts = map[string]AttachmentPart{}
}

func (c *attachmentCache) put(ref string, p AttachmentPart) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.parts == nil {
		c.parts = map[string]AttachmentPart{}
	}
	c.parts[ref] = p
}

func (c *attachmentCache) get(ref string) (AttachmentPart, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.parts[ref]
	return p, ok
}

// withAttachments runs fn with the attachment reader of mb, over one
// session when it offers one; not at all when mb reads no attachment.
func withAttachments(ctx context.Context, mb Mailbox, fn func(AttachmentReader) error) error {
	if s, ok := mb.(AttachmentSession); ok {
		return s.AttachmentSession(ctx, fn) //nolint:wrapcheck // the port's errors, wrapped by the adapter
	}
	r, ok := mb.(AttachmentReader)
	if !ok {
		return nil
	}
	return fn(r)
}

// listAttachments adds to the mail items of one account the items of their
// attachments: those indexed with their mail when the mail is indexed (an
// attachment of a mail never changes), else those the mailbox describes,
// which the read of the pass finds in the cache; what a pass stopped
// before the mail left of them is listed once, as described. A mailbox
// that reads no attachment lists none; an error that does not say the
// mail is gone fails the account, its mail held.
func (f *Feed) listAttachments(ctx context.Context, a account, mb Mailbox, mails []ports.KnowledgeItem, indexed []ports.KnowledgeSource) ([]ports.KnowledgeItem, error) {
	known := map[string]bool{}
	byMail := map[string][]string{}
	for _, s := range indexed {
		if mail, _, ok := SplitAttachmentRef(s.Ref); ok {
			byMail[mail] = append(byMail[mail], s.Ref)
		} else {
			known[s.Ref] = true
		}
	}
	var fresh []ports.KnowledgeItem
	for _, m := range mails {
		if !known[m.Ref] {
			fresh = append(fresh, m)
		}
	}
	described := map[string][]AttachmentPart{}
	if len(fresh) > 0 {
		err := withAttachments(ctx, mb, func(r AttachmentReader) error {
			for _, m := range fresh {
				_, _, id, _ := ParseRef(m.Ref)
				parts, err := r.Attachments(ctx, id)
				if err != nil {
					if ctx.Err() != nil || !gone(a.id, err) {
						return err //nolint:wrapcheck // the port's errors, wrapped by the adapter
					}
					continue // gone since the listing: the next pass forgets it
				}
				described[m.Ref] = parts
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	out := make([]ports.KnowledgeItem, 0, len(mails))
	for _, m := range mails {
		out = append(out, m)
		if known[m.Ref] {
			for _, ref := range byMail[m.Ref] {
				out = append(out, ports.KnowledgeItem{Ref: ref, Meta: m.Meta, Attached: true})
			}
			continue
		}
		for _, p := range described[m.Ref] {
			ref := AttachmentRef(m.Ref, p.Index)
			f.attachments.put(ref, p)
			out = append(out, ports.KnowledgeItem{Ref: ref, Meta: m.Meta, Attached: true})
		}
	}
	return out, nil
}

// handAttachments hands each the attachments of refs, of the account a,
// as documents read through r: the indexer asks for their bytes when they
// are within its limits. An attachment gone since the listing is skipped;
// an error that does not say its mail is gone fails the account.
func (f *Feed) handAttachments(ctx context.Context, a account, r AttachmentReader, refs []string, each func(ref string, sections []ports.KnowledgeSection) error) error {
	described := map[MessageID][]AttachmentPart{}
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return err //nolint:wrapcheck // the pass's own cancellation
		}
		mail, index, _ := SplitAttachmentRef(ref)
		_, _, id, _ := ParseRef(mail)
		part, ok := f.attachments.get(ref)
		if !ok {
			parts, found := described[id]
			if !found {
				var err error
				if parts, err = r.Attachments(ctx, id); err != nil {
					if ctx.Err() != nil || !gone(a.id, err) {
						return err //nolint:wrapcheck // the port's errors, wrapped by the adapter
					}
					slog.Warn("email: an attachment is not indexed", "account", a.id, "code", itemCode(a.id, err))
				}
				described[id] = parts
			}
			i := slices.IndexFunc(parts, func(p AttachmentPart) bool { return p.Index == index })
			if i < 0 {
				continue
			}
			part = parts[i]
		}
		doc := &ports.KnowledgeDocument{
			Name: part.Name, MediaType: part.ContentType, Size: part.Size,
			Bytes: func(ctx context.Context) ([]byte, error) { return r.ReadAttachment(ctx, id, part.Index) },
		}
		if err := each(ref, []ports.KnowledgeSection{{Document: doc}}); err != nil {
			return readStop{err: err}
		}
	}
	return nil
}
