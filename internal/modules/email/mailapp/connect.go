package mailapp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Connect is the connect step of an account of a mail app from the
// settings (ADR 0028): it asks the app for its accounts, which the first
// time makes the OS ask the user whether Kleia may control the app, and
// returns one identity per account with an address: its first, and the
// app's id of the account. There is no secret; nothing is stored here.
func Connect(b Bridge, kind string) email.ConnectFunc {
	return func(ctx context.Context, _ string, _ email.Account, _ ports.Secrets) ([]module.Identity, error) {
		s, ok := kinds[kind]
		if !ok || b == nil {
			return nil, fmt.Errorf("%w: no mail app for the kind %q", email.ErrInvalidAccount, kind)
		}
		all, err := accounts(ctx, app{b: b, s: s})
		if err != nil {
			return nil, err
		}
		var out []module.Identity
		for _, a := range all {
			address := firstAddress(a.Addresses)
			if !s.account(a.ID) || address == "" {
				continue
			}
			id, _ := json.Marshal(a.ID)      // a string always marshals
			addr, _ := json.Marshal(address) // a string always marshals
			out = append(out, module.Identity{
				Address: address,
				Config:  map[string]json.RawMessage{"appAccount": id, "address": addr},
			})
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("%w: the mail app holds no account with an address", ErrAppAccountMissing)
		}
		return out, nil
	}
}

func firstAddress(list []string) string {
	for _, a := range list {
		if plainAddress(a) {
			return a
		}
	}
	return ""
}
