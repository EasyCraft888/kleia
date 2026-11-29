package email

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// The email tools tell the accounts their calls use, and email.send its
// recipients (ADR 0079). An account the call cannot use is still told: Run
// refuses it all the same.
var (
	_ command.Targeter = listTool{}
	_ command.Targeter = searchTool{}
	_ command.Targeter = readTool{}
	_ command.Targeter = sendTool{}
)

// accountKinds: reading the mail is bounded by accounts.
var accountKinds = []command.TargetKind{command.TargetAccounts}

// TargetKinds implements command.Targeter.
func (t listTool) TargetKinds() []command.TargetKind { return accountKinds }

// TargetKinds implements command.Targeter.
func (t searchTool) TargetKinds() []command.TargetKind { return accountKinds }

// TargetKinds implements command.Targeter.
func (t readTool) TargetKinds() []command.TargetKind { return accountKinds }

// TargetKinds implements command.Targeter: sending is bounded by accounts
// and recipients, and by the folders of its attachments (ADR 0085).
func (t sendTool) TargetKinds() []command.TargetKind {
	return []command.TargetKind{command.TargetAccounts, command.TargetRecipients, command.TargetFolders}
}

// Targets implements command.Targeter: the account named, or every
// enabled account.
func (t listTool) Targets(_ context.Context, args json.RawMessage) (ports.Targets, error) {
	return t.in.listingTargets(ToolList, args)
}

// Targets implements command.Targeter, as for email.list.
func (t searchTool) Targets(_ context.Context, args json.RawMessage) (ports.Targets, error) {
	return t.in.listingTargets(ToolSearch, args)
}

func (in *Inbox) listingTargets(tool string, args json.RawMessage) (ports.Targets, error) {
	var q struct {
		Account string `json:"account"`
	}
	if err := json.Unmarshal(args, &q); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", tool, command.ErrInvalidArgs)
	}
	if q.Account != "" {
		return ports.Targets{Accounts: []string{q.Account}}, nil
	}
	ids := []string{}
	all, err := in.accounts()
	if err == nil {
		for _, a := range all {
			ids = append(ids, a.id)
		}
	}
	return ports.Targets{Accounts: ids}, nil
}

// Targets implements command.Targeter: the account of the message read. An
// invalid reference names none, and Run refuses it.
func (t readTool) Targets(_ context.Context, args json.RawMessage) (ports.Targets, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", ToolRead, command.ErrInvalidArgs)
	}
	ids := []string{}
	if account, _, _, err := ParseRef(in.ID); err == nil {
		ids = append(ids, account)
	}
	return ports.Targets{Accounts: ids}, nil
}

// Targets implements command.Targeter: the sending account, as Prepare
// filled it in (the only enabled account when the call names none), every
// to, cc and bcc address, and the path of every attachment, resolved by the
// files tools' guard (as written when it cannot be).
func (t sendTool) Targets(ctx context.Context, args json.RawMessage) (ports.Targets, error) {
	var in sendArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", ToolSend, command.ErrInvalidArgs)
	}
	ids := []string{}
	if a, err := t.in.sendingAccount(in.Account); err == nil {
		ids = append(ids, a.id)
	} else if in.Account != "" {
		ids = append(ids, in.Account)
	}
	recipients := make([]string, 0, len(in.To)+len(in.Cc)+len(in.Bcc))
	for _, list := range [][]string{in.To, in.Cc, in.Bcc} {
		recipients = append(recipients, list...)
	}
	return ports.Targets{Accounts: ids, Recipients: recipients, Folders: t.in.attachmentTargets(ctx, in.Attachments)}, nil
}

// attachmentTargets are the paths of the attachments, resolved as Run
// resolves them; nil without attachments.
func (in *Inbox) attachmentTargets(ctx context.Context, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	var g *fsguard.Guard
	if in.deps.Guard != nil {
		g, _ = in.deps.Guard(ctx) // unreadable folders: Run refuses anyway
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		resolved := p
		if g != nil {
			if r, err := g.Resolve(p); err == nil {
				resolved = r
			}
		}
		out = append(out, resolved)
	}
	return out
}
