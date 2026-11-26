package email_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// attachingBox is a mailbox that lists its ids and reads the attachments
// of its messages, over one session when session is set.
type attachingBox struct {
	*listingBox
	parts    map[email.MessageID][]email.AttachmentPart
	data     map[email.MessageID][][]byte
	partsErr map[email.MessageID]error
	asked    []email.MessageID
	sessions int
}

func (b *attachingBox) Attachments(_ context.Context, id email.MessageID) ([]email.AttachmentPart, error) {
	b.asked = append(b.asked, id)
	if err := b.partsErr[id]; err != nil {
		return nil, err
	}
	if _, ok := b.messages[id]; !ok {
		return nil, email.ErrMessageNotFound
	}
	return b.parts[id], nil
}

func (b *attachingBox) ReadAttachment(_ context.Context, id email.MessageID, index int) ([]byte, error) {
	return b.data[id][index-1], nil
}

// sessionAttachingBox reads them over one session.
type sessionAttachingBox struct{ *attachingBox }

func (b sessionAttachingBox) AttachmentSession(_ context.Context, read func(email.AttachmentReader) error) error {
	b.sessions++
	return read(b.attachingBox)
}

func attachingWorld(box email.Mailbox, fake *fakeBox) *email.Feed {
	w := newWorld(map[string]*fakeBox{"work": fake})
	d := w.deps()
	d.Open[email.KindIMAPSMTP] = func(email.Account) (email.Mailbox, error) { return box, nil }
	return email.NewFeed(d)
}

func TestAttachmentRefs(t *testing.T) {
	ref := email.AttachmentRef("work.s1:v1.1.2.SU5CT1g", 3)
	if ref != "work.s1:v1.1.2.SU5CT1g#3" {
		t.Fatal(ref)
	}
	if mail, index, ok := email.SplitAttachmentRef(ref); !ok || mail != "work.s1:v1.1.2.SU5CT1g" || index != 3 {
		t.Errorf("%q %d %v", mail, index, ok)
	}
	for _, ref := range []string{"work:1", "work:1#0", "work:1#", "work:1#x"} {
		if mail, _, ok := email.SplitAttachmentRef(ref); ok || mail != ref {
			t.Errorf("%q is not an attachment's", ref)
		}
	}
}

// A new mail's attachments are asked for once, at the listing, and read
// from the session of the read; an indexed mail's attachments are listed
// from the index, never asked for; a mail left out by the rules is never
// asked for.
func TestFeedListsAndReadsTheAttachments(t *testing.T) {
	march := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	fake := &fakeBox{messages: map[email.MessageID]email.Message{"1": {Subject: "Contract"}, "2": {Subject: "Old"}, "3": {Subject: "Letter"}}}
	box := &attachingBox{
		listingBox: &listingBox{fakeBox: fake, entries: []email.Entry{
			entry("1", "INBOX", "bob@example.test", march), entry("2", "INBOX", "bob@example.test", march),
			entry("3", "INBOX", "letter@news.example", march),
		}},
		parts: map[email.MessageID][]email.AttachmentPart{
			"1": {{Index: 1, Attachment: email.Attachment{Name: "contract.pdf", ContentType: "application/pdf", Size: 9}}},
			"2": {{Index: 1, Attachment: email.Attachment{Name: "old.pdf", Size: 3}}},
			"3": {{Index: 1, Attachment: email.Attachment{Name: "flamingo.pdf", Size: 3}}},
		},
		data: map[email.MessageID][][]byte{"1": {[]byte("%PDF-1.7\n")}, "2": {[]byte("old")}},
	}
	session := sessionAttachingBox{box}
	f := attachingWorld(session, fake)
	src := ports.KnowledgeScopeSource{Kind: "email", Ref: "work", Exclude: []ports.KnowledgeRule{{Dimension: "sender", Value: "@news.example"}}}
	indexed := []ports.KnowledgeSource{
		{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: "work:2"}},
		{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: "work:2#1"}},
	}
	got, err := f.List(context.Background(), []ports.KnowledgeScopeSource{src}, indexed)
	if err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, it := range got.Items {
		refs = append(refs, it.Ref)
		if it.Meta.Account != "work" || it.Meta.Sender != "bob@example.test" {
			t.Errorf("meta %+v", it.Meta)
		}
		// An attachment is attached to its mail: the progress counts mails.
		if _, _, attachment := email.SplitAttachmentRef(it.Ref); it.Attached != attachment {
			t.Errorf("%s attached %v", it.Ref, it.Attached)
		}
	}
	if !slices.Equal(refs, []string{"work:1", "work:1#1", "work:2", "work:2#1"}) || !slices.Equal(box.asked, []email.MessageID{"1"}) || box.sessions != 1 {
		t.Fatalf("items %v, asked %v, %d sessions", refs, box.asked, box.sessions)
	}

	docs := map[string]ports.KnowledgeDocument{}
	failures, err := f.Read(context.Background(), []string{"work:1#1", "work:2#1", "work:2#7"}, func(ref string, s []ports.KnowledgeSection) error {
		docs[ref] = *s[0].Document
		data, err := s[0].Document.Bytes(context.Background())
		if err != nil {
			return err
		}
		docs[ref+" bytes"] = ports.KnowledgeDocument{Name: string(data)}
		return nil
	})
	if err != nil || len(failures) != 0 {
		t.Fatalf("%v %+v", err, failures)
	}
	if d := docs["work:1#1"]; d.Name != "contract.pdf" || d.MediaType != "application/pdf" || d.Size != 9 || docs["work:1#1 bytes"].Name != "%PDF-1.7\n" {
		t.Errorf("document %+v", docs)
	}
	// work:1 from the listing; work:2, indexed, asked for at the read; its
	// attachment 7 is gone.
	if !slices.Equal(box.asked, []email.MessageID{"1", "2"}) || docs["work:2#1 bytes"].Name != "old" || len(docs) != 4 {
		t.Errorf("asked %v, docs %+v", box.asked, docs)
	}
}

// The account's failure while its attachments are listed fails the
// account; a mail gone meanwhile lists none.
func TestFeedAttachmentFailures(t *testing.T) {
	march := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	fake := &fakeBox{messages: map[email.MessageID]email.Message{"1": {Subject: "Contract"}}}
	box := &attachingBox{
		listingBox: &listingBox{fakeBox: fake, entries: []email.Entry{entry("1", "INBOX", "bob@example.test", march), entry("2", "INBOX", "bob@example.test", march)}},
		partsErr:   map[email.MessageID]error{},
	}
	f := attachingWorld(box, fake)
	src := ports.KnowledgeScopeSource{Kind: "email", Ref: "work"}
	got, err := f.List(context.Background(), []ports.KnowledgeScopeSource{src}, nil)
	if err != nil || len(got.Items) != 2 || len(got.Failures) != 0 {
		t.Fatalf("%v %+v", err, got)
	}
	box.partsErr["1"] = email.ErrAuthFailed
	got, err = f.List(context.Background(), []ports.KnowledgeScopeSource{src}, nil)
	if err != nil || len(got.Items) != 0 || len(got.Failures) != 1 {
		t.Fatalf("%v %+v", err, got)
	}
	// Read: the account fails, the indexer is never called.
	failures, err := f.Read(context.Background(), []string{"work:1#1"}, func(string, []ports.KnowledgeSection) error {
		return errors.New("called")
	})
	if err != nil || len(failures) != 1 {
		t.Errorf("%v %+v", err, failures)
	}
	// A mail gone since: nothing to read.
	delete(box.partsErr, "1")
	failures, err = f.Read(context.Background(), []string{"work:2#1"}, func(string, []ports.KnowledgeSection) error {
		return errors.New("called")
	})
	if err != nil || len(failures) != 0 {
		t.Errorf("%v %+v", err, failures)
	}
}

// indexOf is the index a pass leaves, as the indexer writes it: each item
// handed is stored at once.
type indexOf map[string]bool

func (x indexOf) sources() []ports.KnowledgeSource {
	var out []ports.KnowledgeSource
	for ref := range x {
		out = append(out, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: ref}})
	}
	return out
}

func refsOf(items []ports.KnowledgeItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Ref)
	}
	return out
}

func readListed(t *testing.T, f *email.Feed, l ports.KnowledgeListing, x indexOf, stopAt string) ([]ports.KnowledgeFeedFailure, error) {
	t.Helper()
	var refs []string
	for _, it := range l.Items {
		if !x[it.Ref] {
			refs = append(refs, it.Ref)
		}
	}
	stop := errors.New("pass stopped")
	failures, err := f.Read(context.Background(), refs, func(ref string, _ []ports.KnowledgeSection) error {
		if ref == stopAt {
			return stop
		}
		x[ref] = true
		return nil
	})
	if errors.Is(err, stop) {
		return failures, nil
	}
	return failures, err
}

// A pass stopped right after a mail's attachments, before the mail, or an
// account that fails reading the mail, leaves its attachments recorded:
// the next pass lists the mail again, each attachment once, and the mail
// in the index always has its attachments.
func TestAttachmentsAreRecordedBeforeTheirMail(t *testing.T) {
	march := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	newBox := func() (*attachingBox, *email.Feed) {
		fake := &fakeBox{messages: map[email.MessageID]email.Message{"1": {Subject: "Contract"}}}
		box := &attachingBox{
			listingBox: &listingBox{fakeBox: fake, entries: []email.Entry{entry("1", "INBOX", "bob@example.test", march)}},
			parts: map[email.MessageID][]email.AttachmentPart{"1": {
				{Index: 1, Attachment: email.Attachment{Name: "a.pdf"}}, {Index: 2, Attachment: email.Attachment{Name: "b.pdf"}},
			}},
			data: map[email.MessageID][][]byte{"1": {[]byte("a"), []byte("b")}},
		}
		return box, attachingWorld(sessionAttachingBox{box}, fake)
	}
	src := []ports.KnowledgeScopeSource{{Kind: "email", Ref: "work"}}
	want := []string{"work:1", "work:1#1", "work:1#2"}

	// Stopped when the mail itself comes, its attachments stored.
	_, f := newBox()
	x := indexOf{}
	l, err := f.List(context.Background(), src, nil)
	if err != nil || !slices.Equal(refsOf(l.Items), want) {
		t.Fatalf("%v %v", err, refsOf(l.Items))
	}
	if _, err := readListed(t, f, l, x, "work:1"); err != nil || len(x) != 2 || !x["work:1#1"] || !x["work:1#2"] {
		t.Fatalf("%v, index %v", err, x)
	}
	// The restart: listed once each, the attachments up to date.
	l, err = f.List(context.Background(), src, x.sources())
	if err != nil || !slices.Equal(refsOf(l.Items), want) {
		t.Fatalf("%v, listed again %v", err, refsOf(l.Items))
	}
	if _, err := readListed(t, f, l, x, ""); err != nil || len(x) != 3 {
		t.Fatalf("%v, index %v", err, x)
	}

	// The account fails reading the mail, after its attachments.
	box, f := newBox()
	x = indexOf{}
	l, _ = f.List(context.Background(), src, nil)
	box.err = email.ErrAuthFailed // Get fails, the attachments still read
	failures, err := readListed(t, f, l, x, "")
	if err != nil || len(failures) != 1 || x["work:1"] || len(x) != 2 {
		t.Fatalf("%v %+v, index %v", err, failures, x)
	}
	box.err = nil
	l, err = f.List(context.Background(), src, x.sources())
	if err != nil || !slices.Equal(refsOf(l.Items), want) {
		t.Fatalf("%v, listed again %v", err, refsOf(l.Items))
	}
	if _, err := readListed(t, f, l, x, ""); err != nil || len(x) != 3 {
		t.Fatalf("%v, index %v", err, x)
	}
}

// An error that does not say the mail is gone fails the account at the
// listing: its mail held, never listed without its attachments.
func TestAnUnclassifiedAttachmentErrorFailsTheAccount(t *testing.T) {
	march := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	fake := &fakeBox{messages: map[email.MessageID]email.Message{"1": {Subject: "Contract"}}}
	box := &attachingBox{
		listingBox: &listingBox{fakeBox: fake, entries: []email.Entry{entry("1", "INBOX", "bob@example.test", march)}},
		partsErr:   map[email.MessageID]error{"1": errors.New("gmail: 400 bad request")},
	}
	f := attachingWorld(box, fake)
	indexed := []ports.KnowledgeSource{{KnowledgeRef: ports.KnowledgeRef{Kind: "email", Ref: "work:0"}}}
	got, err := f.List(context.Background(), []ports.KnowledgeScopeSource{{Kind: "email", Ref: "work"}}, indexed)
	if err != nil || len(got.Items) != 0 || len(got.Failures) != 1 || !slices.Equal(got.Held, []string{"work:0"}) {
		t.Errorf("%v %+v", err, got)
	}
	failures, err := f.Read(context.Background(), []string{"work:1#1"}, func(string, []ports.KnowledgeSection) error { return errors.New("called") })
	if err != nil || len(failures) != 1 {
		t.Errorf("read: %v %+v", err, failures)
	}
}
