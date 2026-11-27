package carddav

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/emersion/go-webdav/carddav"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/module"
)

// Connect is the connect step of a carddav account (ADR 0028): the URL
// checked, the server signed in with the typed password, its address books
// found; one identity per address book that can be written (every address
// book when none can), to choose the account's from. It stores nothing:
// the password is saved as typed.
func Connect(opts ...Option) contacts.ConnectFunc {
	return func(ctx context.Context, r contacts.ConnectRequest) ([]module.Identity, error) {
		if err := Check(ctx, r); err != nil {
			return nil, err
		}
		acc := contacts.Account{ID: r.AccountID, Kind: contacts.KindCardDAV, Config: r.Config}
		a, err := New(acc, r.Secrets, opts...)
		if err != nil {
			return nil, err
		}
		_, books, err := a.dial(ctx)
		if err != nil {
			return nil, classify(err)
		}
		writable := make([]carddav.AddressBook, 0, len(books))
		for _, b := range books {
			if !b.ReadOnly {
				writable = append(writable, b)
			}
		}
		if len(writable) == 0 {
			writable = books
		}
		if len(writable) == 0 {
			return nil, fmt.Errorf("%w: the server has no address book", contacts.ErrInvalidAccount)
		}
		sort.SliceStable(writable, func(i, j int) bool { return bookName(writable[i]) < bookName(writable[j]) })
		names := map[string]int{}
		for _, b := range writable {
			names[bookName(b)]++
		}
		out := make([]module.Identity, 0, len(writable))
		for _, b := range writable {
			p, err := json.Marshal(b.Path)
			if err != nil {
				return nil, fmt.Errorf("carddav: %w", err)
			}
			label := bookName(b)
			if names[label] > 1 {
				label += " (" + b.Path + ")"
			}
			out = append(out, module.Identity{Address: label, Config: map[string]json.RawMessage{"addressBook": p}})
		}
		return out, nil
	}
}

// bookName is an address book's display name, else the last part of its
// path.
func bookName(b carddav.AddressBook) string {
	if b.Name != "" {
		return b.Name
	}
	return path.Base(strings.TrimSuffix(b.Path, "/"))
}
