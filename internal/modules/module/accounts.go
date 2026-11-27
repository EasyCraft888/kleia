package module

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/schemaform"
)

// accountName is the pattern of an account id and of a kind name (ADR 0019).
var accountName = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// accountStamp is the pattern of an account stamp: 16 lowercase hex
// characters (ADR 0019).
var accountStamp = regexp.MustCompile(`^[0-9a-f]{16}$`)

// MaxAccountIDLength is the longest account id (ADR 0019).
const MaxAccountIDLength = 32

// ValidAccountID tells whether id may name an account: lowercase letters,
// digits and "_", 1 to MaxAccountIDLength characters (ADR 0019).
func ValidAccountID(id string) bool { return accountName.MatchString(id) }

// secretField is the pointer of an account's secret field: a top-level
// property, lowercase letters and digits only: its keychain reference must be
// a valid ports.SecretRef (lowercase), and its environment variable must not
// collide with another field's.
var secretField = regexp.MustCompile(`^/[a-z0-9]+$`)

// AccountStatus is the state of one account after reading the settings. An
// account with an Error is disabled on its own; the module stays enabled.
type AccountStatus struct {
	ID   string
	Kind string
	// Stamp tells the account apart from an earlier one of the same id;
	// empty for an account written by hand (ADR 0019).
	Stamp  string
	Config json.RawMessage // validated configuration, secret fields absent
	Error  *errcode.Error
}

// Enabled tells whether the account can be used.
func (a AccountStatus) Enabled() bool { return a.Error == nil }

// AccountSecretRef is the keychain reference of a secret field of an
// account: module/<id>/accounts/<accountId>/<field> (ADR 0019). Secret fields
// are top-level properties of their kind, named with lowercase letters and
// digits.
func AccountSecretRef(moduleID, accountID, field string) ports.SecretRef {
	return ports.SecretRef("module/" + moduleID + "/accounts/" + accountID + "/" + field)
}

type kind struct {
	schema  *jsonschema.Schema
	secrets []string
}

// compileKinds checks and compiles the account kinds of a manifest.
func compileKinds(man Manifest) (map[string]kind, error) {
	out := make(map[string]kind, len(man.AccountKinds))
	for name, raw := range man.AccountKinds {
		if !accountName.MatchString(name) {
			return nil, fmt.Errorf("kind %q: invalid name", name)
		}
		schema, err := schemaform.Compile(man.ID+"/accounts/"+name, raw)
		if err != nil {
			return nil, fmt.Errorf("kind %s: %w", name, err)
		}
		secrets := schemaform.Secrets(raw)
		for _, p := range secrets {
			// The keychain's environment fallback folds "/", ".", "-" and
			// "_" together: a nested secret, or one whose name holds a
			// separator, could share its variable with a secret of another
			// account (x + /smtp/password and x_smtp + /password, ADR 0019).
			if !secretField.MatchString(p) {
				return nil, fmt.Errorf("kind %s: the secret field %s is not a top-level property named with lowercase letters and digits", name, p)
			}
		}
		out[name] = kind{schema: schema, secrets: secrets}
	}
	return out, nil
}

func resolveAccounts(kinds map[string]kind, accounts map[string]ports.AccountConfig) []AccountStatus {
	if len(accounts) == 0 {
		return nil
	}
	ids := make([]string, 0, len(accounts))
	for id := range accounts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]AccountStatus, 0, len(ids))
	for _, id := range ids {
		acc := accounts[id]
		st := AccountStatus{ID: id, Kind: acc.Kind, Stamp: acc.Stamp}
		cfg, err := resolveAccount(kinds, id, acc)
		if err != nil {
			st.Error = err
		} else {
			st.Config = cfg
		}
		out = append(out, st)
	}
	return out
}

var (
	errAccountID      = errors.New("invalid account id")
	errAccountKind    = errors.New("unknown account kind")
	errAccountSecret  = errors.New("a secret field is written in the configuration file")
	errAccountInvalid = errors.New("the account does not match its kind")
	errAccountStamp   = errors.New("invalid account stamp")
)

func resolveAccount(kinds map[string]kind, id string, acc ports.AccountConfig) (json.RawMessage, *errcode.Error) {
	if !accountName.MatchString(id) {
		return nil, errcode.Wrap(errcode.SettingsInvalidConfig, errAccountID, "account", id)
	}
	if acc.Stamp != "" && !accountStamp.MatchString(acc.Stamp) {
		return nil, errcode.Wrap(errcode.SettingsInvalidConfig, errAccountStamp, "account", id)
	}
	k, ok := kinds[acc.Kind]
	if !ok {
		return nil, errcode.Wrap(errcode.SettingsInvalidConfig, errAccountKind, "account", id, "kind", acc.Kind)
	}
	cfg := acc.Config
	if len(bytes.TrimSpace(cfg)) == 0 {
		cfg = json.RawMessage(`{}`)
	}
	fields, err := schemaform.Validate(k.schema, cfg)
	if err != nil {
		return nil, errcode.Wrap(errcode.SettingsInvalidConfig, err, "account", id)
	}
	if fields != nil {
		return nil, errcode.Wrap(errcode.SettingsInvalidConfig, errAccountInvalid, "account", id).WithFields(fields)
	}
	// A secret lives in the keychain only: one found in the file is refused
	// rather than used or ignored.
	var values map[string]any
	_ = json.Unmarshal(cfg, &values)
	for _, p := range k.secrets {
		if _, found := values[strings.TrimPrefix(p, "/")]; found {
			return nil, errcode.Wrap(errcode.SettingsInvalidConfig, errAccountSecret, "account", id).
				WithFields([]errcode.FieldError{{InstancePath: p, Keyword: "format", Params: map[string]string{"format": "password"}}})
		}
	}
	return cfg, nil
}

// AccountSecrets returns the secret fields (JSON pointers, "/password") of
// an account kind of the manifest; nil for an unknown kind.
func AccountSecrets(man Manifest, kind string) []string {
	raw, ok := man.AccountKinds[kind]
	if !ok {
		return nil
	}
	return schemaform.Secrets(raw)
}

// ValidateAccount checks an account's configuration, its secrets included,
// against its kind (the settings form, before saving or testing). It
// returns the per-field errors, nil when valid; an unknown kind or a kind
// outside the forms' subset is an error.
func ValidateAccount(man Manifest, kind string, cfg json.RawMessage) ([]errcode.FieldError, error) {
	raw, ok := man.AccountKinds[kind]
	if !ok {
		return nil, fmt.Errorf("module %s: %w %q", man.ID, errAccountKind, kind)
	}
	schema, err := schemaform.Compile(man.ID+"/accounts/"+kind, raw)
	if err != nil {
		return nil, fmt.Errorf("module %s, kind %s: %w", man.ID, kind, err)
	}
	if len(bytes.TrimSpace(cfg)) == 0 {
		cfg = json.RawMessage(`{}`)
	}
	fields, err := schemaform.Validate(schema, cfg)
	if err != nil {
		return nil, fmt.Errorf("module %s, kind %s: %w", man.ID, kind, err)
	}
	return fields, nil
}

// Sides of an account the connection test checks.
const (
	SideRead = "read" // the mailbox (IMAP)
	SideSend = "send" // the sending side (SMTP)
)

// AccountCheck is the result of the connection test on one side of an
// account: Err is nil when it succeeded.
type AccountCheck struct {
	Side string
	Err  *errcode.Error
}

// AccountTester tests an account as typed in the settings, before it is
// saved: it connects and logs in, stores nothing and changes nothing on the
// server. secrets holds the account's secrets under their keychain
// references (AccountSecretRef).
type AccountTester interface {
	TestAccount(ctx context.Context, accountID, kind string, config json.RawMessage, secrets ports.Secrets) ([]AccountCheck, error)
}

// Identity is an account as a provider reports it at the connect step
// (ADR 0028): its address, the fields of the configuration the connection
// fills in, and the secrets to store, by secret field name. The secrets
// never reach the interface.
type Identity struct {
	Address string
	Config  map[string]json.RawMessage
	Secrets map[string]string
}

// AccountConnector is the connect step of a module's accounts, in the
// settings (ADR 0028): it signs the account in as typed, before it is
// saved, and returns the identities the provider reports. It stores
// nothing. secrets holds the account's secrets under their keychain
// references (AccountSecretRef).
type AccountConnector interface {
	ConnectAccount(ctx context.Context, accountID, kind string, config json.RawMessage, secrets ports.Secrets) ([]Identity, error)
}

// AccountChecker checks an account as typed when the settings save it,
// after its schema and before anything is written: what a schema cannot
// say (an https URL, a path in the allowed folders). It stores nothing and
// reaches no server; a refusal is the module's error code. config holds no
// secret.
type AccountChecker interface {
	CheckAccount(ctx context.Context, accountID, kind string, config json.RawMessage) error
}

// Presentation hints of an account kind's connect step (ADR 0028).
const (
	WidgetConnect = "connect" // the field the connection fills in, where the step is placed
	WidgetHidden  = "hidden"  // a field the connection fills in, never shown
)

// AccountConnectFields are the top-level fields of an account kind that its
// connect step fills in: those its UISchema presents with the "connect" or
// the "hidden" widget. It is nil for a kind with no "connect" widget: one
// without a connect step.
func AccountConnectFields(man Manifest, kind string) []string {
	var ui map[string]json.RawMessage
	if json.Unmarshal(man.AccountUISchemas[kind], &ui) != nil {
		return nil
	}
	var out []string
	connectable := false
	for _, name := range sortedKeys(ui) {
		var hint struct {
			Widget string `json:"ui:widget"`
		}
		if strings.HasPrefix(name, "ui:") || json.Unmarshal(ui[name], &hint) != nil {
			continue
		}
		switch hint.Widget {
		case WidgetConnect:
			connectable = true
			out = append(out, name)
		case WidgetHidden:
			out = append(out, name)
		}
	}
	if !connectable {
		return nil
	}
	return out
}

func sortedKeys(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
