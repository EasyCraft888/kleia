package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

func emailTargeter(t *testing.T, d email.Deps, name string) command.Targeter {
	t.Helper()
	for _, h := range email.Tools(d) {
		if h.Spec().Name == name {
			tg, ok := h.(command.Targeter)
			if !ok {
				t.Fatalf("%s does not tell its targets", name)
			}
			return tg
		}
	}
	t.Fatalf("no tool %s", name)
	return nil
}

// TestEmailTargets: every email tool tells the accounts it uses, the
// default one resolved, and email.send its recipients (ADR 0079).
func TestEmailTargets(t *testing.T) {
	two := newSendWorld("home", "work").deps()
	one := newSendWorld("work").deps()
	ref := email.Ref("work", "", "v1.7:9.SU5CT1g")
	cases := []struct {
		name       string
		deps       email.Deps
		tool, args string
		accounts   []string
		recipients []string
	}{
		{"list, an account", two, email.ToolList, `{"account":"home"}`, []string{"home"}, nil},
		{"list, every account", two, email.ToolList, `{}`, []string{"home", "work"}, nil},
		{"search, every account", two, email.ToolSearch, `{"text":"x"}`, []string{"home", "work"}, nil},
		{"read, the message's account", two, email.ToolRead, `{"id":"` + ref + `"}`, []string{"work"}, nil},
		{"read, an invalid reference", two, email.ToolRead, `{"id":"nope"}`, []string{}, nil},
		{"send, the only account", one, email.ToolSend, `{"to":["a@x.org"],"cc":["b@y.org"],"bcc":["c@z.org"],"subject":"s","body":"b"}`,
			[]string{"work"}, []string{"a@x.org", "b@y.org", "c@z.org"}},
		{"send, an account named", two, email.ToolSend, `{"account":"home","to":["a@x.org"],"subject":"s","body":"b"}`, []string{"home"}, []string{"a@x.org"}},
		{"send, an unknown account", two, email.ToolSend, `{"account":"gone","to":[],"subject":"s","body":"b"}`, []string{"gone"}, []string{}},
		{"send, several accounts, none named", two, email.ToolSend, `{"to":["a@x.org"],"subject":"s","body":"b"}`, []string{}, []string{"a@x.org"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := emailTargeter(t, c.deps, c.tool).Targets(context.Background(), json.RawMessage(c.args))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Accounts, c.accounts) || got.Accounts == nil || got.Folders != nil {
				t.Errorf("accounts %q (folders %q), want %q", got.Accounts, got.Folders, c.accounts)
			}
			if !slices.Equal(got.Recipients, c.recipients) || (c.recipients == nil) != (got.Recipients == nil) {
				t.Errorf("recipients %q, want %q", got.Recipients, c.recipients)
			}
		})
	}
	none := newSendWorld()
	none.disabled = true
	got, err := emailTargeter(t, none.deps(), email.ToolList).Targets(context.Background(), json.RawMessage(`{}`))
	if err != nil || got.Accounts == nil || len(got.Accounts) != 0 {
		t.Errorf("no account: %+v, %v", got, err)
	}
	for _, tool := range []string{email.ToolList, email.ToolSearch, email.ToolRead, email.ToolSend} {
		if _, err := emailTargeter(t, two, tool).Targets(context.Background(), json.RawMessage(`[`)); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%s: %v", tool, err)
		}
	}
}

// TestSendConstrainedByRecipients: through the core, an email to a domain
// the rule allows asks for the policy, another one is refused.
func TestSendConstrainedByRecipients(t *testing.T) {
	w := newSendWorld("work")
	h, _ := sendTool(t, w.deps())
	rule := ports.PermissionRule{Pattern: email.ToolSend, Level: ports.LevelConfirm,
		Constraints: &ports.Constraints{Recipients: []string{"@x.org"}, Outside: ports.LevelForbidden}}
	res := runConstrained(t, h, rule, `{"to":["a@X.org"],"subject":"s","body":"b"}`)
	if res.Status != command.StatusSuccess {
		t.Fatalf("inside: %+v", res)
	}
	res = runConstrained(t, h, rule, `{"to":["a@x.org"],"bcc":["spy@y.org"],"subject":"s","body":"b"}`)
	if res.Status != command.StatusForbidden {
		t.Fatalf("outside: %+v", res)
	}
	if len(w.sender.drafts) != 1 {
		t.Errorf("%d emails sent, want 1", len(w.sender.drafts))
	}
}

// runConstrained runs h through a core whose only rule is rule, approving
// every request.
func runConstrained(t *testing.T, h command.Handler, rule ports.PermissionRule, args string) command.Result {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{})
	p, err := policy.New([]ports.PermissionRule{rule})
	if err != nil {
		t.Fatal(err)
	}
	env.Core.SetPolicy(p)
	res, err := env.Wrap(t, h).Execute(context.Background(), command.Invocation{}, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	return res
}
