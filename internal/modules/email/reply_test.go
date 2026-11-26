package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/email"
)

func ids(format string, from, to int) []string {
	out := make([]string, 0, to-from+1)
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf(format, i))
	}
	return out
}

func TestReplyThread(t *testing.T) {
	cases := []struct {
		name     string
		h        email.Headers
		wantRefs []string
	}{
		{"References, then the Message-ID",
			email.Headers{MessageID: "<3@x.test>", InReplyTo: []string{"<2@x.test>"}, References: []string{"<1@x.test>", "<2@x.test>"}},
			[]string{"<1@x.test>", "<2@x.test>", "<3@x.test>"}},
		{"no References: the single In-Reply-To",
			email.Headers{MessageID: "<3@x.test>", InReplyTo: []string{"<2@x.test>"}},
			[]string{"<2@x.test>", "<3@x.test>"}},
		{"no References and several In-Reply-To: the Message-ID only",
			email.Headers{MessageID: "<3@x.test>", InReplyTo: []string{"<1@x.test>", "<2@x.test>"}},
			[]string{"<3@x.test>"}},
		{"a first message",
			email.Headers{MessageID: "<1@x.test>"},
			[]string{"<1@x.test>"}},
		{"each id once, the Message-ID last",
			email.Headers{MessageID: "<3@x.test>", References: []string{"<1@x.test>", "<3@x.test>", "<2@x.test>", "<1@x.test>"}},
			[]string{"<1@x.test>", "<2@x.test>", "<3@x.test>"}},
		{"invalid References dropped",
			email.Headers{MessageID: "<3@x.test>", References: []string{"<1@x.test>", "nobrackets@x.test", "<two@>", "<a b@x.test>", "<\r\nX-Evil: 1@x.test>", "<2@x.test>"}},
			[]string{"<1@x.test>", "<2@x.test>", "<3@x.test>"}},
		{"only invalid References: the In-Reply-To",
			email.Headers{MessageID: "<3@x.test>", InReplyTo: []string{"<2@x.test>"}, References: []string{"junk"}},
			[]string{"<2@x.test>", "<3@x.test>"}},
		{"capped: the first and the 19 most recent",
			email.Headers{MessageID: "<r26@x.test>", References: ids("<r%d@x.test>", 1, 25)},
			append([]string{"<r1@x.test>"}, ids("<r%d@x.test>", 8, 26)...)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inReplyTo, refs, err := email.ReplyThread(c.h)
			if err != nil || inReplyTo != c.h.MessageID || !slices.Equal(refs, c.wantRefs) {
				t.Errorf("= %q %q %v, want %q %q", inReplyTo, refs, err, c.h.MessageID, c.wantRefs)
			}
			if len(refs) > email.MaxReferences {
				t.Errorf("%d references", len(refs))
			}
		})
	}
}

func TestReplyThreadNeedsAValidMessageID(t *testing.T) {
	for _, id := range []string{"", "lunch@x.test", "<lunch@x.test>\r\nBcc: <eve@evil.test>", "<@b.test>", "<é@x.test>",
		"<" + strings.Repeat("a", email.MaxMessageIDLength) + "@x.test>"} {
		if _, _, err := email.ReplyThread(email.Headers{MessageID: id, References: []string{"<1@x.test>"}}); !errors.Is(err, email.ErrCannotReply) {
			t.Errorf("%q: err = %v, want ErrCannotReply", id, err)
		}
	}
}

func TestValidMessageID(t *testing.T) {
	long := "<" + strings.Repeat("a", email.MaxMessageIDLength-len("<@x.test>")) + "@x.test>"
	for id, want := range map[string]bool{
		"<lunch-3@example.test>": true, "<a.b+c=d@[127.0.0.1]>": true, "<x@a@b>": true, long: true, long + "x": false,
		"<lunch@x.test>\r\n": false, "<lu\nnch@x.test>": false, "<lunch@x\ttest>": false, "<@x.test>": false,
		"<lunch@>": false, "<<lunch@x.test>>": false, "lunch@x.test": false, "<lunch\x00@x.test>": false,
	} {
		if got := email.ValidMessageID(id); got != want {
			t.Errorf("ValidMessageID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestDetailText(t *testing.T) {
	cases := map[string]string{
		"Bob":                          "Bob",
		"Lunch\r\non\tFriday\x00":      "Lunch on Friday",
		"a\u0085b\u009bc\x7fd":         "a b c d",
		"\u202eevil\u202c txt":         "evil txt",
		"\u2066iso\u2069 \u202a\u202b": "iso",
		"  spaced   out  ":             "spaced out",
		"bad \xff byte":                "bad � byte",
		"\u200eBob\u200f \u061cMartin": "Bob Martin",
		"line\u2028para\u2029end":      "line para end",
	}
	for in, want := range cases {
		if got := email.DetailText(in); got != want {
			t.Errorf("DetailText(%q) = %q, want %q", in, got, want)
		}
	}
	long := email.DetailText(strings.Repeat("é", 300))
	if n := utf8.RuneCountInString(long); n != 200 {
		t.Errorf("%d runes, want 200", n)
	}
}

func TestReplySubject(t *testing.T) {
	for in, want := range map[string]string{
		"Lunch": "Re: Lunch", "Re: Lunch": "Re: Lunch", "RE: Lunch": "RE: Lunch", "re:Lunch": "re:Lunch",
		"": "Re: ", "Reply": "Re: Reply", "Fwd: Lunch": "Re: Fwd: Lunch",
		" Re: Lunch": " Re: Lunch", "\tRE:Lunch": "\tRE:Lunch",
	} {
		if got := email.ReplySubject(in); got != want {
			t.Errorf("ReplySubject(%q) = %q, want %q", in, got, want)
		}
	}
}

// replyWorld is two accounts; work holds the original "v1" of a thread.
func replyWorld() *sendWorld {
	w := newSendWorld("work", "home")
	w.boxes["work"].headers = map[email.MessageID]email.Headers{
		"v1": {
			From: email.Address{Name: "Bob \u202eMartin", Email: "bob@example.test"}, Subject: "Lunch\r\non Friday",
			Date:      time.Date(2026, 11, 20, 10, 0, 0, 0, time.FixedZone("CET", 3600)),
			MessageID: "<lunch-3@example.test>", References: []string{"<lunch-1@example.test>", "<lunch-2@example.test>"},
		},
		"v2": {From: email.Address{Email: "carol@example.test"}, Subject: "No id"},
	}
	return w
}

const replyArgs = `{"inReplyTo":"work:v1","to":["bob@example.test"],"subject":"Lunch on Friday","body":"Friday it is."}`

func TestSendPrepareReply(t *testing.T) {
	w := replyWorld()
	_, p := sendTool(t, w.deps())
	got, err := p.Prepare(context.Background(), json.RawMessage(replyArgs))
	if err != nil {
		t.Fatal(err)
	}
	var args struct {
		Account string `json:"account"`
		Subject string `json:"subject"`
		Thread  struct {
			InReplyTo  string   `json:"inReplyTo"`
			References []string `json:"references"`
		} `json:"thread"`
		InReplyTo string `json:"inReplyTo"`
	}
	if err := json.Unmarshal(got.Args, &args); err != nil {
		t.Fatal(err)
	}
	// Several accounts, none named: the original's.
	if args.Account != "work" || args.Subject != "Re: Lunch on Friday" || args.InReplyTo != "work:v1" {
		t.Errorf("prepared %s", got.Args)
	}
	if args.Thread.InReplyTo != "<lunch-3@example.test>" ||
		!slices.Equal(args.Thread.References, []string{"<lunch-1@example.test>", "<lunch-2@example.test>", "<lunch-3@example.test>"}) {
		t.Errorf("thread %+v", args.Thread)
	}
	want := map[string]string{
		email.DetailFrom: "work@mail.test", email.DetailReplyFrom: "Bob Martin",
		email.DetailReplySubject: "Lunch on Friday", email.DetailReplyDate: "2026-11-20T09:00:00Z",
	}
	if fmt.Sprint(got.Details) != fmt.Sprint(want) {
		t.Errorf("details %v, want %v", got.Details, want)
	}

	// The original's account named: the same; a sender without a name is
	// shown by its address.
	w.boxes["work"].headers["v3"] = email.Headers{From: email.Address{Email: "erin@example.test"}, MessageID: "<3@x.test>"}
	got, err = p.Prepare(context.Background(), json.RawMessage(`{"account":"work","inReplyTo":"work:v3","to":["e@x.test"],"subject":"Re: x","body":"b"}`))
	if err != nil || got.Details[email.DetailReplyFrom] != "erin@example.test" || got.Details[email.DetailReplyDate] != "" {
		t.Errorf("named: %s %v %v", got.Args, got.Details, err)
	}
}

func TestSendPrepareReplyRefusals(t *testing.T) {
	cases := []struct {
		name    string
		args    string
		boxErr  error
		invalid bool
		want    string
	}{
		{"thread set by the model", `{"inReplyTo":"work:v1","thread":{"inReplyTo":"<f@evil.test>"},"to":["b@x.test"],"subject":"s","body":"b"}`, nil, true, "never set it"},
		{"thread without inReplyTo", `{"thread":{},"to":["b@x.test"],"subject":"s","body":"b"}`, nil, true, "thread"},
		{"another account named", `{"account":"home","inReplyTo":"work:v1","to":["b@x.test"],"subject":"s","body":"b"}`, nil, true, "account"},
		{"inReplyTo not a string", `{"inReplyTo":3,"to":["b@x.test"],"subject":"s","body":"b"}`, nil, true, "inReplyTo"},
		{"subject not a string", `{"inReplyTo":"work:v1","to":["b@x.test"],"subject":3,"body":"b"}`, nil, true, "subject"},
		{"not a reference", `{"inReplyTo":"v1","to":["b@x.test"],"subject":"s","body":"b"}`, nil, true, email.ErrInvalidRef.Error()},
		{"stamp mismatch", `{"inReplyTo":"work.s9:v1","to":["b@x.test"],"subject":"s","body":"b"}`, nil, true, email.ErrUnknownAccount.Error()},
		{"unknown account", `{"inReplyTo":"travel:v1","to":["b@x.test"],"subject":"s","body":"b"}`, nil, true, email.ErrUnknownAccount.Error()},
		{"an attachment of the index", `{"inReplyTo":"work:v1#1","to":["b@x.test"],"subject":"s","body":"b"}`, nil, true, email.ErrInvalidMessageID.Error()},
		{"original gone", `{"inReplyTo":"work:v9","to":["b@x.test"],"subject":"s","body":"b"}`, nil, true, email.ErrMessageNotFound.Error()},
		{"stale mailbox", replyArgs, fmt.Errorf("%w: stale mailbox: secret server text", email.ErrMessageNotFound), true, email.ErrMessageNotFound.Error()},
		{"no Message-ID", `{"inReplyTo":"work:v2","to":["b@x.test"],"subject":"s","body":"b"}`, nil, true, email.ErrCannotReply.Error()},
		{"unreachable", replyArgs, fmt.Errorf("%w: secret server text", email.ErrUnreachable), false, email.ErrUnreachable.Error()},
		{"auth", replyArgs, email.ErrAuthFailed, false, email.ErrAuthFailed.Error()},
		{"TLS", replyArgs, fmt.Errorf("%w: x509", email.ErrTLS), false, email.ErrTLS.Error()},
		{"deadline", replyArgs, fmt.Errorf("email: %w", context.DeadlineExceeded), false, context.DeadlineExceeded.Error()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := replyWorld()
			w.boxes["work"].err = c.boxErr
			_, p := sendTool(t, w.deps())
			_, err := p.Prepare(context.Background(), json.RawMessage(c.args))
			if err == nil || errors.Is(err, command.ErrInvalidArgs) != c.invalid || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want invalid %v naming %q", err, c.invalid, c.want)
			}
			if err != nil && strings.Contains(err.Error(), "secret server text") {
				t.Errorf("the server's text reaches the model: %v", err)
			}
		})
	}
}

// TestSendPrepareReplyLookupIsBounded: a mailbox that ignores its context
// still gives the lookup up at the deadline: a failure, not invalid.
func TestSendPrepareReplyLookupIsBounded(t *testing.T) {
	w := replyWorld()
	w.boxes["work"].block = make(chan struct{})
	defer close(w.boxes["work"].block)
	_, p := sendTool(t, w.deps())
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := p.Prepare(ctx, json.RawMessage(replyArgs))
	if err == nil || errors.Is(err, command.ErrInvalidArgs) || !strings.Contains(err.Error(), context.DeadlineExceeded.Error()) {
		t.Errorf("err = %v", err)
	}
}

const thread = `"thread":{"inReplyTo":"<lunch-3@example.test>","references":["<lunch-1@example.test>","<lunch-3@example.test>"]}`

func TestSendRunReply(t *testing.T) {
	w := replyWorld()
	h, _ := sendTool(t, w.deps())
	// The original is gone: Run reads nothing, it sends what was approved.
	w.boxes["work"].headers = nil
	if _, err := run(t, h, `{"account":"work","inReplyTo":"work:v1",`+thread+`,"to":["bob@example.test"],"subject":"Lunch","body":"b"}`); err != nil {
		t.Fatal(err)
	}
	d := w.sender.drafts[0]
	if d.InReplyTo != "<lunch-3@example.test>" || !slices.Equal(d.References, []string{"<lunch-1@example.test>", "<lunch-3@example.test>"}) ||
		d.Subject != "Lunch" {
		t.Errorf("draft %+v", d)
	}
}

func TestSendRunRefusesAnInvalidThread(t *testing.T) {
	refs := `"` + strings.Join(ids("<r%d@x.test>", 1, 21), `","`) + `"`
	for name, args := range map[string]string{
		"thread without inReplyTo": `{"account":"work",` + thread + `,"to":["b@x.test"],"subject":"s","body":"b"}`,
		"inReplyTo without thread": `{"account":"work","inReplyTo":"work:v1","to":["b@x.test"],"subject":"s","body":"b"}`,
		"a CRLF id":                `{"account":"work","inReplyTo":"work:v1","thread":{"inReplyTo":"<a@x.test>\r\nBcc: <eve@evil.test>","references":[]},"to":["b@x.test"],"subject":"s","body":"b"}`,
		"a CRLF reference":         `{"account":"work","inReplyTo":"work:v1","thread":{"inReplyTo":"<a@x.test>","references":["<b@x.test>\r\n"]},"to":["b@x.test"],"subject":"s","body":"b"}`,
		"an empty thread":          `{"account":"work","inReplyTo":"work:v1","thread":{},"to":["b@x.test"],"subject":"s","body":"b"}`,
		"too many references":      `{"account":"work","inReplyTo":"work:v1","thread":{"inReplyTo":"<a@x.test>","references":[` + refs + `]},"to":["b@x.test"],"subject":"s","body":"b"}`,
	} {
		t.Run(name, func(t *testing.T) {
			w := replyWorld()
			h, _ := sendTool(t, w.deps())
			_, err := h.Run(context.Background(), json.RawMessage(args))
			if !errors.Is(err, command.ErrInvalidArgs) || !errors.Is(err, email.ErrInvalidThread) {
				t.Errorf("err = %v", err)
			}
			if len(w.sender.drafts) != 0 {
				t.Errorf("sent %+v", w.sender.drafts)
			}
		})
	}
}

// TestSendSpecReservesTheThread: the model is told never to set thread.
func TestSendSpecReservesTheThread(t *testing.T) {
	h, _ := sendTool(t, newSendWorld("work").deps())
	spec := h.Spec()
	var schema struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil || !strings.Contains(schema.Properties["thread"].Description, "never set it") {
		t.Errorf("thread: %+v, %v", schema.Properties["thread"], err)
	}
}
