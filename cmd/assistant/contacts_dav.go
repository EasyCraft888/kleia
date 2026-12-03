package main

import (
	"context"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/carddav"
	"github.com/easycraft/kleia/internal/modules/contacts/vcf"
	"github.com/easycraft/kleia/internal/ports"
)

// withCardDAVAndVCF adds the kinds a user adds by hand to the contacts
// module (ADR 0081, § CardDAV and .vcf): carddav, over HTTPS only, its
// password in the keychain; vcf, read-only (no editor), its path checked
// against the allowed folders of the current settings and the protected
// zones, when saved and on every read.
func withCardDAVAndVCF(d contacts.Deps, settings func() ports.Settings, secrets ports.Secrets, protected []string) contacts.Deps {
	if d.Check == nil {
		d.Check = map[string]func(ctx context.Context, r contacts.ConnectRequest) error{}
	}
	openDAV := func(acc contacts.Account) (*carddav.Adapter, error) {
		return carddav.New(acc, secrets) //nolint:wrapcheck // the port's errors
	}
	d.Open[contacts.KindCardDAV] = func(acc contacts.Account) (contacts.ContactBook, error) { return openDAV(acc) }
	d.OpenEditor[contacts.KindCardDAV] = func(acc contacts.Account) (contacts.ContactEditor, error) { return openDAV(acc) }
	d.Connect[contacts.KindCardDAV] = carddav.Connect()
	d.Check[contacts.KindCardDAV] = carddav.Check

	guard := func() (*fsguard.Guard, error) {
		var allowed []string
		if settings != nil {
			allowed = settings().Folders() // the artifacts folder included (ADR 0088)
		}
		return fsguard.New(allowed, protected) //nolint:wrapcheck // classified by the adapter
	}
	d.Open[contacts.KindVCF] = func(acc contacts.Account) (contacts.ContactBook, error) {
		return vcf.New(acc, guard) //nolint:wrapcheck // the port's errors
	}
	d.Check[contacts.KindVCF] = vcf.Check(guard)
	return d
}
