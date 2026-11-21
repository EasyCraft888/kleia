package email

import (
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/modules/module"
)

// ID is the module's id: the prefix of its tools and of its settings.
const ID = "email"

// KindIMAPSMTP is the generic account kind: a mail server reached over IMAP
// (and SMTP, E10-3), with one username and one password.
const KindIMAPSMTP = "imap_smtp"

// imapSMTPSchema is the schema of one imap_smtp account (ADR 0009 subset).
// The password is a secret: it lives in the keychain, never in the file.
const imapSMTPSchema = `{
  "type": "object",
  "required": ["username", "imap"],
  "properties": {
    "username": {"type": "string", "minLength": 1},
    "password": {"type": "string", "format": "password"},
    "imap": {
      "type": "object",
      "required": ["host"],
      "properties": {
        "host": {"type": "string", "minLength": 1},
        "port": {"type": "integer", "minimum": 1, "maximum": 65535, "default": 993},
        "security": {"type": "string", "enum": ["tls", "starttls"], "default": "tls"}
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

// Default IMAP settings of an imap_smtp account.
const (
	defaultIMAPPort = 993
)

// decodeAccount turns a validated imap_smtp account into how to reach it.
func decodeAccount(id string, cfg json.RawMessage) (Account, error) {
	var c struct {
		Username string `json:"username"`
		IMAP     struct {
			Host     string   `json:"host"`
			Port     int      `json:"port"`
			Security Security `json:"security"`
		} `json:"imap"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		return Account{}, fmt.Errorf("%w: %w", ErrInvalidAccount, err)
	}
	acc := Account{
		Host: c.IMAP.Host, Port: c.IMAP.Port, Security: c.IMAP.Security, Username: c.Username,
		Password: module.AccountSecretRef(ID, id, "/password"),
	}
	if acc.Port == 0 {
		acc.Port = defaultIMAPPort
	}
	if acc.Security == "" {
		acc.Security = SecurityTLS
	}
	return acc, nil
}
