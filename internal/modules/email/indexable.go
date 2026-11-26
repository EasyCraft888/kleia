package email

// indexable are the account kinds whose mail can be indexed (ADR 0068):
// IMAP only for now (Gmail and Outlook: E24-8; the mail apps: not yet).
// The kind decides, before anything is opened: no keychain, no app is
// reached for the others.
var indexable = map[string]bool{KindIMAPSMTP: true}

// IndexingSupported tells whether the mail of an account of kind can be
// indexed by the semantic search.
func IndexingSupported(kind string) bool {
	return indexable[kind]
}
