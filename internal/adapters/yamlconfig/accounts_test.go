package yamlconfig_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
)

const withAccounts = `version: 1
modules:
  email:
    enabled: true
    accounts:
      work:
        kind: imap_smtp
        stamp: 0123456789abcdef
        config:
          username: alice@work.test
          imap: {host: imap.work.test, port: 993, security: tls}
      home:
        kind: imap_smtp
`

// TestAccountsRoundTrip: modules.<id>.accounts.<accountId> is read as
// {kind, config} and written back the same (ADR 0019).
func TestAccountsRoundTrip(t *testing.T) {
	s, problems := yamlconfig.Parse([]byte(withAccounts))
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	accounts := s.Modules["email"].Accounts
	if len(accounts) != 2 || accounts["work"].Kind != "imap_smtp" || accounts["home"].Kind != "imap_smtp" {
		t.Fatalf("accounts = %+v", accounts)
	}
	var cfg struct {
		Username string `json:"username"`
		IMAP     struct {
			Host string `json:"host"`
			Port int    `json:"port"`
		} `json:"imap"`
	}
	if err := json.Unmarshal(accounts["work"].Config, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Username != "alice@work.test" || cfg.IMAP.Host != "imap.work.test" || cfg.IMAP.Port != 993 {
		t.Errorf("work config = %s", accounts["work"].Config)
	}
	if accounts["home"].Config != nil {
		t.Errorf("home config = %s, want none", accounts["home"].Config)
	}

	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	again, problems := yamlconfig.Parse(data)
	if len(problems) > 0 {
		t.Fatalf("problems after a round trip: %v\n%s", problems, data)
	}
	got := again.Modules["email"].Accounts
	if len(got) != 2 || got["work"].Kind != "imap_smtp" || got["work"].Stamp != "0123456789abcdef" || got["home"].Stamp != "" {
		t.Fatalf("accounts after a round trip = %+v", got)
	}
	var a, b any
	_ = json.Unmarshal(accounts["work"].Config, &a)
	_ = json.Unmarshal(got["work"].Config, &b)
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Errorf("work config after a round trip = %s, want %s", jb, ja)
	}
}

// TestAccountUnknownKeyIsRefused: the account entry is decoded strictly.
func TestAccountUnknownKeyIsRefused(t *testing.T) {
	bad := strings.Replace(withAccounts, "      home:\n        kind: imap_smtp\n", "      home:\n        kind: imap_smtp\n        password: hunter2\n", 1)
	if _, problems := yamlconfig.Parse([]byte(bad)); len(problems) == 0 {
		t.Error("an unknown key of an account was accepted")
	}
}
