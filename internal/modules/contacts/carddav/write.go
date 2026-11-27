package carddav

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	govcard "github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/vcard"
)

// Create implements contacts.ContactEditor: a new vCard 4.0 resource
// <uuid>.vcf in the account's address book, never overwriting one
// (If-None-Match: *).
func (a *Adapter) Create(ctx context.Context, d contacts.Draft) (contacts.ContactID, error) {
	c, book, err := a.book(ctx)
	if err != nil {
		return "", err
	}
	if book.ReadOnly {
		return "", fmt.Errorf("carddav: %w", contacts.ErrReadOnly)
	}
	id, err := newUUID()
	if err != nil {
		return "", err
	}
	uid := "urn:uuid:" + id
	card, err := vcard.NewCard(d, uid, a.o.now())
	if err != nil {
		return "", err //nolint:wrapcheck // the port's errors
	}
	href := strings.TrimSuffix(book.Path, "/") + "/" + id + ".vcf"
	if _, err := c.PutAddressObject(ctx, href, card, &carddav.PutAddressObjectOptions{IfNoneMatch: "*"}); err != nil {
		return "", classify(err)
	}
	return contacts.EncodeID(idVersion, href, uid) //nolint:wrapcheck // the port's errors
}

// newUUID is a random (version 4) UUID.
func newUUID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("carddav: uid: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

// Update implements contacts.ContactEditor: the card read whole, unchanged
// since version, the fields of p changed in it (its vCard version and the
// other properties kept), written back with If-Match on its ETag. No
// version is a contact that cannot be proved unchanged:
// contacts.ErrContactChanged. A read the server answered without ETag is
// written with If-Match on version.
func (a *Adapter) Update(ctx context.Context, id contacts.ContactID, p contacts.Patch, version string) error {
	r, _, book, obj, raw, err := a.object(ctx, id)
	if err != nil {
		return err
	}
	if book.ReadOnly {
		return fmt.Errorf("carddav: %w", contacts.ErrReadOnly)
	}
	if version == "" || (obj.ETag != "" && obj.ETag != version) {
		return fmt.Errorf("carddav: %w", contacts.ErrContactChanged)
	}
	card, err := vcard.Edit(raw, p, a.o.now())
	if err != nil {
		return err //nolint:wrapcheck // the port's errors
	}
	return a.put(ctx, r.href, card, match(version))
}

// put writes card at href, If-Match ifMatch. A redirection is an error
// (see httpClient): never a write that seems to succeed.
func (a *Adapter) put(ctx context.Context, href string, card []byte, ifMatch webdav.ConditionalMatch) error {
	u, hc, err := a.resolve(href)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(card))
	if err != nil {
		return fmt.Errorf("carddav: %w: %w", contacts.ErrContactNotFound, err)
	}
	req.Header.Set("Content-Type", govcard.MIMEType)
	req.Header.Set("If-Match", string(ifMatch))
	resp, err := hc.Do(req)
	if err != nil {
		return classify(err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	return nil
}

// match is the If-Match of an ETag: a weak one (W/"…", see weakETags) as
// it is, a strong one quoted.
func match(etag string) webdav.ConditionalMatch {
	if strings.HasPrefix(etag, `W/"`) {
		return webdav.ConditionalMatch(etag)
	}
	return webdav.ConditionalMatch(strconv.Quote(etag))
}
