package ports_test

import (
	"encoding/json"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// TestCloneCopiesAccounts: a clone shares neither the accounts map nor an
// account's configuration with the original.
func TestCloneCopiesAccounts(t *testing.T) {
	orig := ports.Settings{Modules: map[string]ports.ModuleConfig{
		"email": {Enabled: true, Accounts: map[string]ports.AccountConfig{
			"work": {Kind: "imap_smtp", Config: json.RawMessage(`{"username":"a"}`)},
		}},
	}}
	c := orig.Clone()
	c.Modules["email"].Accounts["work"].Config[2] = 'X'
	c.Modules["email"].Accounts["home"] = ports.AccountConfig{Kind: "imap_smtp"}

	got := orig.Modules["email"].Accounts
	if len(got) != 1 {
		t.Errorf("the original has %d accounts, want 1", len(got))
	}
	if string(got["work"].Config) != `{"username":"a"}` {
		t.Errorf("the original account config changed: %s", got["work"].Config)
	}
	if orig.Clone().Modules["email"].Accounts["work"].Kind != "imap_smtp" {
		t.Error("the clone lost the account kind")
	}
}

// TestCloneCopiesIncognito: the switches are values, a clone is independent.
func TestCloneCopiesIncognito(t *testing.T) {
	orig := ports.Settings{Incognito: ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}}
	c := orig.Clone()
	c.Incognito.Logs = false
	if !orig.Incognito.Logs || c.Incognito == orig.Incognito {
		t.Errorf("original %+v clone %+v", orig.Incognito, c.Incognito)
	}
}

// TestZeroCapabilityChoiceIsLocal: with no provider chosen, a capability
// runs on the built-in local provider (ADR 0057).
func TestZeroCapabilityChoiceIsLocal(t *testing.T) {
	if !(ports.CapabilityChoice{}).Local() {
		t.Fatal("the zero CapabilityChoice must be local")
	}
	if !(ports.CapabilityChoice{Model: "small"}).Local() {
		t.Fatal("a model without a provider must be local")
	}
}

// TestCapabilityChoiceWithProviderIsNotLocal: a chosen provider, even one
// the user marked local, is not the built-in local provider.
func TestCapabilityChoiceWithProviderIsNotLocal(t *testing.T) {
	c := ports.CapabilityChoice{Provider: "openai", Model: "whisper-1"}
	if c.Local() {
		t.Fatal("a CapabilityChoice with a provider must not be local")
	}
}
