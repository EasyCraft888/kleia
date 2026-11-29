package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/schemaform"
)

func tool(t *testing.T, w *world, name string) command.Handler {
	t.Helper()
	for _, h := range email.Tools(w.deps()) {
		if h.Spec().Name == name {
			return h
		}
	}
	t.Fatalf("no tool %s", name)
	return nil
}

func run(t *testing.T, h command.Handler, args string) (map[string]any, error) {
	t.Helper()
	out, err := h.Run(context.Background(), json.RawMessage(args))
	if err != nil {
		return nil, err
	}
	if out.Data != nil {
		t.Errorf("%s: Data set: %s", h.Spec().Name, out.Data)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out.Text), &v); err != nil {
		t.Fatalf("%s: not JSON: %q", h.Spec().Name, out.Text)
	}
	return v, nil
}

func TestToolSpecs(t *testing.T) {
	handlers := email.Tools(email.Deps{})
	names := map[string]bool{}
	read := command.Effects{Impact: command.ReadOnly, Output: command.Untrusted, Source: ports.SourceEmail}
	send := command.Effects{Impact: command.SideEffect, Output: command.Trusted}
	for _, h := range handlers {
		s := h.Spec()
		names[s.Name] = true
		want, onceOnly, view, fixed := read, false, ports.ViewType(""), []string(nil)
		if s.Name == email.ToolSend {
			want, onceOnly, view, fixed = send, true, email.ViewDraft, []string{"account", "inReplyTo", "thread", "attachmentFiles"}
		}
		if h.Effects() != want || s.OnceOnly != onceOnly {
			t.Errorf("%s: effects %+v, once only %v", s.Name, h.Effects(), s.OnceOnly)
		}
		if _, err := schemaform.Compile(s.Name, s.InputSchema); err != nil {
			t.Errorf("%s: schema: %v", s.Name, err)
		}
		if s.View != view || !slices.Equal(s.Fixed, fixed) || s.Description == "" {
			t.Errorf("%s: spec %+v", s.Name, s)
		}
	}
	if len(names) != 4 || !names[email.ToolList] || !names[email.ToolSearch] || !names[email.ToolRead] || !names[email.ToolSend] {
		t.Errorf("tools = %v", names)
	}
	for _, r := range email.DefaultRules {
		if !names[r.Pattern] || r.Level != ports.LevelAuto || r.Pattern == email.ToolSend {
			t.Errorf("default rule %+v", r)
		}
	}
}

func TestListToolOutput(t *testing.T) {
	s := summary("v1.1.2.SU5CT1g", 1)
	s.From = email.Address{Name: "Bob", Email: "bob@work.test"}
	s.Seen, s.HasAttachments = true, true
	noName := summary("v1.1.3.SU5CT1g", 2)
	noName.From = email.Address{Email: "carol@work.test"}
	w := newWorld(map[string]*fakeBox{
		"work": {summaries: []email.Summary{s, noName}},
		"home": {err: fmt.Errorf("%w: secret server text", email.ErrAuthFailed)},
	})
	v, err := run(t, tool(t, w, email.ToolList), `{}`)
	if err != nil {
		t.Fatal(err)
	}
	msgs := v["messages"].([]any)
	first := msgs[0].(map[string]any)
	want := map[string]any{
		"id": "work:v1.1.2.SU5CT1g", "account": "work", "from": "Bob <bob@work.test>", "subject": s.Subject,
		"date": "2026-11-20T11:00:00Z", "seen": true, "hasAttachments": true,
	}
	for k, x := range want {
		if first[k] != x {
			t.Errorf("%s = %v, want %v", k, first[k], x)
		}
	}
	if msgs[1].(map[string]any)["from"] != "carol@work.test" {
		t.Errorf("from without a name = %v", msgs[1])
	}
	errs := v["errors"].([]any)
	if e := errs[0].(map[string]any); e["account"] != "home" || e["error"] != email.ErrAuthFailed.Error() {
		t.Errorf("error = %v: the sentinel text only", e)
	}
}

func TestListToolFailures(t *testing.T) {
	w := newWorld(map[string]*fakeBox{
		"work": {summaries: []email.Summary{summary("w1", 1)}},
		"home": {err: fmt.Errorf("%w: refused", email.ErrUnreachable)},
	})
	h := tool(t, w, email.ToolList)
	// A named account that fails fails the call.
	_, err := run(t, h, `{"account": "home"}`)
	if err == nil || errors.Is(err, command.ErrInvalidArgs) || !strings.Contains(err.Error(), email.ErrUnreachable.Error()) || strings.Contains(err.Error(), "refused") {
		t.Errorf("named account failing: err = %v", err)
	}
	// Every account failing fails the call.
	w.boxes["work"].err = errors.New("boom")
	_, err = run(t, h, `{}`)
	if err == nil || errors.Is(err, command.ErrInvalidArgs) || strings.Contains(err.Error(), "boom") {
		t.Errorf("all failing: err = %v", err)
	}
	// The model's mistakes are invalid arguments.
	for _, args := range []string{`{"account": "travel"}`, `{"limit": 500}`, `[]`} {
		if _, err := run(t, h, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%s: err = %v, want invalid arguments", args, err)
		}
	}
	if _, err := run(t, tool(t, newWorld(nil), email.ToolList), `{}`); err == nil || !strings.Contains(err.Error(), email.ErrNoAccount.Error()) {
		t.Errorf("no account: err = %v", err)
	}
}

func TestSearchToolArguments(t *testing.T) {
	w := newWorld(map[string]*fakeBox{"work": {summaries: []email.Summary{summary("w1", 1)}}})
	h := tool(t, w, email.ToolSearch)
	if _, err := run(t, h, `{"from": "bob", "unread": true, "since": "2026-11-18", "before": "2026-11-21", "limit": 5}`); err != nil {
		t.Fatal(err)
	}
	q := w.boxes["work"].searches[0]
	if q.From != "bob" || !q.UnseenOnly || q.Since.Format("2006-01-02") != "2026-11-18" || q.Before.Format("2006-01-02") != "2026-11-21" || q.Limit != 5 {
		t.Errorf("query = %+v", q)
	}
	for _, args := range []string{`{}`, `{"since": "18/11/2026"}`, `{"text": "x", "before": "tomorrow"}`, `{"text": "x", "account": "home"}`, `[]`} {
		if _, err := run(t, h, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%s: err = %v, want invalid arguments", args, err)
		}
	}
}

func readTool(t *testing.T, msg email.Message) (map[string]any, error) {
	t.Helper()
	w := newWorld(map[string]*fakeBox{"work": {messages: map[email.MessageID]email.Message{"m1": msg}}})
	return run(t, tool(t, w, email.ToolRead), `{"id": "work:m1"}`)
}

func TestReadToolOutput(t *testing.T) {
	w := newWorld(map[string]*fakeBox{"work": {messages: map[email.MessageID]email.Message{"m1": {
		From:    email.Address{Name: "Bob", Email: "bob@work.test"},
		To:      []email.Address{{Name: "Alice", Email: "alice@work.test"}},
		Cc:      []email.Address{{Email: "carol@work.test"}},
		Subject: "Contract", Date: t0, Text: "Hello Alice.", HTML: "<p>ignored</p>",
		Attachments: []email.Attachment{{Name: "contract.pdf", ContentType: "application/pdf", Size: 1234}},
	}}}})
	out, err := tool(t, w, email.ToolRead).Run(context.Background(), json.RawMessage(`{"id": "work:m1"}`))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"work:m1","from":"Bob <bob@work.test>","to":["Alice <alice@work.test>"],"cc":["carol@work.test"],` +
		`"subject":"Contract","date":"2026-11-20T12:00:00Z","text":"Hello Alice.","truncated":false,` +
		`"attachments":[{"name":"contract.pdf","contentType":"application/pdf","size":1234}]}`
	if out.Text != want || out.Data != nil {
		t.Errorf("read =\n%s\nwant\n%s", out.Text, want)
	}
}

func TestReadToolUsesHTMLWithoutText(t *testing.T) {
	v, err := readTool(t, email.Message{HTML: "<html><head><title>T</title></head><body><p>Hello&nbsp;<b>Alice</b></p><p>Bye</p></body></html>"})
	if err != nil {
		t.Fatal(err)
	}
	if v["text"] != "Hello Alice\n\nBye" {
		t.Errorf("text = %q", v["text"])
	}
}

func TestReadToolCutsLongText(t *testing.T) {
	long := strings.Repeat("é", email.MaxTextChars) // 2 bytes each
	v, err := readTool(t, email.Message{Text: long})
	if err != nil {
		t.Fatal(err)
	}
	text := v["text"].(string)
	if len(text) > email.MaxTextChars || len(text) < email.MaxTextChars-1 || !utf8.ValidString(text) || v["truncated"] != true {
		t.Errorf("cut text: %d bytes, valid %v, truncated %v", len(text), utf8.ValidString(text), v["truncated"])
	}
	v, _ = readTool(t, email.Message{Text: "short", Truncated: true})
	if v["truncated"] != true || v["attachments"] == nil {
		t.Errorf("the adapter's truncation is lost: %v", v)
	}
}

func TestReadToolErrors(t *testing.T) {
	w := newWorld(map[string]*fakeBox{"work": {messages: map[email.MessageID]email.Message{}}})
	h := tool(t, w, email.ToolRead)
	for _, args := range []string{`{"id": "travel:m1"}`, `{"id": "no-colon"}`, `{"id": ":m1"}`, `[]`} {
		if _, err := run(t, h, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%s: err = %v, want invalid arguments", args, err)
		}
	}
	_, err := run(t, h, `{"id": "work:m1"}`)
	if err == nil || errors.Is(err, command.ErrInvalidArgs) || !strings.Contains(err.Error(), email.ErrMessageNotFound.Error()) {
		t.Errorf("missing message: err = %v", err)
	}
	// The failure keeps its code for the interface (E24-5); the model
	// still reads the sentinel's text only.
	if c, ok := errcode.As(err); !ok || c.Code != errcode.EmailMessageNotFound || err.Error() != "email.read: "+email.ErrMessageNotFound.Error() {
		t.Errorf("missing message: err = %v, code %v", err, c)
	}
	_, err = run(t, h, `{"id": "travel:m1"}`)
	if c, ok := errcode.As(err); !errors.Is(err, command.ErrInvalidArgs) || !ok || c.Code != errcode.EmailUnknownAccount || c.Params["account"] != "travel" {
		t.Errorf("unknown account: err = %v, code %v", err, c)
	}
	w.boxes["work"].err = fmt.Errorf("wrapped: %w", context.DeadlineExceeded)
	if _, err := run(t, h, `{"id": "work:m1"}`); err == nil || strings.Contains(err.Error(), "wrapped") {
		t.Errorf("timeout: err = %v", err)
	}
}

func TestReason(t *testing.T) {
	cases := map[error]string{
		fmt.Errorf("%w: x509 details", email.ErrTLS): email.ErrTLS.Error(),
		errors.New("password for alice: hunter2"):    "email: the account failed",
	}
	for err, want := range cases {
		if got := email.Reason(err); got != want {
			t.Errorf("Reason(%v) = %q, want %q", err, got, want)
		}
	}
}

func TestHTMLText(t *testing.T) {
	cases := map[string]string{
		`<script>alert(1)</script><style>p{}</style>Hi<br>there`:          "Hi\nthere",
		`<ul><li>one</li><li>two</li></ul>`:                               "one\ntwo",
		`<!-- comment -->a &amp; b <img src="http://x/y.png"> c`:          "a & b c",
		`<SCRIPT type="x">bad</SCRIPT>ok<script/>still`:                   "okstill",
		`<p>unterminated <b`:                                              "unterminated <b",
		`Total < 100 EUR<br>Thanks`:                                       "Total < 100 EUR\nThanks",
		`Price <5 EUR, a<b and 3 << 4, no closing bracket`:                "Price <5 EUR, a<b and 3 << 4, no closing bracket",
		`x <= y <3 then <`:                                                "x <= y <3 then <",
		`plain   text`:                                                    "plain text",
		"<div>a</div>\n\n\n<div>b</div><!-- open":                         "a\n\nb",
		`<head><meta charset="utf-8"></head><body>Body</body>`:            "Body",
		`<a href="https://example.test/track">link</a> &lt;tag&gt;`:       "link <tag>",
		`<table><tr><td>1</td><td>2</td></tr><tr><td>3</td></tr></table>`: "12\n3",
	}
	for in, want := range cases {
		if got := email.HTMLText(in); got != want {
			t.Errorf("HTMLText(%q) = %q, want %q", in, got, want)
		}
	}
}
