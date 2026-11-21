package module

import (
	"bytes"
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

// accountName is the pattern of an account id and of a kind name (ADR 0012).
var accountName = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// secretField is the pointer of an account's secret field: a top-level
// property, lowercase letters and digits only: its keychain reference must be
// a valid ports.SecretRef (lowercase), and its environment variable must not
// collide with another field's.
var secretField = regexp.MustCompile(`^/[a-z0-9]+$`)

// AccountStatus is the state of one account after reading the settings. An
// account with an Error is disabled on its own; the module stays enabled.
type AccountStatus struct {
	ID     string
	Kind   string
	Config json.RawMessage // validated configuration, secret fields absent
	Error  *errcode.Error
}

// Enabled tells whether the account can be used.
func (a AccountStatus) Enabled() bool { return a.Error == nil }

// AccountSecretRef is the keychain reference of a secret field of an
// account: module/<id>/accounts/<accountId>/<field> (ADR 0012). Secret fields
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
			// account (x + /smtp/password and x_smtp + /password, ADR 0012).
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
		st := AccountStatus{ID: id, Kind: acc.Kind}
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
)

func resolveAccount(kinds map[string]kind, id string, acc ports.AccountConfig) (json.RawMessage, *errcode.Error) {
	if !accountName.MatchString(id) {
		return nil, errcode.Wrap(errcode.SettingsInvalidConfig, errAccountID, "account", id)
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
