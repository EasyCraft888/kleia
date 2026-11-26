package email

import (
	"context"
	"errors"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Mailbox reads one account's mail. It only looks: no implementation changes
// the server's state (flags, folders, messages).
type Mailbox interface {
	// List returns the summaries of one mailbox, newest first.
	List(ctx context.Context, q Query) ([]Summary, error)
	// Search returns the summaries of the messages of one mailbox that match
	// every criterion of q, newest first.
	Search(ctx context.Context, q SearchQuery) ([]Summary, error)
	// Get reads one message, by the ID a List or a Search returned.
	Get(ctx context.Context, id MessageID) (Message, error)
	// Headers reads what a reply needs of one message, by the ID a List or
	// a Search returned: no body (ADR 0026).
	Headers(ctx context.Context, id MessageID) (Headers, error)
}

// LimitedSearch is a Mailbox whose search, for some criteria, scans only a
// window of its matches: Outlook's search, since Graph gives only the
// matches it ranks first and cannot search by read state. When that window
// was full, other messages may match too, and email.search tells the model
// so (its "limits").
type LimitedSearch interface {
	// SearchLimited is Search, and the size of the window it scanned when
	// that window was full; 0 when the search reached every match.
	SearchLimited(ctx context.Context, q SearchQuery) ([]Summary, int, error)
}

// IDLister is a Mailbox that lists the ids of its messages, for the
// semantic search's index (ADR 0068): every message of some folders since
// a date, with what the rules of an email source look at. A Mailbox
// without it cannot be indexed (email.indexing_unsupported).
type IDLister interface {
	ListIDs(ctx context.Context, q IDQuery) ([]Entry, error)
}

// SessionReader is a Mailbox that reads several messages over one
// connection, for the indexing (ADR 0068): ReadSession logs in once, then
// read gets messages through get, as Get would, until it returns. An error
// of the connection fails the session; an error of read is returned as it
// is.
type SessionReader interface {
	ReadSession(ctx context.Context, read func(get func(MessageID) (Message, error)) error) error
}

// FolderLister is a Mailbox that lists its folders (or labels), for the
// choice of an email source's folders in the settings (ADR 0068).
type FolderLister interface {
	// Folders are the names of the account's selectable folders.
	Folders(ctx context.Context) ([]string, error)
}

// IDQuery selects the messages ListIDs returns.
type IDQuery struct {
	// Mailboxes are the folders to list; empty is every folder of the
	// account. A folder the account does not have lists nothing.
	Mailboxes []string
	// Since keeps the messages dated that day or later, by day, as a
	// search does; zero keeps them all. The caller checks the exact
	// instant.
	Since time.Time
}

// Entry is a message as ListIDs lists it.
type Entry struct {
	ID MessageID
	// Folders are the folders (or labels) it is in.
	Folders []string
	From    Address
	Date    time.Time
	// Version is the provider's version of a message that can change
	// behind its id (an Outlook draft edited); empty when it cannot (an
	// IMAP UID, a Gmail id name one version). A new version is read again.
	Version string
}

// Security is how the connection to the mail server is encrypted. The empty
// value means SecurityTLS.
type Security string

// Supported securities. There is no plaintext option.
const (
	SecurityTLS      Security = "tls"      // implicit TLS (port 993 style)
	SecurityStartTLS Security = "starttls" // plaintext greeting, then STARTTLS
)

// Account is how to reach one mail server of an account: its mailbox (IMAP)
// or its sending side (SMTP), or the provider of an OAuth account. The
// password and the tokens are references to the secret store, never the
// secrets themselves.
type Account struct {
	Host     string
	Port     int
	Security Security
	Username string
	Password ports.SecretRef
	// Address is the account's own mail address: the sender of what it
	// sends, and the domain of its Message-IDs.
	Address string
	// OAuth is set for an account signed in with OAuth 2.0 (gmail, outlook,
	// ADR 0027); nil otherwise.
	OAuth *OAuthAccount
	// App is set for an account of a mail app installed on the machine
	// (apple_mail, ADR 0029); nil otherwise.
	App *AppAccount
}

// AppAccount is the account of a mail app an account reads and sends
// through (ADR 0029).
type AppAccount struct {
	// AccountID is the stable id the app gives the account, never its name.
	AccountID string
}

// OAuthAccount is the OAuth 2.0 client of an account and the keychain
// references of its secrets (ADR 0027).
type OAuthAccount struct {
	// ClientID is the user's own OAuth client (outlook), a public one;
	// empty for the provider's default one, Kleia's (gmail, ADR 0042).
	ClientID string
	// Tenant is the directory of a Microsoft account ("common" by
	// default); empty for Google.
	Tenant string
	// RefreshToken is the keychain reference of the refresh token.
	RefreshToken ports.SecretRef
}

// Query selects the messages List returns.
type Query struct {
	// Mailbox is the folder to list; empty means the inbox.
	Mailbox string
	// Limit is the maximum number of summaries: 0 means DefaultLimit, it
	// must not exceed MaxLimit.
	Limit int
}

// SearchQuery selects the messages Search returns: those matching every
// criterion set. At least one criterion is required (ErrInvalidQuery).
type SearchQuery struct {
	// Query is the mailbox and the limit, with the bounds of List.
	Query
	// Text is searched in the headers and the body.
	Text string
	// From is searched in the sender.
	From string
	// Since and Before bound the message's date, by day only: Since is
	// inclusive, Before exclusive.
	Since, Before time.Time
	// UnseenOnly keeps the unread messages only.
	UnseenOnly bool
}

// Empty tells whether no criterion is set.
func (q SearchQuery) Empty() bool {
	return q.Text == "" && q.From == "" && q.Since.IsZero() && q.Before.IsZero() && !q.UnseenOnly
}

// Bounds of Query.Limit.
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// MaxPartBytes is the size above which the text or the HTML of a message is
// cut (Message.Truncated).
const MaxPartBytes = 1 << 20

// MessageID identifies a message within an account. It is opaque: only the
// adapter that produced it can read it.
type MessageID string

// Address is a mail address with its optional display name.
type Address struct {
	Name  string
	Email string
}

// Summary is a message as listed.
type Summary struct {
	ID             MessageID
	From           Address
	Subject        string
	Date           time.Time
	Seen           bool
	HasAttachments bool
}

// Message is a message as read: headers decoded, text and HTML in UTF-8,
// attachments described but never downloaded.
type Message struct {
	ID      MessageID
	From    Address
	To      []Address
	Cc      []Address
	Subject string
	Date    time.Time
	Text    string
	// HTML is returned as sent, never sanitized here.
	HTML string
	// Truncated is set when Text or HTML was cut at MaxPartBytes.
	Truncated   bool
	Attachments []Attachment
}

// Headers are what a reply needs of the message it answers (ADR 0026): its
// sender, subject and date, shown in the approval, and its ids, angle
// brackets included, as the server gave them. The ids are external input:
// the reply keeps only those of a valid form (ValidMessageID).
type Headers struct {
	From       Address
	Subject    string
	Date       time.Time
	MessageID  string
	InReplyTo  []string
	References []string
}

// Attachment describes an attached file. Size is the size announced by the
// server, which may be the encoded size.
type Attachment struct {
	Name        string
	ContentType string
	Size        int64
}

// Errors of the port. Implementations wrap them with %w.
var (
	ErrInvalidAccount   = errors.New("email: invalid account")
	ErrAuthFailed       = errors.New("email: authentication failed")
	ErrUnreachable      = errors.New("email: server unreachable")
	ErrTLS              = errors.New("email: secure connection failed")
	ErrMessageNotFound  = errors.New("email: message not found")
	ErrInvalidMessageID = errors.New("email: invalid message ID")
	ErrInvalidQuery     = errors.New("email: invalid query")
)

// Errors of an account of a mail app (ADR 0029). Implementations wrap them
// with %w.
var (
	// ErrAutomationDenied: the OS refuses Kleia the control of the app.
	ErrAutomationDenied = errors.New("email: the system does not allow Kleia to control the mail app")
	// ErrAppUnavailable: the mail app is not available on this computer.
	ErrAppUnavailable = errors.New("email: the mail app is not available on this computer")
	// ErrAppAccountMissing: the app no longer holds the account.
	ErrAppAccountMissing = errors.New("email: the mail app no longer holds this account")
)
