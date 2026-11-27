package calendar

import (
	"encoding/json"

	"github.com/easycraft/kleia/internal/modules/module"
)

// ID is the module's id: the prefix of its tools and of its settings.
const ID = "calendar"

// KindGoogle is the calendar of a connected Gmail account: Google Calendar
// API v3, signed in with Kleia's Google client and the calendar scopes only
// (ADR 0080).
const KindGoogle = "google"

// KindMicrosoft is the calendar of a connected Outlook account: Microsoft
// Graph, signed in with the email account's own client and tenant and the
// calendar scopes only (ADR 0080).
const KindMicrosoft = "microsoft"

// googleSchema is the schema of one google account: the email account it
// belongs to, and its address, copied at connect time. The refresh token
// is a secret: it lives in the keychain, never in the file.
const googleSchema = `{
  "type": "object",
  "required": ["mailAccount", "address"],
  "properties": {
    "mailAccount": {"type": "string", "pattern": "^[a-z0-9_]{1,32}$"},
    "address": {"type": "string", "format": "email"},
    "refreshtoken": {"type": "string", "format": "password"}
  },
  "additionalProperties": false
}`

// googleUISchema places the sign-in on the address, which it fills, and
// hides the refresh token (ADR 0028).
const googleUISchema = `{
  "ui:order": ["mailAccount", "address", "refreshtoken"],
  "address": {"ui:widget": "connect"},
  "refreshtoken": {"ui:widget": "hidden"}
}`

// microsoftSchema is google's, with the email account's client and
// tenant, copied at connect time.
const microsoftSchema = `{
  "type": "object",
  "required": ["mailAccount", "address", "clientId"],
  "properties": {
    "mailAccount": {"type": "string", "pattern": "^[a-z0-9_]{1,32}$"},
    "address": {"type": "string", "format": "email"},
    "clientId": {"type": "string", "minLength": 1, "maxLength": 64},
    "tenant": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9.-]{0,63}$"},
    "refreshtoken": {"type": "string", "format": "password"}
  },
  "additionalProperties": false
}`

// microsoftUISchema places the sign-in on the address and hides what it
// fills in.
const microsoftUISchema = `{
  "ui:order": ["mailAccount", "address", "clientId", "tenant", "refreshtoken"],
  "address": {"ui:widget": "connect"},
  "clientId": {"ui:widget": "hidden"},
  "tenant": {"ui:widget": "hidden"},
  "refreshtoken": {"ui:widget": "hidden"}
}`

// Kinds are the account kinds of the module: their schema and the hints
// of their form. A new source adds its own here.
var kinds = map[string]struct{ schema, ui string }{
	KindGoogle:         {googleSchema, googleUISchema},
	KindMicrosoft:      {microsoftSchema, microsoftUISchema},
	KindAppleCalendar:  {appleCalendarSchema, appleCalendarUISchema},
	KindOutlookClassic: {outlookClassicSchema, outlookClassicUISchema},
	KindCalDAV:         {calDAVSchema, calDAVUISchema},
	KindICS:            {icsSchema, ""},
}

// oauthKinds are the kinds turned on from a connected email account.
var oauthKinds = map[string]bool{KindGoogle: true, KindMicrosoft: true}

// OAuthKind tells whether kind is the calendar of a connected email
// account (google, microsoft), turned on from Settings › Calendar.
func OAuthKind(kind string) bool { return oauthKinds[kind] }

// Module is the calendar module.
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
		man.AccountKinds[name] = json.RawMessage(k.schema)
		if k.ui != "" {
			man.AccountUISchemas[name] = json.RawMessage(k.ui)
		}
	}
	return man
}
