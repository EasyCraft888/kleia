package wails

import (
	"context"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/email"
)

// EmailAddress is a mail address with its optional display name.
type EmailAddress struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// InboxItem is a message as the inbox lists it. ID is the reference to read
// it with: "<account>[.<stamp>]:<message>" (ADR 0019).
type InboxItem struct {
	ID             string       `json:"id"`
	Account        string       `json:"account"`
	From           EmailAddress `json:"from"`
	Subject        string       `json:"subject"`
	Date           string       `json:"date"` // RFC 3339
	Seen           bool         `json:"seen"`
	HasAttachments bool         `json:"hasAttachments"`
}

// AccountFailure is an account that did not answer, by its error code.
type AccountFailure struct {
	Account string       `json:"account"`
	Error   ErrorPayload `json:"error"`
}

// InboxPage is the inbox: the messages of every enabled account, newest
// first, and the accounts that failed.
type InboxPage struct {
	Messages []InboxItem      `json:"messages"`
	Errors   []AccountFailure `json:"errors"`
}

// EmailAttachment describes an attached file; it is never downloaded.
type EmailAttachment struct {
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

// MessageView is a message as the reading view shows it. HTML is as sent:
// the interface sanitizes and sandboxes it (ADR 0022).
type MessageView struct {
	ID          string            `json:"id"`
	Account     string            `json:"account"`
	From        EmailAddress      `json:"from"`
	To          []EmailAddress    `json:"to"`
	Cc          []EmailAddress    `json:"cc"`
	Subject     string            `json:"subject"`
	Date        string            `json:"date"` // RFC 3339
	Text        string            `json:"text"`
	HTML        string            `json:"html"`
	Truncated   bool              `json:"truncated"`
	Attachments []EmailAttachment `json:"attachments"`
}

// EmailService is the email panel: it reads the mail through the module's
// use case, outside the security core — reading in the panel is the user's
// own act, not a tool call of the model.
type EmailService struct {
	inbox *email.Inbox
}

// NewEmailService creates the service.
func NewEmailService(inbox *email.Inbox) *EmailService {
	return &EmailService{inbox: inbox}
}

// List returns the newest messages of the inbox of every enabled account,
// at most limit in total. An account that fails is reported in the page,
// beside the others' messages, even when every account fails.
func (service *EmailService) List(ctx context.Context, limit int) (InboxPage, error) {
	ctx, cancel := context.WithTimeout(ctx, command.DefaultTimeout)
	defer cancel()
	page, err := service.inbox.List(ctx, email.InboxQuery{Limit: limit})
	if err != nil {
		return InboxPage{}, emailFail("", err)
	}
	out := InboxPage{
		Messages: make([]InboxItem, 0, len(page.Messages)),
		Errors:   make([]AccountFailure, 0, len(page.Errors)),
	}
	for _, listed := range page.Messages {
		out.Messages = append(out.Messages, InboxItem{
			ID: listed.Ref(), Account: listed.Account, From: emailAddress(listed.From),
			Subject: listed.Subject, Date: emailDate(listed.Date), Seen: listed.Seen, HasAttachments: listed.HasAttachments,
		})
	}
	for _, failure := range page.Errors {
		out.Errors = append(out.Errors, AccountFailure{Account: failure.Account, Error: *payload(emailError(failure.Account, failure.Err))})
	}
	return out, nil
}

// Get reads a message by the id the inbox gave it. It never marks it read.
func (service *EmailService) Get(ctx context.Context, id string) (MessageView, error) {
	ctx, cancel := context.WithTimeout(ctx, command.DefaultTimeout)
	defer cancel()
	account, _, _, _ := email.ParseRef(id) // a malformed id is refused by Get
	message, err := service.inbox.Get(ctx, id)
	if err != nil {
		return MessageView{}, emailFail(account, err)
	}
	out := MessageView{
		ID: id, Account: account, From: emailAddress(message.From),
		To: emailAddresses(message.To), Cc: emailAddresses(message.Cc),
		Subject: message.Subject, Date: emailDate(message.Date), Text: message.Text, HTML: message.HTML, Truncated: message.Truncated,
		Attachments: make([]EmailAttachment, 0, len(message.Attachments)),
	}
	for _, attachment := range message.Attachments {
		out.Attachments = append(out.Attachments, EmailAttachment{Name: attachment.Name, ContentType: attachment.ContentType, Size: attachment.Size})
	}
	return out, nil
}

// emailError gives an email error its code; any other error (a cancelled
// or expired context...) is left to Classify.
func emailError(account string, err error) error {
	if coded := email.ErrorCode(account, err); coded != nil {
		return coded //nolint:wrapcheck // already a coded error: its code is what crosses the boundary
	}
	return err
}

func emailFail(account string, err error) error {
	return fail(emailError(account, err))
}

func emailAddress(address email.Address) EmailAddress {
	return EmailAddress{Name: address.Name, Email: address.Email}
}

func emailAddresses(list []email.Address) []EmailAddress {
	out := make([]EmailAddress, 0, len(list))
	for _, address := range list {
		out = append(out, emailAddress(address))
	}
	return out
}

func emailDate(instant time.Time) string {
	return instant.UTC().Format(time.RFC3339)
}
