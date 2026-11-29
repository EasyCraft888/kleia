package email

// attachable are the account kinds whose Sender sends attachments (ADR
// 0085): IMAP/SMTP and Gmail, which submit the message email/compose
// renders (the mail apps and Outlook: not yet). The kind decides, before
// anything is opened or read.
var attachable = map[string]bool{KindIMAPSMTP: true, KindGmail: true}

// AttachmentsSupported tells whether an account of kind can send an email
// with attachments.
func AttachmentsSupported(kind string) bool {
	return attachable[kind]
}
