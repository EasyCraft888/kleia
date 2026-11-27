package contacts

// KindGoogle is the contacts of a connected Gmail account: the Google
// People API, signed in with Kleia's Google client and the contacts scope
// only (ADR 0081).
const KindGoogle = "google"

// KindMicrosoft is the contacts of a connected Outlook account: Microsoft
// Graph, signed in with the email account's own client and tenant and the
// contacts scopes only (ADR 0081).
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

func init() {
	RegisterKind(KindGoogle, Kind{Schema: googleSchema, UISchema: googleUISchema, OAuth: true})
	RegisterKind(KindMicrosoft, Kind{Schema: microsoftSchema, UISchema: microsoftUISchema, OAuth: true})
}
