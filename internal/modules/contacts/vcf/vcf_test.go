package vcf_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/vcf"
)

const team = "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:bob-1\r\nFN:Bob Martin\r\nTEL;TYPE=CELL:+33 6 12 34 56 78\r\nCATEGORIES:Team\r\nEND:VCARD\r\n" +
	"BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Ann Lee\r\nEMAIL:ann@lee.test\r\nEND:VCARD\r\n" +
	"BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Broken\r\n" // never closed

const family = "BEGIN:VCARD\nVERSION:4.0\nUID:carl-3\nFN:Carl Diaz\nEND:VCARD\n" +
	"BEGIN:VCARD\nVERSION:4.0\nUID:fam\nKIND:group\nFN:Family\nMEMBER:urn:uuid:carl-3\nEND:VCARD\n"

type world struct {
	dir     string
	allowed []string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir := t.TempDir()
	w := &world{dir: dir, allowed: []string{filepath.Join(dir, "Contacts")}}
	w.write(t, "Contacts/team.vcf", team)
	w.write(t, "Contacts/family.VCF", family)
	w.write(t, "Contacts/notes.txt", "not a card")
	w.write(t, "Contacts/.hidden.vcf", team)
	w.write(t, "Contacts/old/2025.vcf", family)
	w.write(t, "Elsewhere/secret.vcf", team)
	return w
}

func (w *world) write(t *testing.T, rel, content string) {
	t.Helper()
	p := filepath.Join(w.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (w *world) guard() (*fsguard.Guard, error) { return fsguard.New(w.allowed, nil) }

func (w *world) config(rel string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"path": filepath.Join(w.dir, filepath.FromSlash(rel))})
	return b
}

func (w *world) adapter(t *testing.T, rel string) *vcf.Adapter {
	t.Helper()
	a, err := vcf.New(contacts.Account{ID: "local", Kind: contacts.KindVCF, Config: w.config(rel)}, w.guard)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func names(page contacts.Page) string {
	var out []string
	for _, c := range page.Contacts {
		out = append(out, contacts.Name(c))
	}
	return strings.Join(out, ", ")
}

func TestAFileIsReadItsBrokenCardSkipped(t *testing.T) {
	w := newWorld(t)
	a := w.adapter(t, "Contacts/team.vcf")
	ctx := context.Background()
	page, err := a.List(ctx, contacts.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if names(page) != "Ann Lee, Bob Martin" {
		t.Fatalf("listed %q", names(page))
	}
	for _, c := range page.Contacts {
		got, err := a.Get(ctx, c.ID)
		if err != nil || got.DisplayName != c.DisplayName || got.Version != c.Version || got.Version == "" {
			t.Errorf("get %+v: %+v %v", c, got, err)
		}
	}
	if page, _ := a.List(ctx, contacts.Query{Group: "Team"}); names(page) != "Bob Martin" {
		t.Errorf("by category %q", names(page))
	}
}

func TestAFolderIsReadNotItsSubfolders(t *testing.T) {
	w := newWorld(t)
	a := w.adapter(t, "Contacts")
	ctx := context.Background()
	page, err := a.List(ctx, contacts.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if names(page) != "Ann Lee, Bob Martin, Carl Diaz" {
		t.Fatalf("listed %q", names(page))
	}
	groups, err := a.Groups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0] != (contacts.Group{ID: "fam", Name: "Family"}) || groups[1] != (contacts.Group{ID: "Team", Name: "Team"}) {
		t.Errorf("groups %+v", groups)
	}
	if page, _ := a.List(ctx, contacts.Query{Group: "fam"}); names(page) != "Carl Diaz" {
		t.Errorf("by group card %q", names(page))
	}
}

func TestAFileEditedSinceIsSeenAtTheNextCall(t *testing.T) {
	w := newWorld(t)
	a := w.adapter(t, "Contacts/team.vcf")
	ctx := context.Background()
	page, _ := a.List(ctx, contacts.Query{Text: "bob"})
	before := page.Contacts[0]
	w.write(t, "Contacts/team.vcf", strings.Replace(team, "FN:Bob Martin", "FN:Robert Martin", 1))
	got, err := a.Get(ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DisplayName != "Robert Martin" || got.Version == before.Version {
		t.Errorf("reread %+v, before %+v", got, before)
	}
	// A card without UID is named by its index: another card before it
	// makes the old id name nothing, or another card.
	page, _ = a.List(ctx, contacts.Query{Text: "ann"})
	ann := page.Contacts[0]
	w.write(t, "Contacts/team.vcf", "BEGIN:VCARD\nVERSION:3.0\nFN:New\nEND:VCARD\n"+team)
	if got, err := a.Get(ctx, ann.ID); err == nil && got.DisplayName == "Ann Lee" {
		t.Errorf("an index id survived a card added before it: %+v", got)
	}
}

func TestDuplicateUIDsAreToldApart(t *testing.T) {
	w := newWorld(t)
	card := "BEGIN:VCARD\nVERSION:3.0\nUID:same\nFN:%s\nEND:VCARD\n"
	w.write(t, "Contacts/dup.vcf", strings.ReplaceAll(card, "%s", "One")+strings.ReplaceAll(card, "%s", "Two"))
	a := w.adapter(t, "Contacts/dup.vcf")
	page, err := a.List(context.Background(), contacts.Query{})
	if err != nil || len(page.Contacts) != 2 || page.Contacts[0].ID == page.Contacts[1].ID {
		t.Fatalf("listed %+v %v", page, err)
	}
	for _, c := range page.Contacts {
		if got, err := a.Get(context.Background(), c.ID); err != nil || got.DisplayName != c.DisplayName {
			t.Errorf("get %s: %+v %v", c.DisplayName, got, err)
		}
	}
}

func TestPathsOutsideTheAllowedFoldersAreRefused(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	check := vcf.Check(w.guard)
	if err := check(ctx, contacts.ConnectRequest{Config: w.config("Contacts/team.vcf")}); err != nil {
		t.Fatalf("allowed: %v", err)
	}
	if err := check(ctx, contacts.ConnectRequest{AccountID: "x", Config: w.config("Elsewhere/secret.vcf")}); !errors.Is(err, contacts.ErrPathNotAllowed) {
		t.Fatalf("elsewhere: %v", err)
	}
	if err := check(ctx, contacts.ConnectRequest{Config: json.RawMessage(`{"path":" "}`)}); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Fatalf("no path: %v", err)
	}
	if err := vcf.Check(nil)(ctx, contacts.ConnectRequest{Config: w.config("Contacts")}); !errors.Is(err, contacts.ErrPathNotAllowed) {
		t.Fatalf("no guard: %v", err)
	}
	if err := vcf.Check(func() (*fsguard.Guard, error) { return nil, errors.New("broken") })(ctx, contacts.ConnectRequest{Config: w.config("Contacts")}); !errors.Is(err, contacts.ErrPathNotAllowed) {
		t.Fatalf("broken guard: %v", err)
	}
	a := w.adapter(t, "Contacts")
	w.allowed = []string{filepath.Join(w.dir, "Elsewhere")}
	if _, err := a.List(ctx, contacts.Query{}); !errors.Is(err, contacts.ErrPathNotAllowed) {
		t.Fatalf("no longer allowed: %v", err)
	}
	if code := contacts.ErrorCode("local", contacts.ErrPathNotAllowed); code == nil || code.Code != "contacts.path_not_allowed" || code.Params["account"] != "local" {
		t.Errorf("code %+v", code)
	}
	// A link out of the allowed folder is left out.
	w.allowed = []string{filepath.Join(w.dir, "Contacts")}
	if err := os.Symlink(filepath.Join(w.dir, "Elsewhere", "secret.vcf"), filepath.Join(w.dir, "Contacts", "link.vcf")); err == nil {
		if page, err := a.List(ctx, contacts.Query{}); err != nil || names(page) != "Ann Lee, Bob Martin, Carl Diaz" {
			t.Errorf("with a link out: %q %v", names(page), err)
		}
	}
}

func TestErrors(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if _, err := vcf.New(contacts.Account{Config: json.RawMessage(`{`)}, w.guard); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("bad config: %v", err)
	}
	missing := w.adapter(t, "Contacts/missing.vcf")
	if _, err := missing.Groups(ctx); !errors.Is(err, contacts.ErrUnreachable) {
		t.Errorf("missing file: %v", err)
	}
	a := w.adapter(t, "Contacts")
	for name, id := range map[string]contacts.ContactID{
		"garbage": "!!",
		"bad key": mustID(t, "team.vcf", "x"),
		"unknown": mustID(t, "team.vcf", "u:nobody"),
		"no file": mustID(t, "gone.vcf", "i:0"),
	} {
		if _, err := a.Get(ctx, id); !errors.Is(err, contacts.ErrContactNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := a.List(cancelled, contacts.Query{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if _, err := w.adapter(t, "Contacts").Get(cancelled, mustID(t, "team.vcf", "u:bob-1")); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled get: %v", err)
	}
}

func mustID(t *testing.T, parts ...string) contacts.ContactID {
	t.Helper()
	id, err := contacts.EncodeID(1, parts...)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// A card without UID is found by its index only while it is the same card.
func TestAnIndexRefNeverResolvesToAnotherCard(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	a := w.adapter(t, "Contacts/team.vcf")
	page, _ := a.List(ctx, contacts.Query{Text: "ann"})
	if len(page.Contacts) != 1 {
		t.Fatalf("ann %+v", page)
	}
	ann := page.Contacts[0].ID
	if c, err := a.Get(ctx, ann); err != nil || c.DisplayName != "Ann Lee" {
		t.Fatalf("get %+v %v", c, err)
	}
	// Another card without UID now at Ann's index.
	w.write(t, "Contacts/team.vcf", strings.Replace(team, "FN:Ann Lee\r\nEMAIL:ann@lee.test", "FN:Zoe Stranger\r\nEMAIL:zoe@x.test", 1))
	if c, err := a.Get(ctx, ann); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("another card at the index: %+v %v", c, err)
	}
}

func TestTheFilesOfAFolderAreCapped(t *testing.T) {
	w := newWorld(t)
	dir := filepath.Join(w.dir, "Contacts", "many")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	card := "BEGIN:VCARD\r\nVERSION:4.0\r\nFN:P\r\nEND:VCARD\r\n"
	for i := 0; i <= vcf.MaxFiles; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("p%04d.vcf", i)), []byte(card), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	page, err := w.adapter(t, "Contacts/many").List(context.Background(), contacts.Query{})
	if err != nil || !page.Truncated {
		t.Fatalf("truncated %v %v", page.Truncated, err)
	}
	if err := os.Remove(filepath.Join(dir, "p0000.vcf")); err != nil {
		t.Fatal(err)
	}
	if page, err := w.adapter(t, "Contacts/many").List(context.Background(), contacts.Query{}); err != nil || page.Truncated {
		t.Errorf("exactly MaxFiles files: %v %v", page.Truncated, err)
	}
}
