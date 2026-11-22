package email

import (
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/modules/module"
)

// ID is the module's id: the prefix of its tools and of its settings.
const ID = "email"

// KindIMAPSMTP is the generic account kind: a mail server reached over IMAP
// to read and over SMTP to send, with one username and one password.
const KindIMAPSMTP = "imap_smtp"

// imapSMTPSchema is the schema of one imap_smtp account (ADR 0009 subset):
// one address, one username and one password shared by the IMAP and the
// SMTP server. The password is a secret: it lives in the keychain, never in
// the file. imap.sentMailbox is the fallback name of the Sent folder;
// smtp.savesSentCopy says the SMTP server keeps a copy of what it sends
// itself, so none is saved (ADR 0017).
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
// everything is in its accounts (ADR 0012). No description: the settings
// show it raw, and UI text comes from the locale files only.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		ID:           ID,
		Version:      "0.1.0",
		ConfigSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
		AccountKinds: map[string]json.RawMessage{KindIMAPSMTP: json.RawMessage(imapSMTPSchema)},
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

// sentCopy is how an account keeps the copy of what it sends (ADR 0017).
type sentCopy struct {
	// mailbox is the fallback name of the Sent folder.
	mailbox string
	// byServer: the SMTP server saves the copy itself; none is saved.
	byServer bool
}

// decodeAccount turns a validated imap_smtp account into how to reach its
// two servers, which share the username, the password and the address.
func decodeAccount(id string, cfg json.RawMessage) (endpoints, error) {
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
