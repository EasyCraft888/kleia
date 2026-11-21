package smtp_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// sendCommand is email.send wrapped by the real core, with the given
// deadline, sending through a real Sender to fs.
func sendCommand(t *testing.T, fs *fakeServer, timeout time.Duration) *command.Command {
	t.Helper()
	cfg, err := json.Marshal(map[string]any{
		"username": testUser, "address": testAddress,
		"imap": map[string]any{"host": "127.0.0.1"}, "smtp": map[string]any{"host": "127.0.0.1", "port": fs.port},
	})
	if err != nil {
		t.Fatal(err)
	}
	settings := ports.Settings{Modules: map[string]ports.ModuleConfig{email.ID: {
		Enabled:  true,
		Accounts: map[string]ports.AccountConfig{"work": {Kind: email.KindIMAPSMTP, Config: cfg}},
	}}}
	deps := email.Deps{
		Settings: func() ports.Settings { return settings },
		OpenSender: map[string]func(email.Account) (email.Sender, error){
			email.KindIMAPSMTP: func(email.Account) (email.Sender, error) {
				return newSender(t, fs, email.SecurityTLS), nil
			},
		},
	}
	core, err := command.NewCore(command.Deps{
		Approver: &commandtest.Approver{}, Journal: &commandtest.Journal{}, Timeout: timeout,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range email.Tools(deps) {
		if h.Spec().Name != email.ToolSend {
			continue
		}
		cmd, err := core.Wrap(h)
		if err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	t.Fatal("no tool email.send")
	return nil
}

// TestStalledServerTellsTheModelTheOutcomeIsUnknown: a server that never
// confirms the message makes the send give up before the core's deadline,
// so the model reads that the email may have been sent, not a bare timeout.
func TestStalledServerTellsTheModelTheOutcomeIsUnknown(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.hold = make(chan struct{})
	defer close(fs.hold)
	cmd := sendCommand(t, fs, 400*time.Millisecond)

	res, err := cmd.Execute(context.Background(), command.Invocation{Conversation: "c1"},
		json.RawMessage(`{"to":["bob@example.test"],"subject":"Hi","body":"Hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, datas := fs.counts(); datas != 1 {
		t.Fatalf("DATA reached %d times, want the stall after DATA", datas)
	}
	text := res.Text()
	if res.Status != command.StatusFailed || !strings.Contains(text, "the outcome is unknown") {
		t.Errorf("model reads %q (status %s), want the outcome-unknown note", text, res.Status)
	}
	if res.Status == command.StatusTimeout {
		t.Errorf("the core's generic timeout won over the handler: %q", text)
	}
}
