// Package module defines the common contract of the built-in modules: each
// declares a manifest with the JSON schema of its configuration. A
// non-conforming configuration disables the module, with a clear message,
// without preventing the rest of the application from starting.
package module

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/schemaform"
)

var moduleID = regexp.MustCompile(`^[a-z0-9_]+$`)

// Manifest describes a module.
type Manifest struct {
	ID            string          // prefix of its tools (files → files.read)
	Version       string          // module version
	Description   string          // shown in the settings
	ConfigSchema  json.RawMessage // JSON schema of the configuration (object, subset of ADR 0009)
	DefaultConfig json.RawMessage // default configuration, conforming to the schema
	// UISchema holds optional presentation hints of the generated form
	// (order, widget, placeholder, help), ADR 0009.
	UISchema json.RawMessage
	// EnabledByDefault enables the module when the configuration does not mention it.
	EnabledByDefault bool
	// AccountKinds maps each account kind of the module (imap_smtp) to the
	// JSON Schema of one account, in the ADR 0009 subset (ADR 0019).
	AccountKinds map[string]json.RawMessage
	// AccountUISchemas holds the optional presentation hints of an account
	// kind's form, by kind (ADR 0009); a "connect" widget places the
	// kind's connect step (ADR 0028).
	AccountUISchemas map[string]json.RawMessage
	// Privileged: the module runs programs installed on the computer, with
	// the user's rights (ADR 0003, ADR 0053); the settings say so.
	Privileged bool
	// Programs are the programs the module runs ("gh"); the settings say
	// which are not installed.
	Programs []string
}

// SecretRef is the keychain reference of a module's secret field, at this
// JSON pointer of its configuration: module/<id>/<field>, nested fields
// joined by dots. The settings save the field there and the module reads it
// from there; the reference is persisted in keychains, so it never changes.
func SecretRef(id, pointer string) ports.SecretRef {
	return ports.SecretRef("module/" + id + "/" + strings.ReplaceAll(strings.Trim(pointer, "/"), "/", "."))
}

// Module is a built-in module.
type Module interface {
	Manifest() Manifest
}

// Status is the state of a module after reading the configuration.
type Status struct {
	ID      string
	Enabled bool
	Config  json.RawMessage // retained configuration (validated)
	Problem string          // reason for the forced deactivation, in plain text (journal)
	// Error is the same reason as a code, with per-field errors for the
	// settings form (E7-10).
	Error *errcode.Error
	// Accounts are the configured accounts, sorted by id (ADR 0019).
	Accounts []AccountStatus
}

// Resolve determines the state of each module from the configuration of
// l'utilisateur.
func Resolve(modules []Module, settings ports.Settings) []Status {
	out := make([]Status, 0, len(modules))
	for _, m := range modules {
		out = append(out, resolve(m.Manifest(), settings))
	}
	return out
}

func resolve(man Manifest, settings ports.Settings) Status {
	st := Status{ID: man.ID}
	if !moduleID.MatchString(man.ID) {
		st.Problem = fmt.Sprintf("module %q: invalid identifier", man.ID)
		return st
	}
	schema, err := compile(man)
	if err != nil {
		st.Problem = fmt.Sprintf("module %s disabled: invalid configuration schema (%v)", man.ID, err)
		if coded, ok := errcode.As(err); ok {
			st.Error = coded
		} else {
			st.Error = errcode.Wrap(errcode.SettingsInvalidConfig, err)
		}
		return st
	}
	user, configured := settings.Modules[man.ID]
	enabled := man.EnabledByDefault
	cfg := man.DefaultConfig
	if configured {
		enabled = user.Enabled
		if len(user.Config) > 0 {
			cfg = user.Config
		}
	}
	if len(bytes.TrimSpace(cfg)) == 0 {
		cfg = json.RawMessage(`{}`)
	}
	if err := validate(schema, cfg); err != nil {
		st.Problem = fmt.Sprintf("module %s disabled: non-conforming configuration in modules.%s.config: %s", man.ID, man.ID, err)
		fields, _ := schemaform.Validate(schema, cfg)
		st.Error = errcode.Wrap(errcode.SettingsInvalidConfig, err).WithFields(fields)
		return st
	}
	kinds, err := compileKinds(man)
	if err != nil {
		st.Problem = fmt.Sprintf("module %s disabled: invalid account kind (%v)", man.ID, err)
		st.Error = errcode.Wrap(errcode.SettingsInvalidConfig, err)
		if coded, ok := errcode.As(err); ok {
			st.Error = coded
		}
		return st
	}
	st.Enabled, st.Config = enabled, cfg
	st.Accounts = resolveAccounts(kinds, settings.Modules[man.ID].Accounts)
	return st
}

func compile(man Manifest) (*jsonschema.Schema, error) {
	if len(man.ConfigSchema) == 0 {
		return nil, errors.New("schema missing")
	}
	// Generated forms only support a subset of JSON Schema (ADR 0009).
	if err := schemaform.CheckSubset(man.ConfigSchema); err != nil {
		return nil, fmt.Errorf("hors du sous-ensemble des formulaires: %w", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(man.ConfigSchema))
	if err != nil {
		return nil, fmt.Errorf("unreadable schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.UseLoader(jsonschema.SchemeURLLoader{})
	url := "mem://modules/" + man.ID + ".json"
	if err := c.AddResource(url, doc); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	s, err := c.Compile(url)
	if err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	return s, nil
}

func validate(schema *jsonschema.Schema, cfg json.RawMessage) error {
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(cfg))
	if err != nil {
		return fmt.Errorf("JSON illisible: %w", err)
	}
	if err := schema.Validate(value); err != nil {
		var verr *jsonschema.ValidationError
		if errors.As(err, &verr) {
			return errors.New(describe(verr))
		}
		return fmt.Errorf("validation: %w", err)
	}
	return nil
}

// describe summarizes the validation errors: "field: problem".
func describe(verr *jsonschema.ValidationError) string {
	printer := message.NewPrinter(language.English)
	var msgs []string
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			field := "/" + strings.Join(e.InstanceLocation, "/")
			msgs = append(msgs, field+" : "+e.ErrorKind.LocalizedString(printer))
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(verr)
	return strings.Join(msgs, " ; ")
}

// Validate checks a configuration against the module's schema (the settings
// form, before saving). It returns the per-field errors, nil when valid.
func Validate(man Manifest, cfg json.RawMessage) ([]errcode.FieldError, error) {
	schema, err := compile(man)
	if err != nil {
		return nil, err
	}
	fields, err := schemaform.Validate(schema, cfg)
	if err != nil {
		return nil, fmt.Errorf("module %s: %w", man.ID, err)
	}
	return fields, nil
}
