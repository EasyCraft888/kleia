package contacts

// KindAppleContacts is the Contacts app of macOS, read through its
// automation interface (JXA, ADR 0029, ADR 0081 § Installed apps).
// Contacts' scripting dictionary has no accounts: the account is the app
// itself, every contact it shows; there is no secret. Read-only.
const KindAppleContacts = "apple_contacts"

// KindOutlookClassic is the contacts of one account of classic Outlook,
// the desktop app of Windows, read through its COM automation (ADR 0029).
// The account is picked among those Outlook reports and stored by the
// StoreID of its delivery store, never its name; there is no secret.
// Read-only.
const KindOutlookClassic = "outlook_classic"

// appleContactsSchema is the schema of one apple_contacts account: the
// name of the app, filled in by the connect step.
const appleContactsSchema = `{
  "type": "object",
  "required": ["address"],
  "properties": {
    "address": {"type": "string", "minLength": 1, "maxLength": 256}
  },
  "additionalProperties": false
}`

// appleContactsUISchema places the connect step on the address.
const appleContactsUISchema = `{
  "address": {"ui:widget": "connect"}
}`

// outlookClassicSchema is the schema of one outlook_classic account: the
// StoreID of its delivery store, hexadecimal, which may run to thousands
// of digits, and its address, both filled in by the connect step.
const outlookClassicSchema = `{
  "type": "object",
  "required": ["appAccount", "address"],
  "properties": {
    "appAccount": {"type": "string", "minLength": 1, "maxLength": 4096, "pattern": "^[0-9A-Fa-f]+$"},
    "address": {"type": "string", "format": "email"}
  },
  "additionalProperties": false
}`

// outlookClassicUISchema places the connect step on the address and hides
// the StoreID, which it fills (ADR 0028).
const outlookClassicUISchema = `{
  "ui:order": ["address", "appAccount"],
  "address": {"ui:widget": "connect"},
  "appAccount": {"ui:widget": "hidden"}
}`

func init() {
	RegisterKind(KindAppleContacts, Kind{Schema: appleContactsSchema, UISchema: appleContactsUISchema})
	RegisterKind(KindOutlookClassic, Kind{Schema: outlookClassicSchema, UISchema: outlookClassicUISchema})
}
