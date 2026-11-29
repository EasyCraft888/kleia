package email

import "time"

// WithCheckTimeout shortens the per-side deadline of the connection test.
func (t *AccountTester) WithCheckTimeout(d time.Duration) *AccountTester {
	t.timeout = d
	return t
}

// Internals of replies, for the unit tests.
var (
	ReplyThread  = replyThread
	DetailText   = detailText
	ReplySubject = replySubject
)

// Internals of the attachments, for the unit tests.
var (
	ContentType = contentType
	HashFile    = hashFile
	ErrChanged  = errChanged
)

// Internals of the limit of an account, for the unit tests.
var (
	AttachmentsLimit  = attachmentsLimit
	RequestLimit      = requestLimit
	SendMailEstimate  = sendMailEstimate
	CheckAccountLimit = checkAccountLimit
	CheckNames        = checkNames
)
