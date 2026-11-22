package module_test

import (
	"encoding/json"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

const kindSchema = `{
	"type": "object",
	"required": ["username", "imap"],
	"properties": {
		"username": {"type": "string", "minLength": 1},
		"password": {"type": "string", "format": "password"},
		"imap": {"type": "object", "required": ["host"], "properties": {"host": {"type": "string"}}, "additionalProperties": false}
	},
	"additionalProperties": false
}`

var mail = fake{module.Manifest{
	ID:           "email",
	ConfigSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
	AccountKinds: map[string]json.RawMessage{"imap_smtp": json.RawMessage(kindSchema)},
}}

func withAccounts(accounts map[string]ports.AccountConfig) ports.Settings {
	return ports.Settings{Modules: map[string]ports.ModuleConfig{"email": {Enabled: true, Accounts: accounts}}}
}

// TestInvalidAccountDisablesOnlyItself: each account is validated against
// its kind; a bad one is disabled alone, the module and the others stay.
func TestInvalidAccountDisablesOnlyItself(t *testing.T) {
	good := json.RawMessage(`{"username":"a","imap":{"host":"h"}}`)
	st := module.Resolve([]module.Module{mail}, withAccounts(map[string]ports.AccountConfig{
		"work":       {Kind: "imap_smtp", Config: good},
		"missing":    {Kind: "imap_smtp", Config: json.RawMessage(`{"imap":{"host":"h"}}`)},
		"unknown":    {Kind: "pigeon", Config: good},
		"bad-id":     {Kind: "imap_smtp", Config: good},
		"in_clear":   {Kind: "imap_smtp", Config: json.RawMessage(`{"username":"a","password":"hunter2","imap":{"host":"h"}}`)},
		"extra":      {Kind: "imap_smtp", Config: json.RawMessage(`{"username":"a","imap":{"host":"h","x":1}}`)},
		"no_config":  {Kind: "imap_smtp"},
		"unreadable": {Kind: "imap_smtp", Config: json.RawMessage(`{`)},
	}))[0]
	if !st.Enabled {
		t.Fatalf("the module was disabled by its accounts: %+v", st)
	}
	if len(st.Accounts) != 8 || st.Accounts[0].ID != "bad-id" {
		t.Fatalf("accounts not sorted by id: %+v", st.Accounts)
	}
	for _, a := range st.Accounts {
		if a.ID == "work" {
			if !a.Enabled() || string(a.Config) != string(good) || a.Kind != "imap_smtp" {
				t.Errorf("work: %+v", a)
			}
			continue
		}
		if a.Enabled() || a.Config != nil {
			t.Errorf("%s: enabled despite being invalid: %+v", a.ID, a)
		}
	}
	for _, a := range st.Accounts {
		if a.ID == "in_clear" && (len(a.Error.Fields) != 1 || a.Error.Fields[0].InstancePath != "/password") {
			t.Errorf("a password in the file is not reported on its field: %+v", a.Error)
		}
		if a.ID == "missing" && len(a.Error.Fields) == 0 {
			t.Errorf("missing username not reported per field: %+v", a.Error)
		}
	}
}

// TestAccountKindsAreChecked: a kind outside the forms subset, or with an
// invalid name, disables the module (a bug of the manifest).
func TestAccountKindsAreChecked(t *testing.T) {
	bad := map[string]map[string]json.RawMessage{
		"subset": {"imap_smtp": json.RawMessage(`{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"type":"object"}}}}}`)},
		"name":   {"IMAP-SMTP": json.RawMessage(`{"type":"object"}`)},
		"json":   {"imap_smtp": json.RawMessage(`{`)},
		// A nested secret could share its environment variable with another
		// account's top-level one: x + /smtp/password vs x_smtp + /password.
		"capital in a secret name":   {"imap_smtp": json.RawMessage(`{"type":"object","properties":{"smtpPassword":{"type":"string","format":"password"}}}`)},
		"separator in a secret name": {"imap_smtp": json.RawMessage(`{"type":"object","properties":{"smtp_password":{"type":"string","format":"password"}}}`)},
		"nested secret":              {"imap_smtp": json.RawMessage(`{"type":"object","properties":{"smtp":{"type":"object","properties":{"password":{"type":"string","format":"password"}}}}}`)},
	}
	for name, kinds := range bad {
		m := fake{module.Manifest{ID: "email", ConfigSchema: json.RawMessage(`{"type":"object"}`), AccountKinds: kinds}}
		st := module.Resolve([]module.Module{m}, withAccounts(nil))[0]
		if st.Enabled || st.Problem == "" || st.Error == nil {
			t.Errorf("%s: %+v", name, st)
		}
	}
	if st := module.Resolve([]module.Module{mail}, withAccounts(nil))[0]; !st.Enabled || st.Accounts != nil {
		t.Errorf("no account: %+v", st)
	}
}

func TestAccountSecretRef(t *testing.T) {
	if got := module.AccountSecretRef("email", "work", "password"); got != "module/email/accounts/work/password" || !got.Valid() {
		t.Errorf("ref = %q", got)
	}
}

// TestAcceptedSecretFieldsBuildValidRefs: every secret field name a kind may
// declare gives a valid keychain reference, for any valid account id.
func TestAcceptedSecretFieldsBuildValidRefs(t *testing.T) {
	names := []string{"password", "smtppassword", "token2", "0"}
	props := map[string]any{}
	for _, n := range names {
		props[n] = map[string]any{"type": "string", "format": "password"}
	}
	schema, _ := json.Marshal(map[string]any{"type": "object", "properties": props})
	m := fake{module.Manifest{
		ID: "email", ConfigSchema: json.RawMessage(`{"type":"object"}`),
		AccountKinds: map[string]json.RawMessage{"imap_smtp": schema},
	}}
	if st := module.Resolve([]module.Module{m}, withAccounts(nil))[0]; !st.Enabled {
		t.Fatalf("accepted secret names refused: %+v", st)
	}
	for _, id := range []string{"w", "work_2", "a_b_c_d_e_f_g_h_i_j_k_l_m_n_o_p_"} {
		for _, n := range names {
			if ref := module.AccountSecretRef("email", id, n); !ref.Valid() {
				t.Errorf("invalid ref %q", ref)
			}
		}
	}
}

// TestAccountStamp: a valid stamp is carried to the status, a malformed one
// disables the account alone (ADR 0019).
func TestAccountStamp(t *testing.T) {
	good := json.RawMessage(`{"username":"a","imap":{"host":"h"}}`)
	st := module.Resolve([]module.Module{mail}, withAccounts(map[string]ports.AccountConfig{
		"bad":     {Kind: "imap_smtp", Stamp: "NOT-HEX", Config: good},
		"by_hand": {Kind: "imap_smtp", Config: good},
		"work":    {Kind: "imap_smtp", Stamp: "0123456789abcdef", Config: good},
	}))[0]
	got := map[string]module.AccountStatus{}
	for _, a := range st.Accounts {
		got[a.ID] = a
	}
	if a := got["work"]; !a.Enabled() || a.Stamp != "0123456789abcdef" {
		t.Errorf("work: %+v", a)
	}
	if a := got["by_hand"]; !a.Enabled() || a.Stamp != "" {
		t.Errorf("by_hand: %+v", a)
	}
	if a := got["bad"]; a.Enabled() || a.Error.Code != errcode.SettingsInvalidConfig {
		t.Errorf("bad: %+v", a)
	}
}

// TestValidateAccount: the settings check a typed account against its kind,
// secrets included, without any network.
func TestValidateAccount(t *testing.T) {
	man := mail.Manifest()
	fields, err := module.ValidateAccount(man, "imap_smtp", json.RawMessage(`{"username":"a","password":"p","imap":{"host":"h"}}`))
	if err != nil || fields != nil {
		t.Fatalf("valid account: %v, %v", fields, err)
	}
	fields, err = module.ValidateAccount(man, "imap_smtp", json.RawMessage(`{"password":"p","imap":{}}`))
	if err != nil || len(fields) == 0 {
		t.Fatalf("invalid account: %v, %v", fields, err)
	}
	for _, f := range fields {
		if f.Keyword != "required" {
			t.Errorf("field error %+v, want required", f)
		}
	}
	if fields, err := module.ValidateAccount(man, "imap_smtp", nil); err != nil || len(fields) == 0 {
		t.Errorf("empty account: %v, %v", fields, err)
	}
	if _, err := module.ValidateAccount(man, "pigeon", json.RawMessage(`{}`)); err == nil {
		t.Error("an unknown kind was accepted")
	}
	if _, err := module.ValidateAccount(man, "imap_smtp", json.RawMessage(`{`)); err == nil {
		t.Error("unreadable JSON was accepted")
	}
	broken := man
	broken.AccountKinds = map[string]json.RawMessage{"imap_smtp": json.RawMessage(`{"type":"array"}`)}
	if _, err := module.ValidateAccount(broken, "imap_smtp", json.RawMessage(`{}`)); err == nil {
		t.Error("a kind outside the subset was accepted")
	}
}

func TestAccountIDAndSecrets(t *testing.T) {
	for id, want := range map[string]bool{"work": true, "a_1": true, "": false, "Work": false, "a-b": false, "abcdefghijabcdefghijabcdefghijabc": false} {
		if module.ValidAccountID(id) != want {
			t.Errorf("ValidAccountID(%q) = %v", id, !want)
		}
	}
	if got := module.AccountSecrets(mail.Manifest(), "imap_smtp"); len(got) != 1 || got[0] != "/password" {
		t.Errorf("secrets = %v", got)
	}
	if got := module.AccountSecrets(mail.Manifest(), "pigeon"); got != nil {
		t.Errorf("secrets of an unknown kind = %v", got)
	}
}
