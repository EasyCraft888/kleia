package contacts

import (
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/modules/module"
)

// ID is the module's id: the prefix of its tools and of its settings.
const ID = "contacts"

// Kind is how an account kind is declared (RegisterKind): the JSON schema
// of its configuration, the hints of its form, and whether it is turned on
// from a connected email account (Settings › Contacts) rather than added
// by hand.
type Kind struct {
	Schema, UISchema string
	// OAuth: the contacts of a connected email account (google,
	// microsoft), signed in with OAuth.
	OAuth bool
}

// kinds are the account kinds of the module, by name, each registered
// from the file that declares it.
var kinds = map[string]Kind{}

// RegisterKind declares an account kind of the module; each source
// registers its own from an init of its file (kinds_oauth.go…). A name
// registered twice panics: it is a programming error.
func RegisterKind(name string, k Kind) {
	if _, ok := kinds[name]; ok {
		panic(fmt.Sprintf("contacts: the kind %s is registered twice", name))
	}
	kinds[name] = k
}

// KnownKind tells whether kind is an account kind of the module.
func KnownKind(kind string) bool {
	_, ok := kinds[kind]
	return ok
}

// OAuthKind tells whether kind is the contacts of a connected email
// account (google, microsoft), turned on from Settings › Contacts.
func OAuthKind(kind string) bool { return kinds[kind].OAuth }

// Module is the contacts module.
type Module struct{}

var _ module.Module = Module{}

// Manifest implements module.Module. The module has no settings of its
// own: everything is in its accounts (ADR 0019).
func (Module) Manifest() module.Manifest {
	man := module.Manifest{
		ID:               ID,
		Version:          "0.1.0",
		ConfigSchema:     json.RawMessage(`{"type":"object","additionalProperties":false}`),
		AccountKinds:     map[string]json.RawMessage{},
		AccountUISchemas: map[string]json.RawMessage{},
	}
	for name, k := range kinds {
		man.AccountKinds[name] = json.RawMessage(k.Schema)
		if k.UISchema != "" {
			man.AccountUISchemas[name] = json.RawMessage(k.UISchema)
		}
	}
	return man
}
