package email

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/easycraft/kleia/internal/modules/module"
)

// ID is the module's id: the prefix of its tools and of its settings.
const ID = "email"

// KindIMAPSMTP is the generic account kind: a mail server reached over IMAP
// to read and over SMTP to send, with one username and one password.
const KindIMAPSMTP = "imap_smtp"

// KindGmail is a Gmail account: read and sent through the Gmail API, signed
// in with OAuth 2.0 in the system browser (ADR 0027). The address is the one
// Google reports at the sign-in (ADR 0028). The client is Kleia's own when
// the account names none (ADR 0041), else the user's, from their Google
// Cloud console, with its secret.
const KindGmail = "gmail"

// gmailSchema is the schema of one gmail account: the address the sign-in
// fills in and, optionally, the user's own OAuth client. The client secret
// and the refresh token are secrets: they live in the keychain, never in
// the file.
const gmailSchema = `{
  "type": "object",
  "required": ["address"],
  "properties": {
    "clientId": {"type": "string", "minLength": 1, "maxLength": 256},
    "clientsecret": {"type": "string", "format": "password"},
    "refreshtoken": {"type": "string", "format": "password"},
    "address": {"type": "string", "format": "email"}
  },
  "additionalProperties": false
}`

// gmailUISchema places the sign-in step on the address, which it fills,
// first, the optional client of the user's own after it, and hides the
// refresh token (ADR 0028, ADR 0041).
const gmailUISchema = `{
  "ui:order": ["address", "clientId", "clientsecret", "refreshtoken"],
  "address": {"ui:widget": "connect"},
  "refreshtoken": {"ui:widget": "hidden"}
}`

// KindOutlook is an Outlook or Microsoft 365 account: read and sent through
// Microsoft Graph, signed in with OAuth 2.0 on the Microsoft identity
// platform in the system browser (ADR 0027). The address is the one Graph
// reports at the sign-in (ADR 0028); the client ID is the user's own app,
// registered in their Microsoft Entra admin center: a public client, with
// no secret.
const KindOutlook = "outlook"

// outlookSchema is the schema of one outlook account: the user's app, its
// tenant ("common": any work, school or personal account), and the address
// the sign-in fills in. The refresh token is a secret: it lives in the
// keychain, never in the file.
const outlookSchema = `{
  "type": "object",
  "required": ["clientId", "address"],
  "properties": {
    "clientId": {"type": "string", "minLength": 1, "maxLength": 64},
    "tenant": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9.-]{0,63}$", "default": "common"},
    "refreshtoken": {"type": "string", "format": "password"},
    "address": {"type": "string", "format": "email"}
  },
  "additionalProperties": false
}`

// outlookUISchema places the sign-in step on the address, which it fills,
// and hides the refresh token (ADR 0028).
const outlookUISchema = `{
  "ui:order": ["clientId", "tenant", "address", "refreshtoken"],
  "address": {"ui:widget": "connect"},
  "refreshtoken": {"ui:widget": "hidden"}
}`

// KindAppleMail is one account of Apple Mail, the mail app of macOS, read
// and sent through the app's automation interface (ADR 0029). The account
// is picked among those the app reports (ADR 0028) and stored by the
// stable id the app gives it, never its name; there is no secret.
const KindAppleMail = "apple_mail"

// appleMailSchema is the schema of one apple_mail account: the id of the
// Mail account and its address, both filled in by the connect step.
const appleMailSchema = `{
  "type": "object",
  "required": ["appAccount", "address"],
  "properties": {
    "appAccount": {"type": "string", "minLength": 1, "maxLength": 512},
    "address": {"type": "string", "format": "email"}
  },
  "additionalProperties": false
}`

// appleMailUISchema places the connect step on the address and hides the
// Mail account's id, which it fills (ADR 0028).
const appleMailUISchema = `{
  "ui:order": ["address", "appAccount"],
  "address": {"ui:widget": "connect"},
  "appAccount": {"ui:widget": "hidden"}
}`

// KindOutlookClassic is one account of classic Outlook, the desktop app of
// Windows, read and sent through its COM automation (ADR 0029). The account
// is picked among those Outlook reports and stored by the StoreID of its
// delivery store, never its name; there is no secret.
const KindOutlookClassic = "outlook_classic"

// outlookClassicSchema is apple_mail's but for the account's id: a
// StoreID, hexadecimal, which may run to thousands of digits (that of a
// data file holds its path, that of an Exchange mailbox its DN). Its UI
// schema is apple_mail's.
const outlookClassicSchema = `{
  "type": "object",
  "required": ["appAccount", "address"],
  "properties": {
    "appAccount": {"type": "string", "minLength": 1, "maxLength": 4096, "pattern": "^[0-9A-Fa-f]+$"},
    "address": {"type": "string", "format": "email"}
  },
  "additionalProperties": false
}`

// imapSMTPSchema is the schema of one imap_smtp account (ADR 0009 subset):
// one address, one username and one password shared by the IMAP and the
// SMTP server. The password is a secret: it lives in the keychain, never in
// the file. imap.sentMailbox is the fallback name of the Sent folder;
// smtp.savesSentCopy says the SMTP server keeps a copy of what it sends
// itself, so none is saved (ADR 0024).
const imapSMTPSchema = `{
  "type": "object",
  "required": ["username", "address", "imap", "smtp"],
  "properties": {
    "username": {"type": "string", "minLength": 1},
    "password": {"type": "string", "format": "password"},
    "address": {"type": "string", "format": "email"},
    "imap": {
      "type": "object",
      "required": ["host"],
      "properties": {
        "host": {"type": "string", "minLength": 1},
        "port": {"type": "integer", "minimum": 1, "maximum": 65535, "default": 993},
        "security": {"type": "string", "enum": ["tls", "starttls"], "default": "tls"},
        "sentMailbox": {"type": "string", "minLength": 1, "default": "Sent"}
      },
      "additionalProperties": false
    },
    "smtp": {
      "type": "object",
      "required": ["host"],
      "properties": {
        "host": {"type": "string", "minLength": 1},
        "port": {"type": "integer", "minimum": 1, "maximum": 65535, "default": 465},
        "security": {"type": "string", "enum": ["tls", "starttls"], "default": "tls"},
        "savesSentCopy": {"type": "boolean", "default": false}
      },
      "additionalProperties": false
    }
  },
  "additionalProperties": false
}`

// Module is the email module.
type Module struct{}

var _ module.Module = Module{}

// Manifest implements module.Module. The module has no settings of its own:
// everything is in its accounts (ADR 0019). No description: the settings
// show it raw, and UI text comes from the locale files only.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		ID:           ID,
		Version:      "0.1.0",
		ConfigSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
		AccountKinds: map[string]json.RawMessage{
			KindIMAPSMTP:       json.RawMessage(imapSMTPSchema),
			KindGmail:          json.RawMessage(gmailSchema),
			KindOutlook:        json.RawMessage(outlookSchema),
			KindAppleMail:      json.RawMessage(appleMailSchema),
			KindOutlookClassic: json.RawMessage(outlookClassicSchema),
		},
		AccountUISchemas: map[string]json.RawMessage{
			KindGmail:          json.RawMessage(gmailUISchema),
			KindOutlook:        json.RawMessage(outlookUISchema),
			KindAppleMail:      json.RawMessage(appleMailUISchema),
			KindOutlookClassic: json.RawMessage(appleMailUISchema),
		},
	}
}

// Default ports of an imap_smtp account.
const (
	defaultIMAPPort = 993
	defaultSMTPPort = 465
)

// endpoint is one server of an imap_smtp account.
type endpoint struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Security Security `json:"security"`
}

// endpoints are how to reach an account's mailbox and its sending side,
// and how the copy of what it sends is kept.
type endpoints struct {
	imap, smtp Account
	sent       sentCopy
}

// sentCopy is how an account keeps the copy of what it sends (ADR 0024).
type sentCopy struct {
	// mailbox is the fallback name of the Sent folder.
	mailbox string
	// byServer: the SMTP server saves the copy itself; none is saved.
	byServer bool
}

// decodeAccount turns a validated account into how to reach its mailbox
// and its sending side, by kind; an unknown kind is ErrInvalidAccount.
func decodeAccount(kind, id string, cfg json.RawMessage) (endpoints, error) {
	switch kind {
	case KindIMAPSMTP:
		return decodeIMAPSMTP(id, cfg)
	case KindGmail:
		return decodeGmail(id, cfg)
	case KindOutlook:
		return decodeOutlook(id, cfg)
	case KindAppleMail, KindOutlookClassic:
		return decodeAppleMail(cfg)
	}
	return endpoints{}, fmt.Errorf("%w: unknown kind %q", ErrInvalidAccount, kind)
}

// decodeGmail: one account reads and sends, through the Gmail API, which
// files what it sends in the Sent folder itself (ADR 0024).
func decodeGmail(id string, cfg json.RawMessage) (endpoints, error) {
	var c struct {
		ClientID string `json:"clientId"`
		Address  string `json:"address"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		return endpoints{}, fmt.Errorf("%w: %w", ErrInvalidAccount, err)
	}
	acc := Account{Address: c.Address, OAuth: &OAuthAccount{
		ClientID:     c.ClientID,
		RefreshToken: module.AccountSecretRef(ID, id, "refreshtoken"),
	}}
	if c.ClientID != "" {
		// The user's own client, with its secret; none for Kleia's (ADR 0041).
		acc.OAuth.ClientSecret = module.AccountSecretRef(ID, id, "clientsecret")
	}
	return endpoints{imap: acc, smtp: acc, sent: sentCopy{byServer: true}}, nil
}

// decodeOutlook: one account reads and sends, through Microsoft Graph;
// Exchange files what it sends in Sent Items itself (ADR 0024). A public
// client: no client secret. The tenant defaults to "common".
func decodeOutlook(id string, cfg json.RawMessage) (endpoints, error) {
	var c struct {
		ClientID string `json:"clientId"`
		Tenant   string `json:"tenant"`
		Address  string `json:"address"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		return endpoints{}, fmt.Errorf("%w: %w", ErrInvalidAccount, err)
	}
	if c.Tenant == "" {
		c.Tenant = defaultTenant
	}
	if !tenantRe.MatchString(c.Tenant) {
		return endpoints{}, fmt.Errorf("%w: invalid tenant", ErrInvalidAccount)
	}
	acc := Account{Address: c.Address, OAuth: &OAuthAccount{
		ClientID:     c.ClientID,
		Tenant:       c.Tenant,
		RefreshToken: module.AccountSecretRef(ID, id, "refreshtoken"),
	}}
	return endpoints{imap: acc, smtp: acc, sent: sentCopy{byServer: true}}, nil
}

// decodeAppleMail: one account reads and sends, through the mail app (Apple
// Mail, classic Outlook), which files what it sends in its Sent mailbox
// itself (ADR 0029).
func decodeAppleMail(cfg json.RawMessage) (endpoints, error) {
	var c struct {
		AppAccount string `json:"appAccount"`
		Address    string `json:"address"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		return endpoints{}, fmt.Errorf("%w: %w", ErrInvalidAccount, err)
	}
	acc := Account{Address: c.Address, App: &AppAccount{AccountID: c.AppAccount}}
	return endpoints{imap: acc, smtp: acc, sent: sentCopy{byServer: true}}, nil
}

// defaultTenant is the tenant of an outlook account that names none: any
// work, school or personal Microsoft account.
const defaultTenant = "common"

// tenantRe is the form of a tenant, as the schema has it: starting with a
// letter or a digit, so never "." nor "..", which would be a path.
var tenantRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,63}$`)

// decodeIMAPSMTP turns a validated imap_smtp account into how to reach its
// two servers, which share the username, the password and the address.
func decodeIMAPSMTP(id string, cfg json.RawMessage) (endpoints, error) {
	var c struct {
		Username string `json:"username"`
		Address  string `json:"address"`
		IMAP     struct {
			endpoint
			SentMailbox string `json:"sentMailbox"`
		} `json:"imap"`
		SMTP struct {
			endpoint
			SavesSentCopy bool `json:"savesSentCopy"`
		} `json:"smtp"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		return endpoints{}, fmt.Errorf("%w: %w", ErrInvalidAccount, err)
	}
	account := func(e endpoint, port int) Account {
		acc := Account{
			Host: e.Host, Port: e.Port, Security: e.Security, Username: c.Username, Address: c.Address,
			Password: module.AccountSecretRef(ID, id, "password"),
		}
		if acc.Port == 0 {
			acc.Port = port
		}
		if acc.Security == "" {
			acc.Security = SecurityTLS
		}
		return acc
	}
	sent := sentCopy{mailbox: c.IMAP.SentMailbox, byServer: c.SMTP.SavesSentCopy}
	if sent.mailbox == "" {
		sent.mailbox = DefaultSentMailbox
	}
	return endpoints{
		imap: account(c.IMAP.endpoint, defaultIMAPPort), smtp: account(c.SMTP.endpoint, defaultSMTPPort), sent: sent,
	}, nil
}
