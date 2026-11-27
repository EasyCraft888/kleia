package main

import (
	"context"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/knowledge"
)

// contactResolver resolves the contacts and groups the email rules of the
// scopes name to their addresses, over the contacts directory (ADR 0081):
// the knowledge module never imports the contacts module.
type contactResolver struct{ dir *contacts.Directory }

var _ knowledge.ContactResolver = contactResolver{}

func (r contactResolver) Addresses(ctx context.Context, ref string) ([]string, error) {
	return r.dir.Addresses(ctx, ref) //nolint:wrapcheck // the contacts sentinels, read as "does not resolve"
}

// GroupAddresses are the addresses of the group's contacts; a group of
// more than contacts.MaxRead contacts stands for those read.
func (r contactResolver) GroupAddresses(ctx context.Context, ref string) ([]string, error) {
	addresses, _, err := r.dir.GroupAddresses(ctx, ref)
	return addresses, err //nolint:wrapcheck // the contacts sentinels, read as "does not resolve"
}
