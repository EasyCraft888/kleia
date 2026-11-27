package calendar

// KindAppleCalendar is the Calendar app of macOS, read and written through
// its automation interface (JXA, ADR 0029, ADR 0080 § Installed apps).
// Calendar's scripting dictionary has no accounts: the account is the app
// itself, every calendar it shows; there is no secret.
const KindAppleCalendar = "apple_calendar"

// KindOutlookClassic is the calendar of one account of classic Outlook,
// the desktop app of Windows, read and written through its COM automation
// (ADR 0029). The account is picked among those Outlook reports and stored
// by the StoreID of its delivery store, never its name; there is no
// secret.
const KindOutlookClassic = "outlook_classic"

// appleCalendarSchema is the schema of one apple_calendar account: the
// name of the app, filled in by the connect step.
const appleCalendarSchema = `{
  "type": "object",
  "required": ["address"],
  "properties": {
    "address": {"type": "string", "minLength": 1, "maxLength": 256}
  },
  "additionalProperties": false
}`

// appleCalendarUISchema places the connect step on the address.
const appleCalendarUISchema = `{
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

// AppAccount is the account of a calendar app as its configuration names
// it: the app's id of the account (none for Calendar.app) and its
// address.
type AppAccount struct {
	AppAccount string `json:"appAccount"`
	Address    string `json:"address"`
}
