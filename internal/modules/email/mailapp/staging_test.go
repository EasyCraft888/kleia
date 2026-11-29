package mailapp_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/mailapp"
	"github.com/easycraft/kleia/internal/modules/email/mailapp/mailapptest"
)

// reading is a bridge that reads the files a send script is given, as the
// app does when the script runs, then answers as the fixtures do.
type reading struct {
	*mailapptest.Bridge
	mu   sync.Mutex
	read map[string]string // path → content found
}

func (r *reading) Run(ctx context.Context, s mailapp.Script, in any, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	var v struct {
		Attachments []string `json:"attachments"`
	}
	_ = json.Unmarshal(raw, &v)
	r.mu.Lock()
	for _, p := range v.Attachments {
		data, err := os.ReadFile(p) // #nosec G304 -- a staged copy of the test
		if err == nil {
			r.read[p] = string(data)
		}
	}
	r.mu.Unlock()
	return r.Bridge.Run(ctx, s, in, out)
}

func newReading(t *testing.T) *reading {
	t.Helper()
	return &reading{Bridge: fixtures(t), read: map[string]string{}}
}

// staging is a sender of kind staging into a new folder, at now.
func staging(t *testing.T, b mailapp.Bridge, kind string, now time.Time) (*mailapp.Sender, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "outgoing")
	a := acc
	if kind == email.KindOutlookClassic {
		a = outlookAcc
	}
	s, err := mailapp.NewSender(a, b, kind, mailapp.WithStaging(dir), mailapp.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func withFiles(from string, files ...email.OutgoingAttachment) email.Draft {
	d := draft
	d.From = email.Address{Email: from}
	d.Attachments = files
	return d
}

func file(name, content string) email.OutgoingAttachment {
	return email.OutgoingAttachment{Name: name, ContentType: "application/pdf", Content: []byte(content)}
}

func sendFolders(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestAppleMailIsGivenStagedCopiesLeftForMail(t *testing.T) {
	b := newReading(t)
	s, dir := staging(t, b, email.KindAppleMail, time.Now())
	d := withFiles("alice@icloud.test", file("report.pdf", "%PDF report"), file("Rapport été.pdf", "%PDF été"))
	if _, err := s.Send(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	given, _ := in(t, b.Runs()[0])["attachments"].([]any)
	if len(given) != 2 {
		t.Fatalf("given %v", given)
	}
	for i, g := range given {
		p, _ := g.(string)
		folder := filepath.Dir(p)
		if !filepath.IsAbs(p) || filepath.Dir(folder) != dir || !strings.HasPrefix(filepath.Base(folder), mailapp.SendFolderPrefix) {
			t.Errorf("given %s, not in a send folder of %s", p, dir)
		}
		if filepath.Base(p) != d.Attachments[i].Name || b.read[p] != string(d.Attachments[i].Content) {
			t.Errorf("given %s holding %q", p, b.read[p])
		}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("the copy for Mail is gone: %v", err)
		}
		folderInfo, _ := os.Stat(folder)
		if runtime.GOOS != "windows" && (info.Mode().Perm() != 0o600 || folderInfo.Mode().Perm() != 0o700) {
			t.Errorf("%s is %v in a folder %v", p, info.Mode(), folderInfo.Mode())
		}
	}
	// Without attachments, nothing is staged and nothing given.
	if _, err := s.Send(context.Background(), draft); err != nil {
		t.Fatal(err)
	}
	if _, ok := in(t, b.Runs()[1])["attachments"]; ok || len(sendFolders(t, dir)) != 1 {
		t.Errorf("a send without attachments staged: %s, %v", b.Runs()[1].In, sendFolders(t, dir))
	}
}

func TestClassicOutlookSendFolderIsDeletedOnceTheScriptReturns(t *testing.T) {
	for _, fail := range []error{nil, mailapp.ErrNoAnswer, errors.New("killed")} {
		b := newReading(t)
		if fail != nil {
			b.Fail(mailapp.OutlookSend, fail)
		}
		s, dir := staging(t, b, email.KindOutlookClassic, time.Now())
		_, _ = s.Send(context.Background(), withFiles("alice@corp.test", file("report.pdf", "%PDF")))
		if len(b.read) != 1 {
			t.Errorf("%v: Outlook read %v", fail, b.read)
		}
		if left := sendFolders(t, dir); len(left) != 0 {
			t.Errorf("%v: send folders left %v", fail, left)
		}
	}
}

func TestAppleMailSendFolderIsDeletedOnlyWhenTheScriptFailedBeforeSending(t *testing.T) {
	cases := []struct {
		answer error
		kept   bool
	}{
		{mailapp.ErrNotFound, false},
		{mailapp.ErrInvalidArgument, false},
		{mailapp.ErrAppAccountMissing, false},
		{mailapp.ErrAutomationDenied, false},
		{mailapp.ErrAppUnavailable, false},
		{email.ErrOutcomeUnknown, true},
		{mailapp.ErrNoAnswer, true},
		{errors.New("mailapp: the script failed (OSA 0)"), true},
	}
	for _, c := range cases {
		b := newReading(t)
		b.Fail(mailapp.AppleSend, c.answer)
		s, dir := staging(t, b, email.KindAppleMail, time.Now())
		if _, err := s.Send(context.Background(), withFiles("alice@icloud.test", file("report.pdf", "%PDF"))); err == nil {
			t.Fatalf("%v: sent", c.answer)
		}
		if kept := len(sendFolders(t, dir)) == 1; kept != c.kept {
			t.Errorf("%v: send folder kept %v, want %v", c.answer, kept, c.kept)
		}
	}
}

func TestStagingRefusesNamesThatAreNotFileNames(t *testing.T) {
	for _, name := range []string{"", ".", "..", "../evil.pdf", "a/b.pdf", `a\b.pdf`, "a\x00.pdf"} {
		b := newReading(t)
		s, dir := staging(t, b, email.KindAppleMail, time.Now())
		_, err := s.Send(context.Background(), withFiles("alice@icloud.test", file("ok.pdf", "%PDF"), file(name, "%PDF")))
		if !errors.Is(err, email.ErrInvalidDraft) {
			t.Errorf("%q: %v", name, err)
		}
		if len(b.Runs()) != 0 || len(sendFolders(t, dir)) != 0 {
			t.Errorf("%q: %d runs, send folders %v", name, len(b.Runs()), sendFolders(t, dir))
		}
	}
	for _, name := range []string{"report.pdf", "Rapport été 2026.pdf", ".hidden", "a..b"} {
		if !mailapp.StageableName(name) {
			t.Errorf("%q refused", name)
		}
	}
}

func TestStagingNeverWritesOverAnotherAttachment(t *testing.T) {
	b := newReading(t)
	s, dir := staging(t, b, email.KindAppleMail, time.Now())
	_, err := s.Send(context.Background(), withFiles("alice@icloud.test", file("report.pdf", "one"), file("report.pdf", "two")))
	if !errors.Is(err, email.ErrInvalidDraft) || len(b.Runs()) != 0 || len(sendFolders(t, dir)) != 0 {
		t.Errorf("two files of one name: %v, %d runs, %v", err, len(b.Runs()), sendFolders(t, dir))
	}
}

func TestStagingWithoutAFolderIsRefused(t *testing.T) {
	b := newReading(t)
	s, err := mailapp.NewSender(acc, b, email.KindAppleMail, mailapp.WithClock(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(context.Background(), withFiles("alice@icloud.test", file("report.pdf", "%PDF"))); err == nil || len(b.Runs()) != 0 {
		t.Errorf("sent without a staging folder: %v, %d runs", err, len(b.Runs()))
	}
}

func TestInsideIsDirectlyInTheSendFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "send-1")
	for p, want := range map[string]bool{
		filepath.Join(dir, "report.pdf"):          true,
		filepath.Join(dir, "sub", "report.pdf"):   false,
		filepath.Join(filepath.Dir(dir), "x.pdf"): false,
		filepath.Join(dir+"-other", "report.pdf"): false,
		"report.pdf": false,
	} {
		if got := mailapp.Inside(dir, p); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
}

func TestSweepRemovesTheSendFoldersOlderThanAnHour(t *testing.T) {
	now := time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	for name, age := range map[string]time.Duration{
		"send-old": 90 * time.Minute, "send-young": 20 * time.Minute, "other-old": 3 * time.Hour,
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "a.pdf"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	old := filepath.Join(dir, "send-file")
	if err := os.WriteFile(old, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(old, now.Add(-3*time.Hour), now.Add(-3*time.Hour))
	if err := mailapp.Sweep(dir, now); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sendFolders(t, dir), ","); got != "other-old,send-file,send-young" {
		t.Errorf("left %s", got)
	}
	if err := mailapp.Sweep(filepath.Join(dir, "missing"), now); err != nil {
		t.Errorf("no folder: %v", err)
	}
	// Before each staged send, by the sender's clock.
	b := newReading(t)
	s, out := staging(t, b, email.KindAppleMail, now)
	if err := os.MkdirAll(filepath.Join(out, "send-earlier"), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filepath.Join(out, "send-earlier"), now.Add(-2*time.Hour), now.Add(-2*time.Hour))
	if _, err := s.Send(context.Background(), withFiles("alice@icloud.test", file("report.pdf", "%PDF"))); err != nil {
		t.Fatal(err)
	}
	if left := sendFolders(t, out); len(left) != 1 || left[0] == "send-earlier" {
		t.Errorf("left %v", left)
	}
}

// TestSendScriptsAttachBeforeSending: each send script checks every path
// and attaches it inside the block that discards the message on failure,
// before it sends.
func TestSendScriptsAttachBeforeSending(t *testing.T) {
	for _, c := range []struct {
		script                          mailapp.Script
		attach, check, discarded, sends string
	}{
		{mailapp.AppleSend, "Mail.Attachment({ fileName: Path(p) })", "holds(msg, paths.length)", "attach(Mail, msg, input);", "msg.send()"},
		{mailapp.OutlookSend, "$mail.Attachments.Add($p)", "$mail.Attachments.Count -ne @($paths).Count", "Attach $mail $req", "$mail.Send()"},
	} {
		src, err := mailapp.Source(c.script)
		if err != nil {
			t.Fatal(err)
		}
		s := string(src)
		// The check of each path, and of the count once attached.
		for _, part := range []string{c.attach, c.check, c.discarded, "egularFile"} {
			if !strings.Contains(s, part) {
				t.Errorf("%s holds no %q", c.script, part)
			}
		}
		// The call, then the discard of its catch, then the send.
		call := strings.Index(s, c.discarded)
		discard := strings.Index(s[max(call, 0):], "iscard")
		if call < 0 || discard < 0 || !strings.Contains(s[call+discard:], c.sends) {
			t.Errorf("%s does not attach inside its discard block, before it sends", c.script)
		}
	}
}
