// Package module définit le contrat commun des modules intégrés : chacun
// déclare un manifeste avec le schéma JSON de sa configuration. Une
// configuration non conforme désactive le module, avec un message clair, sans
// empêcher le reste de l'application de démarrer.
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

// Manifest décrit un module.
type Manifest struct {
	ID            string          // préfixe de ses outils (files → files.read)
	Version       string          // version du module
	Description   string          // affichée dans les réglages
	ConfigSchema  json.RawMessage // schéma JSON de la configuration (objet, sous-ensemble de l'ADR 0009)
	DefaultConfig json.RawMessage // configuration par défaut, conforme au schéma
	// UISchema holds optional presentation hints of the generated form
	// (order, widget, placeholder, help), ADR 0009.
	UISchema json.RawMessage
	// EnabledByDefault active le module quand la configuration ne le cite pas.
	EnabledByDefault bool
	// AccountKinds maps each account kind of the module (imap_smtp) to the
	// JSON Schema of one account, in the ADR 0009 subset (ADR 0019).
	AccountKinds map[string]json.RawMessage
	// AccountUISchemas holds the optional presentation hints of an account
	// kind's form, by kind (ADR 0009); a "connect" widget places the
	// kind's connect step (ADR 0028).
	AccountUISchemas map[string]json.RawMessage
}

// SecretRef is the keychain reference of a module's secret field, at this
// JSON pointer of its configuration: module/<id>/<field>, nested fields
// joined by dots. The settings save the field there and the module reads it
// from there; the reference is persisted in keychains, so it never changes.
func SecretRef(id, pointer string) ports.SecretRef {
	return ports.SecretRef("module/" + id + "/" + strings.ReplaceAll(strings.Trim(pointer, "/"), "/", "."))
}

// Module est un module intégré.
type Module interface {
	Manifest() Manifest
}

// Status est l'état d'un module après lecture de la configuration.
type Status struct {
	ID      string
	Enabled bool
	Config  json.RawMessage // configuration retenue (validée)
	Problem string          // raison de la désactivation forcée, en clair (journal)
	// Error is the same reason as a code, with per-field errors for the
	// settings form (E7-10).
	Error *errcode.Error
	// Accounts are the configured accounts, sorted by id (ADR 0019).
	Accounts []AccountStatus
}

// Resolve détermine l'état de chaque module à partir de la configuration de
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
		st.Problem = fmt.Sprintf("module %q : identifiant invalide", man.ID)
		return st
	}
	schema, err := compile(man)
	if err != nil {
		st.Problem = fmt.Sprintf("module %s désactivé : schéma de configuration invalide (%v)", man.ID, err)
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
		st.Problem = fmt.Sprintf("module %s désactivé : configuration non conforme dans modules.%s.config : %s", man.ID, man.ID, err)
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
		return nil, errors.New("schéma absent")
	}
	// Generated forms only support a subset of JSON Schema (ADR 0009).
	if err := schemaform.CheckSubset(man.ConfigSchema); err != nil {
		return nil, fmt.Errorf("hors du sous-ensemble des formulaires : %w", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(man.ConfigSchema))
	if err != nil {
		return nil, fmt.Errorf("schéma illisible : %w", err)
	}
	c := jsonschema.NewCompiler()
	c.UseLoader(jsonschema.SchemeURLLoader{})
	url := "mem://modules/" + man.ID + ".json"
	if err := c.AddResource(url, doc); err != nil {
		return nil, fmt.Errorf("schéma : %w", err)
	}
	s, err := c.Compile(url)
	if err != nil {
		return nil, fmt.Errorf("schéma : %w", err)
	}
	return s, nil
}

func validate(schema *jsonschema.Schema, cfg json.RawMessage) error {
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(cfg))
	if err != nil {
		return fmt.Errorf("JSON illisible : %w", err)
	}
	if err := schema.Validate(value); err != nil {
		var verr *jsonschema.ValidationError
		if errors.As(err, &verr) {
			return errors.New(describe(verr))
		}
		return fmt.Errorf("validation : %w", err)
	}
	return nil
}

// describe résume les erreurs de validation : « champ : problème ».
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
		return nil, fmt.Errorf("module %s : %w", man.ID, err)
	}
	return fields, nil
}
