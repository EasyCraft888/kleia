package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/email"
)

// fakeSender records what it is asked to send.
type fakeSender struct {
	err  error
	copy []byte // the copy the receipt carries

	mu     sync.Mutex
	drafts []email.Draft
}

func (s *fakeSender) Send(_ context.Context, d email.Draft) (email.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drafts = append(s.drafts, d)
	if s.err != nil {
		return email.Receipt{}, s.err
	}
	return email.Receipt{MessageIDHeader: "<id@mail.test>", Copy: s.copy}, nil
}

// sendWorld is a world whose accounts send through one fake sender.
type sendWorld struct {
	*world
	sender  *fakeSender
	openErr error
	smtp    []email.Account
}

func newSendWorld(accounts ...string) *sendWorld {
	boxes := map[string]*fakeBox{}
	for _, a := range accounts {
		boxes[a] = &fakeBox{}
	}
	return &sendWorld{world: newWorld(boxes), sender: &fakeSender{}}
}

func (w *sendWorld) deps() email.Deps {
	d := w.world.deps()
	d.OpenSender = map[string]func(email.Account) (email.Sender, error){
		email.KindIMAPSMTP: func(acc email.Account) (email.Sender, error) {
			w.smtp = append(w.smtp, acc)
			if w.openErr != nil {
				return nil, w.openErr
			}
			return w.sender, nil
		},
	}
	return d
}

func sendTool(t *testing.T, d email.Deps) (command.Handler, command.Preparer) {
	t.Helper()
	for _, h := range email.Tools(d) {
		if h.Spec().Name == email.ToolSend {
			p, ok := h.(command.Preparer)
			if !ok {
				t.Fatal("email.send does not prepare its arguments")
			}
			return h, p
		}
	}
	t.Fatal("no tool email.send")
	return nil, nil
}

func TestSendPrepareFillsTheOnlyAccount(t *testing.T) {
	w := newSendWorld("work")
	_, p := sendTool(t, w.deps())

	got, err := p.Prepare(context.Background(), json.RawMessage(`{"to":["bob@example.test"],"subject":"Hi","body":"Hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	var args map[string]any
	if err := json.Unmarshal(got.Args, &args); err != nil {
		t.Fatalf("prepared args %s: %v", got.Args, err)
	}
	if args["account"] != "work" || args["subject"] != "Hi" || args["body"] != "Hello" {
		t.Errorf("prepared args = %s", got.Args)
	}
	// The window shows the account's address, not only its id.
	if got.Details[email.DetailFrom] != "work@mail.test" {
		t.Errorf("details = %v", got.Details)
	}

	// An account already named is left as it is; its address is still shown.
	got, err = p.Prepare(context.Background(), json.RawMessage(`{"account":"work","to":["bob@example.test"],"subject":"Hi","body":"Hello"}`))
	if err != nil || got.Args != nil || got.Details[email.DetailFrom] != "work@mail.test" {
		t.Errorf("named account: prepared %s %v, err %v", got.Args, got.Details, err)
	}
}

func TestSendPrepareRefusals(t *testing.T) {
	two := newSendWorld("work", "home")
	none := newSendWorld()
	cases := []struct {
		name    string
		deps    email.Deps
		args    string
		invalid bool
		want    string
	}{
		{"two accounts, none named", two.deps(), `{"to":["b@x.test"],"subject":"s","body":"b"}`, true, "home, work"},
		{"unknown account", two.deps(), `{"account":"travel","to":["b@x.test"],"subject":"s","body":"b"}`, true, "home, work"},
		{"no account", none.deps(), `{"to":["b@x.test"],"subject":"s","body":"b"}`, false, email.ErrNoAccount.Error()},
		{"not an object", two.deps(), `[]`, true, ""},
		{"account not a string", two.deps(), `{"account":3}`, true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, p := sendTool(t, c.deps)
			_, err := p.Prepare(context.Background(), json.RawMessage(c.args))
			if err == nil || errors.Is(err, command.ErrInvalidArgs) != c.invalid || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want invalid %v naming %q", err, c.invalid, c.want)
			}
		})
	}
}

func TestSendRunSendsFromTheAccount(t *testing.T) {
	w := newSendWorld("work", "home")
	h, _ := sendTool(t, w.deps())

	v, err := run(t, h, `{"account":"work","to":["bob@example.test","carol@example.test"],"cc":["Bob@example.test"],`+
		`"bcc":["dave@example.test"],"subject":"Lunch","body":"Friday?"}`)
	if err != nil {
		t.Fatal(err)
	}
	if v["sent"] != true || v["recipients"] != float64(3) || v["messageId"] != "<id@mail.test>" {
		t.Errorf("result = %v", v)
	}
	if len(w.smtp) != 1 || w.smtp[0].Host != "smtp.work.test" || w.smtp[0].Port != 465 ||
		w.smtp[0].Security != email.SecurityTLS || w.smtp[0].Address != "work@mail.test" || w.smtp[0].Username != "work@test" {
		t.Fatalf("opened %+v", w.smtp)
	}
	d := w.sender.drafts[0]
	if d.From != (email.Address{Email: "work@mail.test"}) || d.Subject != "Lunch" || d.Text != "Friday?" ||
		len(d.To) != 2 || len(d.Cc) != 1 || len(d.Bcc) != 1 {
		t.Errorf("draft = %+v", d)
	}
}

func TestSendRunFailures(t *testing.T) {
	const ok = `{"account":"work","to":["bob@example.test"],"subject":"s","body":"b"}`
	cases := []struct {
		name    string
		args    string
		send    error
		open    error
		invalid bool
		want    string
	}{
		{"no recipient", `{"account":"work","to":[],"subject":"s","body":"b"}`, nil, nil, true, email.ErrNoRecipient.Error()},
		{"edited to an unknown account", `{"account":"travel","to":["b@x.test"],"subject":"s","body":"b"}`, nil, nil, true, "travel"},
		{"edited to no account, several enabled", `{"to":["b@x.test"],"subject":"s","body":"b"}`, nil, nil, true, "home, work"},
		{"not an object", `[]`, nil, nil, true, ""},
		{"refused", ok, fmt.Errorf("%w (code 550): secret server text", email.ErrSendRefused), nil, false, email.ErrSendRefused.Error()},
		{"invalid draft", ok, fmt.Errorf("%w: line break", email.ErrInvalidDraft), nil, true, email.ErrInvalidDraft.Error()},
		{"timeout", ok, fmt.Errorf("email: %w", context.DeadlineExceeded), nil, false, "the outcome is unknown"},
		{"broken after the data", ok, fmt.Errorf("%w: reset", email.ErrOutcomeUnknown), nil, false, "the outcome is unknown"},
		{"cannot open", ok, nil, fmt.Errorf("%w: bad port", email.ErrInvalidAccount), false, email.ErrInvalidAccount.Error()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newSendWorld("work", "home")
			w.sender.err, w.openErr = c.send, c.open
			h, _ := sendTool(t, w.deps())
			_, err := h.Run(context.Background(), json.RawMessage(c.args))
			if err == nil || errors.Is(err, command.ErrInvalidArgs) != c.invalid || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want invalid %v saying %q", err, c.invalid, c.want)
			}
			if strings.Contains(err.Error(), "secret server text") {
				t.Errorf("the server's text reaches the model: %v", err)
			}
			// Run alone: that the note reaches the model through the core is
			// tested with a stalling server in the smtp package.
			if errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("a timeout of the send must be ErrOutcomeUnknown, not a deadline: %v", err)
			}
			if c.send != nil && len(w.sender.drafts) != 1 {
				t.Errorf("sent %d times, want once: never retried", len(w.sender.drafts))
			}
		})
	}
}

func TestSendRunWithoutSenderOpener(t *testing.T) {
	w := newSendWorld("work")
	d := w.deps()
	d.OpenSender = nil
	h, _ := sendTool(t, d)
	_, err := h.Run(context.Background(), json.RawMessage(`{"to":["b@x.test"],"subject":"s","body":"b"}`))
	if err == nil || !strings.Contains(err.Error(), email.ErrInvalidAccount.Error()) {
		t.Errorf("err = %v", err)
	}
}

func TestDraftRecipientsAreDeduplicated(t *testing.T) {
	d := email.Draft{
		To:  []email.Address{{Email: "bob@x.test"}, {Email: "carol@x.test"}},
		Cc:  []email.Address{{Email: "BOB@x.test"}, {Email: "erin@x.test"}},
		Bcc: []email.Address{{Email: "carol@x.test"}, {Email: "dave@x.test"}},
	}
	want := []string{"bob@x.test", "carol@x.test", "erin@x.test", "dave@x.test"}
	if got := d.Recipients(); !slices.Equal(got, want) {
		t.Errorf("recipients = %v, want %v", got, want)
	}
	if got := (email.Draft{}).Recipients(); len(got) != 0 {
		t.Errorf("no recipient: %v", got)
	}
}
