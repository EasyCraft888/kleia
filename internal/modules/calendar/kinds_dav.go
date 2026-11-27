package calendar

// KindCalDAV is a calendar on a CalDAV server (RFC 4791), reached over
// HTTPS only, signed in with a username and a password (ADR 0080, § CalDAV
// and .ics).
const KindCalDAV = "caldav"

// KindICS is a local iCalendar file, or a folder of them, read-only and
// read again on every call.
const KindICS = "ics"

// calDAVSchema is the schema of one caldav account: the server's address
// (any URL of it: RFC 6764 discovery finds the calendars), the username,
// and the default calendar, the path the connect step chose. The password
// is a secret: it lives in the keychain, never in the file.
const calDAVSchema = `{
  "type": "object",
  "required": ["url", "username", "calendar"],
  "properties": {
    "url": {"type": "string", "format": "uri", "maxLength": 2048},
    "username": {"type": "string", "minLength": 1, "maxLength": 256},
    "password": {"type": "string", "format": "password"},
    "calendar": {"type": "string", "minLength": 1, "maxLength": 2048}
  },
  "additionalProperties": false
}`

// calDAVUISchema places the connect step on the default calendar, which it
// fills in.
const calDAVUISchema = `{
  "ui:order": ["url", "username", "password", "calendar"],
  "calendar": {"ui:widget": "connect"}
}`

// icsSchema is the schema of one ics account: a file, or a folder whose
// *.ics files are read, not its subfolders.
const icsSchema = `{
  "type": "object",
  "required": ["path"],
  "properties": {
    "path": {"type": "string", "minLength": 1, "maxLength": 4096}
  },
  "additionalProperties": false
}`
