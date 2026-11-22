package command

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"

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

// compareEdited compares the arguments the user approved with the prepared
// ones, in value (an identical answer re-encoded is not an edit). It reports
// whether they differ, and the first fixed argument they change, if any
// (absent = absent). Both have passed the schema: they decode.
func compareEdited(prepared, edited json.RawMessage, fixed []string) (changed bool, fixedChanged string) {
	var before, after map[string]any
	_ = json.Unmarshal(prepared, &before) // validated: a JSON object
	_ = json.Unmarshal(edited, &after)    // validated: a JSON object
	for _, k := range fixed {
		b, inBefore := before[k]
		a, inAfter := after[k]
		if inBefore != inAfter || !reflect.DeepEqual(a, b) {
			return true, k
		}
	}
	return !reflect.DeepEqual(before, after), ""
}

// editedNote is the executed arguments as the edited-arguments note echoes
// them to the model (ADR 0016, amended by ADR 0019): compacted, without the
// fixed arguments the model's call did not hold. Those were filled in by the
// preparation (a reply's account and threading, from the server) and the
// user could not change them: they are not part of what the user edited.
func editedNote(executed, proposed json.RawMessage, fixed []string) json.RawMessage {
	var run, call map[string]any
	_ = json.Unmarshal(executed, &run)  // validated: a JSON object
	_ = json.Unmarshal(proposed, &call) // validated: a JSON object
	for _, k := range fixed {
		if _, ok := call[k]; !ok {
			delete(run, k)
		}
	}
	b, _ := json.Marshal(run) // decoded JSON: it encodes
	return b
}

// compactOr is the arguments compacted, or as they are if they do not parse.
func compactOr(args json.RawMessage) json.RawMessage {
	if b, err := compactJSON(args); err == nil {
		return b
	}
	return args
}
