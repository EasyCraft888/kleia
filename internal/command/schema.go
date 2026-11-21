package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// compileSchema compile le schéma des arguments d'un outil. Les références
// externes sont refusées : aucun schéma n'est chargé depuis le disque ou le
// réseau.
func compileSchema(name string, raw json.RawMessage) (*jsonschema.Schema, error) {
	var top struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, fmt.Errorf("schéma illisible : %w", err)
	}
	if top.Type != "object" {
		return nil, errors.New(`le schéma doit décrire un objet ("type": "object")`)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("schéma illisible : %w", err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	compiler.DefaultDraft(jsonschema.Draft2020)
	url := "mem://tools/" + name + ".json"
	if err := compiler.AddResource(url, doc); err != nil {
		return nil, fmt.Errorf("schéma invalide : %w", err)
	}
	schema, err := compiler.Compile(url)
	if err != nil {
		return nil, fmt.Errorf("schéma invalide : %w", err)
	}
	return schema, nil
}

// normalizeArgs remplace des arguments absents par un objet vide.
func normalizeArgs(args json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(args)) == 0 {
		return json.RawMessage(`{}`)
	}
	return args
}

// validateArgs vérifie des arguments contre le schéma de l'outil.
func validateArgs(schema *jsonschema.Schema, args json.RawMessage) error {
	if !json.Valid(args) {
		return errors.New("arguments : JSON invalide")
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(args))
	if err != nil {
		return fmt.Errorf("arguments : %w", err)
	}
	if err := schema.Validate(value); err != nil {
		return fmt.Errorf("arguments non conformes au schéma : %w", err)
	}
	return nil
}
