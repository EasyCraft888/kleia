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

// TestZeroCapabilityChoiceIsNotChosen: with no provider, the capability is
// not configured; a model alone does not make a choice (ADR 0057).
func TestZeroCapabilityChoiceIsNotChosen(t *testing.T) {
	if (ports.CapabilityChoice{}).Chosen() {
		t.Fatal("the zero CapabilityChoice must not be chosen")
	}
	if (ports.CapabilityChoice{Model: "whisper-1"}).Chosen() {
		t.Fatal("a model without a provider must not be chosen")
	}
}

// TestCapabilityChoiceWithProviderIsChosen: a provider, with or without a
// model, is a choice.
func TestCapabilityChoiceWithProviderIsChosen(t *testing.T) {
	for _, c := range []ports.CapabilityChoice{
		{Provider: "kleia"},
		{Provider: "openai", Model: "whisper-1"},
	} {
		if !c.Chosen() {
			t.Errorf("%+v must be chosen", c)
		}
	}
}

func TestKnowledgeStoreKeyFitsItsHostOnly(t *testing.T) {
	for _, c := range []struct {
		forURL, url string
		fits        bool
	}{
		{"", "https://anywhere.example", true},
		{"https://q.example:6333", "http://q.example:6333/", true},
		{"https://Q.example:6333", "https://q.example:6333", true},
		{"https://q.example:6333", "https://q.example:6334", false},
		{"https://q.example", "https://evil.example", false},
		{"not a url", "https://q.example", false},
	} {
		s := ports.KnowledgeStore{APIKeyFor: c.forURL}
		if got := s.KeyFits(c.url); got != c.fits {
			t.Errorf("key for %q sent to %q: %v, want %v", c.forURL, c.url, got, c.fits)
		}
	}
}

// TestCloneCopiesAttachmentTypes: a clone shares not the types of the
// email attachments, and keeps nil (the default) nil.
func TestCloneCopiesAttachmentTypes(t *testing.T) {
	var orig ports.Settings
	if orig.Clone().Knowledge.EmailAttachments.Types != nil {
		t.Fatal("nil types cloned to a list")
	}
	orig.Knowledge.EmailAttachments.Types = []string{"pdf"}
	c := orig.Clone()
	c.Knowledge.EmailAttachments.Types[0] = "txt"
	if orig.Knowledge.EmailAttachments.Types[0] != "pdf" {
		t.Error("the clone shares the types")
	}
}
