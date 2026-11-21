package command

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/schemaform"
)

// compileSchema compile le schéma des arguments d'un outil : un objet, dans
// le sous-ensemble des formulaires générés (ADR 0009), pour que l'utilisateur
// puisse toujours modifier les arguments avant de les approuver. Les
// références externes sont refusées : aucun schéma n'est chargé depuis le
// disque ou le réseau.
func compileSchema(name string, raw json.RawMessage) (*jsonschema.Schema, error) {
	schema, err := schemaform.Compile("tools/"+name, raw)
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

// validateArgs vérifie des arguments contre le schéma de l'outil. Les
// erreurs sont structurées par champ (errcode.CommandInvalidArguments) ; leur
// texte, renvoyé au modèle, les énumère.
func validateArgs(schema *jsonschema.Schema, args json.RawMessage) error {
	fields, err := schemaform.Validate(schema, args)
	if err != nil {
		return fmt.Errorf("arguments : %w", errcode.Wrap(errcode.CommandInvalidArguments, err))
	}
	if fields != nil {
		return fmt.Errorf("arguments : %w", errcode.New(errcode.CommandInvalidArguments).WithFields(fields))
	}
	return nil
}
