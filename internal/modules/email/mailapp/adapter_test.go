package mailapp_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/mailapp"
	"github.com/easycraft/kleia/internal/modules/email/mailapp/mailapptest"
)

const icloud = "5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10"

var acc = email.Account{Address: "alice@icloud.test", App: &email.AppAccount{AccountID: icloud}}

func fixtures(t *testing.T) *mailapptest.Bridge {
	t.Helper()
	b, err := mailapptest.FromDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mailbox(t *testing.T, b mailapp.Bridge) *mailapp.Mailbox {
	t.Helper()
	m, err := mailapp.New(acc, b, email.KindAppleMail)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func sender(t *testing.T, b mailapp.Bridge) *mailapp.Sender {
	t.Helper()
	s, err := mailapp.NewSender(acc, b, email.KindAppleMail)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// in is the JSON a run was given, decoded.
func in(t *testing.T, r mailapptest.Run) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(r.In, &v); err != nil {
		t.Fatalf("%s was given %s, not a JSON object: %v", r.Script, r.In, err)
	}
	return v
}

func TestNewNeedsAnAppAccountAKindAndABridge(t *testing.T) {
	b := mailapptest.New()
	for _, c := range []struct {
		acc  email.Account
		b    mailapp.Bridge
		kind string
	}{
		{email.Account{Address: "a@b.test"}, b, email.KindAppleMail},
		{email.Account{App: &email.AppAccount{}}, b, email.KindAppleMail},
		{acc, b, email.KindGmail},
		{acc, nil, email.KindAppleMail},
	} {
		if _, err := mailapp.New(c.acc, c.b, c.kind); !errors.Is(err, email.ErrInvalidAccount) {
			t.Errorf("mailbox %+v: %v", c, err)
		}
		if _, err := mailapp.NewSender(c.acc, c.b, c.kind); !errors.Is(err, email.ErrInvalidAccount) {
			t.Errorf("sender %+v: %v", c, err)
		}
	}
	if len(b.Runs()) != 0 {
		t.Error("New ran a script")
	}
}

func TestListReadsTheMailboxNewestFirst(t *testing.T) {
	b := fixtures(t)
	got, err := mailbox(t, b).List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Subject != "Lunch on Friday" || got[0].From != (email.Address{Name: "Bob", Email: "bob@example.test"}) ||
		got[0].Seen || !got[1].HasAttachments || !got[2].Seen || got[2].From.Email != "no-reply@apple.test" {
		t.Errorf("listed %+v", got)
	}
	if want := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC); !got[0].Date.Equal(want) {
		t.Errorf("date %v", got[0].Date)
	}
	runs := b.Runs()
	if len(runs) != 1 || runs[0].Script != mailapp.AppleList {
		t.Fatalf("runs %+v", runs)
	}
	if v := in(t, runs[0]); v["account"] != icloud || v["mailbox"] != "" || v["limit"] != float64(email.DefaultLimit) {
		t.Errorf("list given %s", runs[0].In)
	}
	if _, err := mailbox(t, b).List(context.Background(), email.Query{Limit: email.MaxLimit + 1}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("limit: %v", err)
	}
}

func TestAMessageIDIsTheMailboxAndTheAppIDAsBase64URL(t *testing.T) {
	b := fixtures(t)
	got, _ := mailbox(t, b).List(context.Background(), email.Query{})
	raw, err := base64.RawURLEncoding.DecodeString(string(got[0].ID))
	if err != nil || string(raw) != `{"m":"INBOX","i":"4217"}` {
		t.Errorf("id %s: %s, %v", got[0].ID, raw, err)
	}
	m := mailbox(t, b)
	for _, bad := range []email.MessageID{
		"not base64!",
		email.MessageID(base64.RawURLEncoding.EncodeToString([]byte("not json"))),
		email.MessageID(base64.RawURLEncoding.EncodeToString([]byte(`{"m":"","i":"1"}`))),
		email.MessageID(base64.RawURLEncoding.EncodeToString([]byte(`{"m":"INBOX","i":""}`))),
		email.MessageID(base64.RawURLEncoding.EncodeToString([]byte(`{"m":"IN\nBOX","i":"1"}`))),
		email.MessageID(base64.RawURLEncoding.EncodeToString([]byte(`{"m":"INBOX","i":"` + strings.Repeat("1", 600) + `"}`))),
	} {
		if _, err := m.Get(context.Background(), bad); !errors.Is(err, email.ErrInvalidMessageID) {
			t.Errorf("get %q: %v", bad, err)
		}
		if _, err := m.Headers(context.Background(), bad); !errors.Is(err, email.ErrInvalidMessageID) {
			t.Errorf("headers %q: %v", bad, err)
		}
	}
	if n := len(b.Runs()); n != 1 {
		t.Errorf("an invalid id reached the app: %d runs", n)
	}
}

func TestSearchScansTheWindowAndSaysWhenTheMailboxHoldsMore(t *testing.T) {
	b := fixtures(t)
	m := mailbox(t, b)
	since := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)
	q := email.SearchQuery{Text: "invoice", From: "dana", Since: since, UnseenOnly: true}
	got, recent, err := m.SearchLimited(context.Background(), q)
	if err != nil || len(got) != 1 || got[0].Subject != "Your invoice" || recent != mailapp.SearchWindow || mailapp.SearchWindow != 500 {
		t.Fatalf("found %+v, recent %d, %v", got, recent, err)
	}
	v := in(t, b.Runs()[0])
	if v["window"] != float64(500) || v["text"] != "invoice" || v["from"] != "dana" || v["since"] != "2026-11-19T00:00:00Z" ||
		v["before"] != "" || v["unread"] != true || v["limit"] != float64(email.DefaultLimit) {
		t.Errorf("search given %s", b.Runs()[0].In)
	}
	b.Answer(mailapp.AppleSearch, `{"ok": true, "data": {"messages": [], "total": 500}}`)
	if _, recent, err := m.SearchLimited(context.Background(), q); err != nil || recent != 0 {
		t.Errorf("a mailbox of 500 messages is limited: %d, %v", recent, err)
	}
	if found, err := m.Search(context.Background(), q); err != nil || len(found) != 0 {
		t.Errorf("search %+v, %v", found, err)
	}
	if _, err := m.Search(context.Background(), email.SearchQuery{}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("no criterion: %v", err)
	}
	if _, err := m.Search(context.Background(), email.SearchQuery{Query: email.Query{Limit: -1}, Text: "x"}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("limit: %v", err)
	}
}

func TestGetTakesTheHTMLFromTheSourceAndDescribesTheAttachments(t *testing.T) {
	b := fixtures(t)
	list, _ := mailbox(t, b).List(context.Background(), email.Query{})
	msg, err := mailbox(t, b).Get(context.Background(), list[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "Your invoice" || msg.From.Email != "dana@shop.test" || msg.Text != "Your invoice is attached.\n" ||
		len(msg.To) != 1 || msg.To[0] != (email.Address{Name: "Alice", Email: "alice@icloud.test"}) || len(msg.Cc) != 1 {
		t.Errorf("message %+v", msg)
	}
	if strings.TrimSpace(msg.HTML) != "<p>Your invoice: 12 écus.</p>" || msg.Truncated {
		t.Errorf("html %q, truncated %v", msg.HTML, msg.Truncated)
	}
	if len(msg.Attachments) != 2 || msg.Attachments[1] != (email.Attachment{Name: "invoice.pdf", ContentType: "application/pdf", Size: 9}) {
		t.Errorf("attachments %+v", msg.Attachments)
	}
	v := in(t, b.Runs()[1])
	if v["mailbox"] != "INBOX" || v["id"] != "4211" || v["maxSource"] != float64(4<<20) {
		t.Errorf("get given %s", b.Runs()[1].In)
	}
	// A source without HTML, a text over the bound, a source cut.
	long := strings.Repeat("é", email.MaxPartBytes)
	printed, _ := json.Marshal(map[string]any{"ok": true, "data": map[string]any{
		"text": long, "source": "Subject: x\r\n\r\nplain", "sourceTruncated": true,
	}})
	b.Answer(mailapp.AppleGet, string(printed))
	msg, err = mailbox(t, b).Get(context.Background(), list[1].ID)
	if err != nil || msg.HTML != "" || !msg.Truncated || len(msg.Text) > email.MaxPartBytes || !strings.HasPrefix(long, msg.Text) {
		t.Errorf("cut: html %q, truncated %v, %d bytes, %v", msg.HTML, msg.Truncated, len(msg.Text), err)
	}
}

func TestHeadersOfAReply(t *testing.T) {
	b := fixtures(t)
	list, _ := mailbox(t, b).List(context.Background(), email.Query{})
	h, err := mailbox(t, b).Headers(context.Background(), list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if h.MessageID != "<lunch-3@example.test>" || len(h.InReplyTo) != 1 || h.InReplyTo[0] != "<lunch-2@example.test>" ||
		len(h.References) != 2 || h.References[1] != "<lunch-2@example.test>" || h.Subject != "Lunch on Friday" ||
		h.From != (email.Address{Name: "Bob", Email: "bob@example.test"}) || h.Date.IsZero() {
		t.Errorf("headers %+v", h)
	}
	b.Answer(mailapp.AppleHeaders, `{"ok": true, "data": {"messageId": "solo@example.test", "headers": "Subject: x\n"}}`)
	h, err = mailbox(t, b).Headers(context.Background(), list[0].ID)
	if err != nil || h.MessageID != "<solo@example.test>" || len(h.InReplyTo) != 0 || len(h.References) != 0 {
		t.Errorf("without the header: %+v, %v", h, err)
	}
}

func TestReadErrorsAreThePortsErrors(t *testing.T) {
	b := fixtures(t)
	list, _ := mailbox(t, b).List(context.Background(), email.Query{})
	b.Fail(mailapp.AppleGet, mailapp.ErrNotFound)
	if _, err := mailbox(t, b).Get(context.Background(), list[0].ID); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("gone: %v", err)
	}
	b.Fail(mailapp.AppleList, mailapp.ErrMailboxMissing)
	_, err := mailbox(t, b).List(context.Background(), email.Query{Mailbox: "Projects"})
	if !errors.Is(err, email.ErrInvalidQuery) || !strings.Contains(err.Error(), `mailbox "Projects"`) {
		t.Errorf("mailbox: %v", err)
	}
	for _, e := range []error{mailapp.ErrAutomationDenied, mailapp.ErrAppUnavailable, mailapp.ErrAppAccountMissing} {
		b.Fail(mailapp.AppleSearch, e)
		if _, err := mailbox(t, b).Search(context.Background(), email.SearchQuery{Text: "x"}); !errors.Is(err, e) {
			t.Errorf("%v: %v", e, err)
		}
	}
	if code := email.ErrorCode("mac", mailapp.ErrAutomationDenied); code == nil || code.Code != "email.automation_denied" || code.Params["account"] != "mac" {
		t.Errorf("code %+v", code)
	}
}

func TestTheAppNotAnsweringIsUnreachable(t *testing.T) {
	b := fixtures(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := mailbox(t, b).List(ctx, email.Query{}); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("list: %v", err)
	}
}

func TestCheckFindsTheAccountAndNeverSends(t *testing.T) {
	b := fixtures(t)
	if err := mailbox(t, b).Check(context.Background()); err != nil {
		t.Errorf("read: %v", err)
	}
	if err := sender(t, b).Check(context.Background()); err != nil {
		t.Errorf("send: %v", err)
	}
	gone := email.Account{Address: "x@y.test", App: &email.AppAccount{AccountID: "gone"}}
	m, _ := mailapp.New(gone, b, email.KindAppleMail)
	if err := m.Check(context.Background()); !errors.Is(err, email.ErrAppAccountMissing) {
		t.Errorf("gone: %v", err)
	}
	b.Fail(mailapp.AppleAccounts, mailapp.ErrAutomationDenied)
	if err := mailbox(t, b).Check(context.Background()); !errors.Is(err, email.ErrAutomationDenied) {
		t.Errorf("denied: %v", err)
	}
	for _, r := range b.Runs() {
		if r.Script != mailapp.AppleAccounts {
			t.Errorf("the check ran %s", r.Script)
		}
	}
}

func TestConnectOffersEachAccountWithAnAddress(t *testing.T) {
	b := fixtures(t)
	ids, err := mailapp.Connect(b, email.KindAppleMail)(context.Background(), "mac", email.Account{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0].Address != "alice@icloud.test" || ids[1].Address != "alice@home.test" ||
		string(ids[0].Config["appAccount"]) != `"`+icloud+`"` || string(ids[1].Config["address"]) != `"alice@home.test"` ||
		len(ids[0].Secrets) != 0 || len(ids[0].Config) != 2 {
		t.Errorf("identities %+v", ids)
	}
	b.Answer(mailapp.AppleAccounts, `{"ok": true, "data": {"accounts": []}}`)
	if _, err := mailapp.Connect(b, email.KindAppleMail)(context.Background(), "mac", email.Account{}, nil); !errors.Is(err, email.ErrAppAccountMissing) {
		t.Errorf("no account: %v", err)
	}
	b.Fail(mailapp.AppleAccounts, mailapp.ErrAutomationDenied)
	if _, err := mailapp.Connect(b, email.KindAppleMail)(context.Background(), "mac", email.Account{}, nil); !errors.Is(err, email.ErrAutomationDenied) {
		t.Errorf("denied: %v", err)
	}
	if _, err := mailapp.Connect(b, "nope")(context.Background(), "mac", email.Account{}, nil); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("unknown kind: %v", err)
	}
}
