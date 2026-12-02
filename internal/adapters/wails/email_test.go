package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// mailbox is a mailbox in memory, or a failing one.
type mailbox struct {
	summaries []email.Summary
	message   email.Message
	err       error
}

func (mailbox mailbox) List(context.Context, email.Query) ([]email.Summary, error) {
	return mailbox.summaries, mailbox.err
}

func (mailbox mailbox) Search(context.Context, email.SearchQuery) ([]email.Summary, error) {
	return mailbox.summaries, mailbox.err
}

func (mailbox mailbox) Get(ctx context.Context, id email.MessageID) (email.Message, error) {
	if err := ctx.Err(); err != nil {
		return email.Message{}, err
	}
	if mailbox.err != nil {
		return email.Message{}, mailbox.err
	}
	if id != mailbox.message.ID {
		return email.Message{}, fmt.Errorf("imap: %w", email.ErrMessageNotFound)
	}
	return mailbox.message, nil
}

func (mailbox mailbox) Headers(context.Context, email.MessageID) (email.Headers, error) {
	return email.Headers{}, errors.New("the panel never reads headers")
}

// emailService serves the mailboxes, one account each, by account id.
func emailService(boxes map[string]mailbox) *wails.EmailService {
	accounts := map[string]ports.AccountConfig{}
	for id := range boxes {
		config, _ := json.Marshal(map[string]any{
			"username": id + "@test", "address": id + "@mail.test",
			"imap": map[string]any{"host": id}, "smtp": map[string]any{"host": "smtp." + id},
		})
		accounts[id] = ports.AccountConfig{Kind: email.KindIMAPSMTP, Config: config}
	}
	settings := ports.Settings{Modules: map[string]ports.ModuleConfig{email.ID: {Enabled: true, Accounts: accounts}}}
	return wails.NewEmailService(email.NewInbox(email.Deps{
		Settings: func() ports.Settings { return settings },
		Open: map[string]func(email.Account) (email.Mailbox, error){
			email.KindIMAPSMTP: func(account email.Account) (email.Mailbox, error) { return boxes[account.Host], nil },
		},
	}))
}

func TestEmailListReportsEveryFailingAccountWithoutRefusing(t *testing.T) {
	service := emailService(map[string]mailbox{
		"home": {err: fmt.Errorf("imap: %w", email.ErrUnreachable)},
		"work": {err: fmt.Errorf("imap: %w", email.ErrAuthFailed)},
	})
	page, err := service.List(context.Background(), 50)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(page)
	want := `{"messages":[],"errors":[` +
		`{"account":"home","error":{"code":"email.unreachable","params":{"account":"home"}}},` +
		`{"account":"work","error":{"code":"email.auth_failed","params":{"account":"work"}}}]}`
	if string(raw) != want {
		t.Errorf("page = %s\nwant   %s", raw, want)
	}
}

func TestEmailListRefusesAnInvalidLimitAsInternal(t *testing.T) {
	service := emailService(map[string]mailbox{"work": {}})
	_, err := service.List(context.Background(), email.MaxLimit+1)
	if got := code(err); got != errcode.Internal {
		t.Errorf("code = %s", got)
	}
}

func TestEmailGetReturnsTheMessageView(t *testing.T) {
	date := time.Date(2026, 11, 20, 10, 0, 0, 0, time.FixedZone("CET", 3600))
	service := emailService(map[string]mailbox{"work": {message: email.Message{
		ID: "7", From: email.Address{Name: "Bob", Email: "bob@work.test"},
		Cc:      []email.Address{{Email: "carol@work.test"}},
		Subject: "Report", Date: date, Text: "Hi", Truncated: true,
		Attachments: []email.Attachment{{Name: "a.pdf", ContentType: "application/pdf", Size: 3}},
	}}})
	message, err := service.Get(context.Background(), "work:7")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(message)
	want := `{"id":"work:7","account":"work","from":{"name":"Bob","email":"bob@work.test"},"to":[],` +
		`"cc":[{"name":"","email":"carol@work.test"}],"subject":"Report","date":"2026-11-20T09:00:00Z",` +
		`"text":"Hi","html":"","truncated":true,"attachments":[{"name":"a.pdf","contentType":"application/pdf","size":3}]}`
	if string(raw) != want {
		t.Errorf("view = %s\nwant   %s", raw, want)
	}
}

func TestEmailGetRefusesWithTheEmailCodes(t *testing.T) {
	service := emailService(map[string]mailbox{"work": {}})
	for id, want := range map[string]errcode.Code{
		"no-colon": errcode.EmailInvalidMessageID,
		"work:404": errcode.EmailMessageNotFound,
	} {
		_, err := service.Get(context.Background(), id)
		if got := code(err); got != want {
			t.Errorf("Get(%q) code = %s, want %s", id, got, want)
		}
	}
}

func TestEmailGetCancelledIsCancelled(t *testing.T) {
	service := emailService(map[string]mailbox{"work": {}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := service.Get(ctx, "work:1")
	if got := code(err); got != errcode.Cancelled {
		t.Errorf("code = %s", got)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cause lost: %v", err)
	}
}
