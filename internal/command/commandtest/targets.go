package commandtest

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Targeted is a spy handler that tells what its calls touch
// (command.Targeter, ADR 0079): the "path" argument as a folder, the
// "account" one as an account, the "to" list as recipients, each kind
// declared only when the argument is there. Err, if set, refuses every
// call's targets.
type Targeted struct {
	*Handler
	Err error
}

var _ command.Targeter = Targeted{}

// TargetKinds implements command.Targeter: every kind.
func (h Targeted) TargetKinds() []command.TargetKind {
	return []command.TargetKind{command.TargetFolders, command.TargetAccounts, command.TargetRecipients}
}

// Targets implements command.Targeter.
func (h Targeted) Targets(_ context.Context, args json.RawMessage) (ports.Targets, error) {
	if h.Err != nil {
		return ports.Targets{}, h.Err
	}
	var in struct {
		Path    *string  `json:"path"`
		Account *string  `json:"account"`
		To      []string `json:"to"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", h.Name, command.ErrInvalidArgs)
	}
	var t ports.Targets
	if in.Path != nil {
		t.Folders = []string{*in.Path}
	}
	if in.Account != nil {
		t.Accounts = []string{*in.Account}
	}
	if in.To != nil {
		t.Recipients = in.To
	}
	return t, nil
}
