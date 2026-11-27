// Package vcf is the adapter of local vCard files: a contacts.ContactBook
// over one .vcf file, or over the *.vcf files of a folder, not of its
// subfolders (ADR 0081, § CardDAV and .vcf), through the vCard mapping of
// contacts/vcard.
//
// The path is checked by fsguard, as the files module checks its own: when
// the settings save the account (Check) and on every read, each file of a
// folder included, so that a folder no longer allowed, or a link out of
// it, is contacts.ErrPathNotAllowed. The files are read again on every
// call: "watched" means no more, there is no filesystem watcher. A card
// that does not parse is skipped and counted in the log, never its
// content. The kind is read-only: it has no editor. A contact's opaque id
// is its file's name and its UID, or its index in the file and the digest
// of its text when it has none (EncodeID, version 1): a card that moved or
// changed since is then not found, never another one. Its version is the
// digest of the card's text.
package vcf

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/vcard"
)

// idVersion is the version byte of the adapter's contact ids.
const idVersion = 1

// MaxFileSize bounds one .vcf file read; MaxFiles the files of a folder.
const (
	MaxFileSize = 64 << 20
	MaxFiles    = 1000
)

// The two forms of the key of a card in its file.
const (
	keyUID   = "u:"
	keyIndex = "i:"
)

// Guard is the path guard of the current settings: their allowed folders,
// the application's protected zones.
type Guard func() (*fsguard.Guard, error)

type config struct {
	Path string `json:"path"`
}

func decodeConfig(raw json.RawMessage) (config, error) {
	var c config
	if err := json.Unmarshal(raw, &c); err != nil || strings.TrimSpace(c.Path) == "" {
		return config{}, fmt.Errorf("%w: no path", contacts.ErrInvalidAccount)
	}
	return c, nil
}

// checkPath resolves p through the guard, for reading.
func checkPath(guard Guard, p string) (string, error) {
	if guard == nil {
		return "", fmt.Errorf("vcf: %w: no guard", contacts.ErrPathNotAllowed)
	}
	g, err := guard()
	if err != nil {
		return "", fmt.Errorf("vcf: %w: %w", contacts.ErrPathNotAllowed, err)
	}
	resolved, err := g.Check(p, fsguard.Read)
	if err != nil {
		return "", fmt.Errorf("vcf: %w: %w", contacts.ErrPathNotAllowed, err)
	}
	return resolved, nil
}

// Check is the check of a vcf account at save (contacts.Deps.Check): its
// path is in an allowed folder, out of the protected zones. It reads no
// file.
func Check(guard Guard) func(context.Context, contacts.ConnectRequest) error {
	return func(_ context.Context, r contacts.ConnectRequest) error {
		c, err := decodeConfig(r.Config)
		if err != nil {
			return err
		}
		_, err = checkPath(guard, c.Path)
		return err
	}
}

// Adapter is the contacts of one vcf account.
type Adapter struct {
	account string
	path    string
	guard   Guard
}

var _ contacts.ContactBook = (*Adapter)(nil)

// New is the adapter of acc.
func New(acc contacts.Account, guard Guard) (*Adapter, error) {
	c, err := decodeConfig(acc.Config)
	if err != nil {
		return nil, err
	}
	return &Adapter{account: acc.ID, path: c.Path, guard: guard}, nil
}

// source is one .vcf file of the account.
type source struct {
	name, path string
}

// sources are the account's files, checked: the file, a regular one (a
// FIFO or a device would block the read), or the first MaxFiles *.vcf
// regular files of the folder, sorted by name (capped tells there were
// more).
func (a *Adapter) sources() ([]source, bool, error) {
	resolved, err := checkPath(a.guard, a.path)
	if err != nil {
		return nil, false, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, false, fmt.Errorf("vcf: %w: %w", contacts.ErrUnreachable, err)
	}
	if !info.IsDir() {
		if !info.Mode().IsRegular() {
			return nil, false, fmt.Errorf("vcf: %w: not a regular file", contacts.ErrUnreachable)
		}
		return []source{{name: filepath.Base(resolved), path: resolved}}, false, nil
	}
	entries, err := os.ReadDir(resolved)
	if err != nil {
		return nil, false, fmt.Errorf("vcf: %w: %w", contacts.ErrUnreachable, err)
	}
	var out []source
	for _, e := range entries {
		if !strings.EqualFold(filepath.Ext(e.Name()), ".vcf") || e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p, err := checkPath(a.guard, filepath.Join(resolved, e.Name()))
		if err != nil {
			continue // a link out of the allowed folders is left out
		}
		if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
			continue
		}
		if len(out) == MaxFiles {
			return out, true, nil
		}
		out = append(out, source{name: e.Name(), path: p})
	}
	return out, false, nil
}

// read is the cards of every file, at most contacts.MaxRead (capped tells
// there were more). The cards that do not parse are counted in the log.
func (a *Adapter) read(ctx context.Context) ([]vcard.Entry, bool, error) {
	all, capped, err := a.sources()
	if err != nil {
		return nil, false, err
	}
	var out []vcard.Entry
	seen := map[contacts.ContactID]bool{}
	skipped := 0
	for _, s := range all {
		if err := ctx.Err(); err != nil {
			return nil, false, fmt.Errorf("vcf: %w", err)
		}
		blocks, n, err := parseFile(s)
		if err != nil {
			return nil, false, err
		}
		skipped += n
		for _, b := range blocks {
			if len(out) == contacts.MaxRead {
				capped = true
				break
			}
			id, err := cardID(s.name, b, seen)
			if err != nil {
				skipped++
				continue
			}
			seen[id] = true
			out = append(out, vcard.Entry{ID: id, Version: b.Digest, Card: b.Card})
		}
	}
	if skipped > 0 {
		slog.Warn("contacts cards skipped", "module", contacts.ID, "account", a.account, "kind", contacts.KindVCF, "skipped", skipped)
	}
	return out, capped, nil
}

// cardID is the id of a card of the file name: by its UID, or by its
// index and its digest when it has none, or when another card of the file
// has the same.
func cardID(name string, b vcard.Block, seen map[contacts.ContactID]bool) (contacts.ContactID, error) {
	if uid := vcard.UID(b.Card); uid != "" {
		if id, err := contacts.EncodeID(idVersion, name, keyUID+uid); err == nil && !seen[id] {
			return id, nil
		}
	}
	return contacts.EncodeID(idVersion, name, keyIndex+strconv.Itoa(b.Index)+":"+b.Digest) //nolint:wrapcheck // the port's errors
}

// parseFile reads one file, bounded.
func parseFile(s source) ([]vcard.Block, int, error) {
	f, err := os.Open(s.path)
	if err != nil {
		return nil, 0, fmt.Errorf("vcf: %w: %w", contacts.ErrUnreachable, err)
	}
	defer func() { _ = f.Close() }()
	blocks, skipped, err := vcard.Parse(io.LimitReader(f, MaxFileSize))
	if err != nil {
		return nil, 0, fmt.Errorf("vcf: %w: %w", contacts.ErrUnreachable, err)
	}
	return blocks, skipped, nil
}

// Groups implements contacts.ContactBook: the categories of the cards and
// the group cards of the files.
func (a *Adapter) Groups(ctx context.Context) ([]contacts.Group, error) {
	entries, _, err := a.read(ctx)
	if err != nil {
		return nil, err
	}
	_, groups := vcard.Read(entries)
	return groups, nil
}

// List implements contacts.ContactBook: every file read again, then
// filtered by contacts.Select.
func (a *Adapter) List(ctx context.Context, q contacts.Query) (contacts.Page, error) {
	entries, capped, err := a.read(ctx)
	if err != nil {
		return contacts.Page{}, err
	}
	people, _ := vcard.Read(entries)
	return contacts.Select(people, q, capped), nil
}

// Get implements contacts.ContactBook: the files read again, the contact
// found by its id, its groups those of the files.
func (a *Adapter) Get(ctx context.Context, id contacts.ContactID) (contacts.Contact, error) {
	parts, err := contacts.DecodeID(id, idVersion, 2)
	if err != nil {
		return contacts.Contact{}, err //nolint:wrapcheck // the port's errors
	}
	if !strings.HasPrefix(parts[1], keyUID) && !strings.HasPrefix(parts[1], keyIndex) {
		return contacts.Contact{}, contacts.ErrContactNotFound
	}
	entries, _, err := a.read(ctx)
	if err != nil {
		return contacts.Contact{}, err
	}
	people, _ := vcard.Read(entries)
	for _, c := range people {
		if c.ID == id {
			return c, nil
		}
	}
	return contacts.Contact{}, contacts.ErrContactNotFound
}
