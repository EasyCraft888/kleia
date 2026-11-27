package contacts

// KindCardDAV is an address book on a CardDAV server (RFC 6352), reached
// over HTTPS only, signed in with a username and a password (ADR 0081, §
// CardDAV and .vcf).
const KindCardDAV = "carddav"

// KindVCF is a local vCard file, or a folder of them, read-only and read
// again on every call.
const KindVCF = "vcf"

// cardDAVSchema is the schema of one carddav account: the server's address
// (any URL of it: RFC 6764 discovery finds the address books), the
// username, and the address book, the path the connect step chose. The
// password is a secret: it lives in the keychain, never in the file.
const cardDAVSchema = `{
  "type": "object",
  "required": ["url", "username", "addressBook"],
  "properties": {
    "url": {"type": "string", "format": "uri", "maxLength": 2048},
    "username": {"type": "string", "minLength": 1, "maxLength": 256},
    "password": {"type": "string", "format": "password"},
    "addressBook": {"type": "string", "minLength": 1, "maxLength": 2048}
  },
  "additionalProperties": false
}`

// cardDAVUISchema places the connect step on the address book, which it
// fills in.
const cardDAVUISchema = `{
  "ui:order": ["url", "username", "password", "addressBook"],
  "addressBook": {"ui:widget": "connect"}
}`

// vcfSchema is the schema of one vcf account: a file, or a folder whose
// *.vcf files are read, not its subfolders.
const vcfSchema = `{
  "type": "object",
  "required": ["path"],
  "properties": {
    "path": {"type": "string", "minLength": 1, "maxLength": 4096}
  },
  "additionalProperties": false
}`

func init() {
	RegisterKind(KindCardDAV, Kind{Schema: cardDAVSchema, UISchema: cardDAVUISchema})
	RegisterKind(KindVCF, Kind{Schema: vcfSchema})
}
