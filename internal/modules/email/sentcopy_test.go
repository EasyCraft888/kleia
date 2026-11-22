package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// fakeFolder is a Sent folder in memory: it records what it saves, fails,
// or blocks until its context ends.
type fakeFolder struct {
	err   error
	block bool

	mu    sync.Mutex
	saved [][]byte
}

func (f *fakeFolder) Save(ctx context.Context, msg []byte) error {
	if f.block {
		<-ctx.Done()
		return fmt.Errorf("imap: %w", ctx.Err())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved = append(f.saved, msg)
	return f.err
}

// copyWorld is one account "work" that sends through a fake sender whose
// receipt carries a copy, and saves it in a fake Sent folder.
type copyWorld struct {
	*sendWorld
	folder   *fakeFolder
	openErr  error
	smtp     map[string]any // extra smtp settings
	imap     map[string]any // extra imap settings
	fallback []string       // the fallback names the folder was opened with
}

func newCopyWorld() *copyWorld {
	return &copyWorld{sendWorld: newSendWorld("work"), folder: &fakeFolder{}, smtp: map[string]any{}, imap: map[string]any{}}
}

func (w *copyWorld) deps() email.Deps {
	d := w.sendWorld.deps()
	d.Settings = func() ports.Settings {
		imap := map[string]any{"host": "work.test"}
		smtp := map[string]any{"host": "smtp.work.test"}
		for k, v := range w.imap {
			imap[k] = v
		}
		for k, v := range w.smtp {
			smtp[k] = v
		}
		cfg, _ := json.Marshal(map[string]any{"username": "work@test", "address": "work@mail.test", "imap": imap, "smtp": smtp})
		return ports.Settings{Modules: map[string]ports.ModuleConfig{email.ID: {Enabled: true, Accounts: map[string]ports.AccountConfig{
			"work": {Kind: email.KindIMAPSMTP, Config: cfg},
		}}}}
	}
	d.OpenSentFolder = map[string]func(email.Account, string) (email.SentFolder, error){
		email.KindIMAPSMTP: func(acc email.Account, fallback string) (email.SentFolder, error) {
			if acc.Host != "work.test" {
				return nil, fmt.Errorf("opened %s, not the mailbox", acc.Host)
			}
			w.fallback = append(w.fallback, fallback)
			if w.openErr != nil {
				return nil, w.openErr
			}
			return w.folder, nil
		},
	}
	return d
}

const sendArgs = `{"account":"work","to":["bob@example.test"],"subject":"s","body":"b"}`

// copyRun runs email.send and reads what the model is told.
func copyRun(ctx context.Context, t *testing.T, d email.Deps) (command.Output, map[string]any) {
	t.Helper()
	h, _ := sendTool(t, d)
	out, err := h.Run(ctx, json.RawMessage(sendArgs))
	if err != nil {
		t.Fatalf("a sent email failed: %v", err)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out.Text), &v); err != nil || v["sent"] != true {
		t.Fatalf("result %q: %v", out.Text, err)
	}
	return out, v
}

func TestSentCopyIsSaved(t *testing.T) {
	w := newCopyWorld()
	w.sender.copy = []byte("the copy")
	out, v := copyRun(context.Background(), t, w.deps())
	if v["sentCopy"] != email.SentCopySaved || v["sentCopyError"] != nil || out.Warnings != nil {
		t.Errorf("result %v, warnings %v", v, out.Warnings)
	}
	if len(w.folder.saved) != 1 || string(w.folder.saved[0]) != "the copy" || w.fallback[0] != email.DefaultSentMailbox {
		t.Errorf("saved %q in %v", w.folder.saved, w.fallback)
	}

	// A fallback name of the account's own.
	w.imap["sentMailbox"] = "Envoyés"
	copyRun(context.Background(), t, w.deps())
	if w.fallback[1] != "Envoyés" {
		t.Errorf("fallback %v", w.fallback)
	}
}

func TestSentCopySkippedWhenTheServerKeepsIt(t *testing.T) {
	w := newCopyWorld()
	w.smtp["savesSentCopy"] = true
	out, v := copyRun(context.Background(), t, w.deps())
	if v["sentCopy"] != email.SentCopySkipped || out.Warnings != nil || len(w.fallback) != 0 {
		t.Errorf("result %v, warnings %v, opened %v", v, out.Warnings, w.fallback)
	}
}

func TestSentCopyFailures(t *testing.T) {
	cases := []struct {
		name    string
		save    error
		open    error
		noOpen  bool
		want    string
		secrets string
	}{
		{name: "not found", save: fmt.Errorf("%w: %q", email.ErrSentFolderNotFound, "Sent"), want: `folder "Sent" not found`},
		{name: "refused", save: fmt.Errorf("%w (code OVERQUOTA)", email.ErrSentCopyRefused), want: "refused to store it"},
		{name: "unreachable", save: fmt.Errorf("%w: secret server text", email.ErrUnreachable), want: "server unreachable", secrets: "secret server text"},
		{name: "cannot open", open: fmt.Errorf("%w: port", email.ErrInvalidAccount), want: "invalid account"},
		{name: "no opener", noOpen: true, want: "cannot save a copy"},
		{name: "other", save: errors.New("secret server text"), want: "the account failed", secrets: "secret server text"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newCopyWorld()
			w.folder.err, w.openErr = c.save, c.open
			d := w.deps()
			if c.noOpen {
				d.OpenSentFolder = nil
			}
			out, v := copyRun(context.Background(), t, d)
			reason, _ := v["sentCopyError"].(string)
			if v["sentCopy"] != email.SentCopyFailed || !strings.HasPrefix(reason, "the copy to the Sent folder failed: ") ||
				!strings.Contains(reason, c.want) {
				t.Errorf("result %v, want a reason with %q", v, c.want)
			}
			if c.secrets != "" && strings.Contains(out.Text, c.secrets) {
				t.Errorf("the server's text reaches the model: %s", out.Text)
			}
			if len(out.Warnings) != 1 || out.Warnings[0] != email.WarningSentCopyFailed {
				t.Errorf("warnings %v", out.Warnings)
			}
		})
	}
}

// TestSentCopyBudget: with 3 s left, the copy has min(SentCopyTimeout,
// deadline − 2 s): a folder that never answers fails the copy, not the
// email, and Run answers before the deadline.
func TestSentCopyBudget(t *testing.T) {
	w := newCopyWorld()
	w.folder.block = true
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	out, v := copyRun(ctx, t, w.deps())
	took := time.Since(start)
	if v["sentCopy"] != email.SentCopyFailed || v["sentCopyError"] != "the copy to the Sent folder failed: the Sent folder did not answer in time" {
		t.Errorf("result %v", v)
	}
	if took > 2500*time.Millisecond || ctx.Err() != nil {
		t.Errorf("Run took %s, past its budget", took)
	}
	if len(out.Warnings) != 1 {
		t.Errorf("warnings %v", out.Warnings)
	}

	// No time left: nothing is opened.
	w = newCopyWorld()
	short, cancelShort := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancelShort()
	_, v = copyRun(short, t, w.deps())
	if v["sentCopyError"] != "the copy to the Sent folder failed: no time left to save the copy" || len(w.fallback) != 0 {
		t.Errorf("result %v, opened %v", v, w.fallback)
	}
}

// TestNoCopyOfAnUnsentEmail: an email refused, or whose outcome is unknown,
// is never copied.
func TestNoCopyOfAnUnsentEmail(t *testing.T) {
	for _, err := range []error{email.ErrSendRefused, email.ErrOutcomeUnknown} {
		w := newCopyWorld()
		w.sender.err = err
		h, _ := sendTool(t, w.deps())
		if _, runErr := h.Run(context.Background(), json.RawMessage(sendArgs)); runErr == nil || len(w.fallback) != 0 {
			t.Errorf("%v: run %v, opened %v", err, runErr, w.fallback)
		}
	}
}
