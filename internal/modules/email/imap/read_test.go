package imap

import (
	"context"
	"encoding/base64"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"

	"github.com/easycraft/kleia/internal/modules/email"
)

func TestReadingLeavesTheServerUntouched(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", multipartMessage(), false, received)
	m, _ := fs.mailbox(t)
	list, err := m.List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := m.Get(context.Background(), list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Text == "" || msg.HTML == "" {
		t.Fatalf("bodies not read: %+v", msg)
	}
	if w := fs.recorded(); len(w) != 0 {
		t.Fatalf("state-changing commands sent: %v", w)
	}
	again, err := m.List(context.Background(), email.Query{})
	if err != nil || again[0].Seen {
		t.Fatalf("the message was marked read: %+v, %v", again, err)
	}
}

func TestGetDecodesBodies(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", multipartMessage(), false, received)
	fs.append(t, "INBOX", "From: x@example.test\nSubject: html only\nMIME-Version: 1.0\n"+
		"Content-Type: text/html; charset=utf-8\nContent-Transfer-Encoding: base64\n\n"+
		base64.StdEncoding.EncodeToString([]byte("<b>café</b>"))+"\n", false, received)
	fs.append(t, "INBOX", "From: x@example.test\nSubject: odd charset\nMIME-Version: 1.0\n"+
		"Content-Type: text/plain; charset=x-unknown\n\nplain bytes\n", false, received)
	fs.append(t, "INBOX", "From: x@example.test\nSubject: no body part\nMIME-Version: 1.0\n"+
		"Content-Type: application/octet-stream\n\nAAAA\n", false, received)
	m, _ := fs.mailbox(t)
	list, err := m.List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	bySubject := map[string]email.Message{}
	for _, s := range list {
		msg, err := m.Get(context.Background(), s.ID)
		if err != nil {
			t.Fatalf("%s: %v", s.Subject, err)
		}
		bySubject[s.Subject] = msg
	}
	mixed := bySubject["Mixed"]
	if strings.TrimSpace(mixed.Text) != "Naïve text" || strings.TrimSpace(mixed.HTML) != "<p>Naïve</p>" {
		t.Fatalf("mixed: text %q html %q", mixed.Text, mixed.HTML)
	}
	if len(mixed.Attachments) != 2 || mixed.Attachments[0].Name != "a.txt" || mixed.Attachments[1].Name != "photo.png" {
		t.Fatalf("attachments %+v", mixed.Attachments)
	}
	if got := bySubject["html only"]; got.Text != "" || got.HTML != "<b>café</b>" {
		t.Fatalf("html only: %+v", got)
	}
	if got := bySubject["odd charset"]; strings.TrimSpace(got.Text) != "plain bytes" {
		t.Fatalf("odd charset: %+v", got)
	}
	if got := bySubject["no body part"]; got.Text != "" || got.HTML != "" || got.Truncated {
		t.Fatalf("no body part: %+v", got)
	}
	for _, s := range list {
		if s.Subject == "Mixed" && !s.HasAttachments {
			t.Fatal("Mixed listed without attachments")
		}
		if s.Subject == "html only" && s.HasAttachments {
			t.Fatal("html only listed with attachments")
		}
	}
}

func TestLargeHTMLIsCut(t *testing.T) {
	fs := newServer(t, modeTLS)
	// Quoted-printable "=C3=A9" is two bytes once decoded: the cut must not
	// split it.
	line := strings.Repeat("=C3=A9", 12) + "=\n"
	body := strings.Repeat(line, email.MaxPartBytes/24+10)
	fs.append(t, "INBOX", "From: x@example.test\nSubject: big\nMIME-Version: 1.0\n"+
		"Content-Type: text/html; charset=utf-8\nContent-Transfer-Encoding: quoted-printable\n\n"+body, false, received)
	m, _ := fs.mailbox(t)
	list, err := m.List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := m.Get(context.Background(), list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !msg.Truncated || len(msg.HTML) > email.MaxPartBytes || len(msg.HTML) < email.MaxPartBytes-1 {
		t.Fatalf("truncated %v, %d bytes", msg.Truncated, len(msg.HTML))
	}
	if !utf8.ValidString(msg.HTML) || strings.ContainsRune(msg.HTML, utf8.RuneError) {
		t.Fatal("the cut split a character")
	}
}

func TestPartBeyondTheFetchLimitIsFlagged(t *testing.T) {
	p := bodyPart{path: []int{1}}
	p.info = singlePart("text", "plain", "7bit", fetchLimit+1)
	text, cut := p.decode([]byte("short"))
	if text != "short" || !cut {
		t.Fatalf("decode: %q, %v", text, cut)
	}
}

func TestInvalidBytesNeverExceedThePartLimit(t *testing.T) {
	// Under the limit as decoded bytes, twice over it once each invalid byte
	// becomes U+FFFD.
	raw := []byte(strings.Repeat("a\xff", email.MaxPartBytes/2-10))
	for _, cs := range []string{"utf-8", "x-unknown"} {
		t.Run(cs, func(t *testing.T) {
			p := bodyPart{path: []int{1}, info: singlePart("text", "plain", "8bit", uint32(len(raw)))}
			p.info.Params["charset"] = cs
			text, cut := p.decode(raw)
			if len(text) > email.MaxPartBytes || !cut {
				t.Fatalf("%d bytes, truncated %v", len(text), cut)
			}
			if !utf8.ValidString(text) || !strings.HasPrefix(text, "a\uFFFDa") {
				t.Fatalf("text starts %q", text[:8])
			}
		})
	}
}

func TestCutRunes(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"abc", 5, "abc"}, {"abc", 3, "abc"}, {"abc", 2, "ab"},
		{"a\u00e9", 2, "a"}, {"\u20ac\u20ac", 4, "\u20ac"}, {"\u20ac", 2, ""},
	}
	for _, c := range cases {
		if got := cutRunes(c.in, c.n); got != c.want {
			t.Errorf("cutRunes(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

func TestTLSConfigNeverSkipsVerification(t *testing.T) {
	cert := certificate(t)
	leaf := cert.Leaf
	m, err := New(email.Account{Host: "imap.example.test", Port: 993, Username: testUser, Password: testRef},
		&secrets{}, WithRootCAs(leaf, nil))
	if err != nil {
		t.Fatal(err)
	}
	cfg := m.tlsConfig()
	if cfg.InsecureSkipVerify || cfg.VerifyConnection != nil || cfg.VerifyPeerCertificate != nil {
		t.Fatal("the standard verification is bypassed")
	}
	if cfg.RootCAs == nil || cfg.ServerName != "imap.example.test" || len(m.roots) != 1 {
		t.Fatalf("config %+v, roots %d", cfg, len(m.roots))
	}
}

// TestNoStateChangingCommand reads the adapter's source: it never calls a
// client method that changes the server's state, and opens mailboxes
// read-only only. The one exception is the APPEND of the copy of a sent
// email, in sent.go (ADR 0024).
func TestNoStateChangingCommand(t *testing.T) {
	appends := 0
	forbidden := map[string]bool{
		"Store": true, "Expunge": true, "UIDExpunge": true, "Copy": true, "Move": true, "Append": true,
		"UnselectAndExpunge": true, "Create": true, "Delete": true, "Rename": true,
		"Subscribe": true, "Unsubscribe": true,
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if name == "sent.go" && sel.Sel.Name == "Append" {
				appends++
				return true
			}
			if forbidden[sel.Sel.Name] {
				t.Errorf("%s: call to %s", fset.Position(call.Pos()), sel.Sel.Name)
			}
			if sel.Sel.Name == "Select" && !strings.Contains(string(src[fset.Position(call.Pos()).Offset:fset.Position(call.End()).Offset]), "ReadOnly: true") {
				t.Errorf("%s: Select without ReadOnly", fset.Position(call.Pos()))
			}
			return true
		})
	}
	if appends != 1 {
		t.Errorf("sent.go calls Append %d times, want once", appends)
	}
}

func multipartMessage() string {
	return "From: =?UTF-8?Q?Zo=C3=A9?= <zoe@example.test>\nTo: Alice <alice@example.test>, team: a@example.test;\n" +
		"Subject: Mixed\nDate: Thu, 19 Nov 2026 08:30:00 +0000\nMIME-Version: 1.0\n" +
		"Content-Type: multipart/mixed; boundary=\"m\"\n\n" +
		"--m\nContent-Type: multipart/alternative; boundary=\"a\"\n\n" +
		"--a\nContent-Type: text/plain; charset=utf-8\n\nNaïve text\n" +
		"--a\nContent-Type: text/html; charset=utf-8\n\n<p>Naïve</p>\n--a--\n" +
		"--m\nContent-Type: text/plain; name=\"a.txt\"\nContent-Disposition: attachment; filename=\"a.txt\"\n\nnot a body\n" +
		"--m\nContent-Type: image/png; name=\"photo.png\"\nContent-Transfer-Encoding: base64\n\niVBORw0KGgo=\n" +
		"--m\nContent-Type: image/gif\nContent-Disposition: inline\n\nGIF\n--m--\n"
}

func singlePart(typ, subtype, enc string, size uint32) *imap.BodyStructureSinglePart {
	return &imap.BodyStructureSinglePart{Type: typ, Subtype: subtype, Encoding: enc, Size: size, Params: map[string]string{}}
}
