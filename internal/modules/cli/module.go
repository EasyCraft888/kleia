package cli

import (
	"encoding/json"

	"github.com/easycraft/kleia/internal/modules/module"
)

// emptyConfig is the settings of a profile that has none.
const emptyConfig = `{"type": "object", "properties": {}, "additionalProperties": false}`

// Manifest is the module of a profile: disabled until the user enables it,
// and flagged privileged, since it runs a program installed on the computer
// with the user's rights (ADR 0003, ADR 0099).
func Manifest(profile Profile) module.Manifest {
	schema, config := profile.ConfigSchema, profile.DefaultConfig
	if len(schema) == 0 {
		schema = json.RawMessage(emptyConfig)
	}
	if len(config) == 0 {
		config = json.RawMessage(`{}`)
	}
	return module.Manifest{
		ID: profile.ID, Version: "1", Description: profile.Description,
		ConfigSchema: schema, DefaultConfig: config,
		Privileged: true, Programs: []string{profile.Binary},
	}
}
