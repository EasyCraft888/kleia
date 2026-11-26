package email

// indexable are the account kinds whose mail can be indexed (ADR 0068):
// IMAP, Gmail and Outlook (the mail apps: not yet).
// The kind decides, before anything is opened: no keychain, no app is
// reached for the others.
var indexable = map[string]bool{KindIMAPSMTP: true, KindGmail: true, KindOutlook: true}

// IndexingSupported tells whether the mail of an account of kind can be
// indexed by the semantic search.
func IndexingSupported(kind string) bool {
	return indexable[kind]
}
