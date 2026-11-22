package mailapp_test

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/mailapp"
	"github.com/easycraft/kleia/internal/modules/email/mailapp/mailapptest"
)

// workStore is the StoreID of the delivery store of the Outlook account of
// the fixtures.
const workStore = "0000000038A1BB1005E5101AA1BB08002B2A56C2"

var outlookAcc = email.Account{Address: "alice@corp.test", App: &email.AppAccount{AccountID: workStore}}

func outlookBox(t *testing.T, b mailapp.Bridge) *mailapp.Mailbox {
	t.Helper()
	m, err := mailapp.New(outlookAcc, b, email.KindOutlookClassic)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func outlookSender(t *testing.T, b mailapp.Bridge) *mailapp.Sender {
	t.Helper()
	s, err := mailapp.NewSender(outlookAcc, b, email.KindOutlookClassic)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestClassicOutlookListsItsInboxThroughItsOwnScripts(t *testing.T) {
	b := fixtures(t)
	got, err := outlookBox(t, b).List(context.Background(), email.Query{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].From != (email.Address{Name: "Bob", Email: "bob@example.test"}) ||
		got[1].From != (email.Address{Name: "Doe, Dana", Email: "dana@shop.test"}) || got[0].Seen || !got[1].HasAttachments || !got[2].Seen {
		t.Errorf("listed %+v", got)
	}
	runs := b.Runs()
	if len(runs) != 1 || runs[0].Script != mailapp.OutlookList {
		t.Fatalf("runs %+v", runs)
	}
	if v := in(t, runs[0]); v["account"] != workStore || v["mailbox"] != "" || v["limit"] != float64(10) {
		t.Errorf("list given %s", runs[0].In)
	}
}

func TestAClassicOutlookMessageIDIsItsEntryIDAsBase64URL(t *testing.T) {
	b := fixtures(t)
	got, _ := outlookBox(t, b).List(context.Background(), email.Query{})
	raw, err := base64.RawURLEncoding.DecodeString(string(got[0].ID))
	if err != nil || string(raw) != `{"e":"00000000A1B2C3D4E5F60718293A4B5C6D7E8F900700"}` {
		t.Errorf("id %s: %s, %v", got[0].ID, raw, err)
	}
	m := outlookBox(t, b)
	apple, _ := mailbox(t, b).List(context.Background(), email.Query{})
	for _, bad := range []email.MessageID{
		"not base64!",
		apple[0].ID, // {m, i}: no EntryID
		email.MessageID(base64.RawURLEncoding.EncodeToString([]byte(`{"e":""}`))),
		email.MessageID(base64.RawURLEncoding.EncodeToString([]byte(`{"e":"00AB' OR 1=1"}`))),
		email.MessageID(base64.RawURLEncoding.EncodeToString([]byte(`{"e":"` + strings.Repeat("A", 600) + `"}`))),
	} {
		if _, err := m.Get(context.Background(), bad); !errors.Is(err, email.ErrInvalidMessageID) {
			t.Errorf("get %q: %v", bad, err)
		}
		if _, err := m.Headers(context.Background(), bad); !errors.Is(err, email.ErrInvalidMessageID) {
			t.Errorf("headers %q: %v", bad, err)
		}
	}
	if n := len(b.Runs()); n != 2 {
		t.Errorf("an invalid id reached the app: %d runs", n)
	}
}

func TestClassicOutlookGetsTheHTMLItGivesAndDescribesTheAttachments(t *testing.T) {
	b := fixtures(t)
	list, _ := outlookBox(t, b).List(context.Background(), email.Query{})
	msg, err := outlookBox(t, b).Get(context.Background(), list[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "Your invoice" || msg.From.Email != "dana@shop.test" || msg.Text != "Your invoice is attached.\r\n" ||
		len(msg.To) != 1 || msg.To[0] != (email.Address{Name: "Alice", Email: "alice@corp.test"}) || len(msg.Cc) != 1 {
		t.Errorf("message %+v", msg)
	}
	if !strings.Contains(msg.HTML, "<p>Your invoice: 12 écus.</p>") || msg.Truncated {
		t.Errorf("html %q, truncated %v", msg.HTML, msg.Truncated)
	}
	if len(msg.Attachments) != 2 || msg.Attachments[0] != (email.Attachment{Name: "invoice.pdf", ContentType: "application/pdf", Size: 52311}) ||
		msg.Attachments[1].Name != "logo.png" {
		t.Errorf("attachments %+v", msg.Attachments)
	}
	if v := in(t, b.Runs()[1]); b.Runs()[1].Script != mailapp.OutlookGet || v["id"] != "00000000A1B2C3D4E5F60718293A4B5C6D7E8F900701" || v["mailbox"] != "" || v["account"] != workStore {
		t.Errorf("get given %s", b.Runs()[1].In)
	}
}

func TestClassicOutlookHeadersAreItsTransportHeaders(t *testing.T) {
	b := fixtures(t)
	list, _ := outlookBox(t, b).List(context.Background(), email.Query{})
	h, err := outlookBox(t, b).Headers(context.Background(), list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if h.MessageID != "<lunch-3@example.test>" || len(h.InReplyTo) != 1 || h.InReplyTo[0] != "<lunch-2@example.test>" ||
		len(h.References) != 2 || h.References[0] != "<lunch-1@example.test>" ||
		h.From != (email.Address{Name: "Bob", Email: "bob@example.test"}) || h.Subject != "Lunch on Friday" ||
		!h.Date.Equal(time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("headers %+v", h)
	}
	// A message sent inside the organisation has no transport headers:
	// PR_INTERNET_MESSAGE_ID alone.
	b.Answer(mailapp.OutlookHeaders, `{"ok": true, "data": {"from": "IT <it@corp.test>", "messageId": "<policy@corp.test>", "headers": ""}}`)
	h, err = outlookBox(t, b).Headers(context.Background(), list[0].ID)
	if err != nil || h.MessageID != "<policy@corp.test>" || len(h.References) != 0 {
		t.Errorf("without transport headers: %+v, %v", h, err)
	}
}

func TestClassicOutlookSearchSaysWhenTheInboxHoldsMoreThanTheWindow(t *testing.T) {
	b := fixtures(t)
	got, recent, err := outlookBox(t, b).SearchLimited(context.Background(), email.SearchQuery{Text: "invoice"})
	if err != nil || len(got) != 1 || recent != 500 {
		t.Fatalf("found %+v, recent %d, %v", got, recent, err)
	}
	if r := b.Runs()[0]; r.Script != mailapp.OutlookSearch || in(t, r)["window"] != float64(500) || in(t, r)["text"] != "invoice" {
		t.Errorf("search given %s %s", r.Script, r.In)
	}
}

func TestClassicOutlookSendsOnceAndRepliesThroughItsOwnReply(t *testing.T) {
	b := fixtures(t)
	d := draft
	d.From = email.Address{Email: "alice@corp.test"}
	d.InReplyTo = "<lunch-3@example.test>"
	receipt, err := outlookSender(t, b).Send(context.Background(), d)
	if err != nil || receipt.MessageIDHeader != "" || receipt.Copy != nil {
		t.Fatalf("receipt %+v, %v", receipt, err)
	}
	runs := b.Runs()
	if len(runs) != 1 || runs[0].Script != mailapp.OutlookSend {
		t.Fatalf("runs %+v", runs)
	}
	if v := in(t, runs[0]); v["account"] != workStore || v["from"] != "alice@corp.test" || v["replyTo"] != "<lunch-3@example.test>" || v["window"] != float64(500) {
		t.Errorf("send given %s", runs[0].In)
	}
	b.Fail(mailapp.OutlookSend, mailapp.ErrNotFound)
	if _, err := outlookSender(t, b).Send(context.Background(), d); !errors.Is(err, email.ErrSendRefused) {
		t.Errorf("original gone: %v", err)
	}
	// Outlook's Send() was called, then the script failed.
	b.Answer(mailapp.OutlookSend, `{"error": "outcome_unknown"}`)
	if _, err := outlookSender(t, b).Send(context.Background(), d); !errors.Is(err, email.ErrOutcomeUnknown) {
		t.Errorf("after Send(): %v", err)
	}
	b.Answer(mailapp.OutlookSend, `{"error": "automation_denied"}`)
	if _, err := outlookSender(t, b).Send(context.Background(), d); !errors.Is(err, email.ErrAutomationDenied) {
		t.Errorf("denied in Outlook's warning: %v", err)
	}
}

func TestConnectOffersTheOutlookAccountsThatDeliverWithAnAddress(t *testing.T) {
	b := fixtures(t)
	ids, err := mailapp.Connect(b, email.KindOutlookClassic)(context.Background(), "pc", email.Account{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0].Address != "alice@corp.test" || string(ids[0].Config["appAccount"]) != `"`+workStore+`"` {
		t.Errorf("identities %+v", ids)
	}
	if r := b.Runs(); len(r) != 1 || r[0].Script != mailapp.OutlookAccounts {
		t.Errorf("runs %+v", r)
	}
	gone := mailapptest.New()
	gone.Fail(mailapp.OutlookAccounts, mailapp.ErrAppUnavailable)
	if err := outlookBox(t, gone).Check(context.Background()); !errors.Is(err, email.ErrAppUnavailable) {
		t.Errorf("Outlook gone: %v", err)
	}
}

// TestConnectKeepsTheLongStoreIDsOfDataFilesAndMailboxes: a StoreID holds
// the path of its data file or the DN of its mailbox, far over the 512 of
// an EntryID; it is kept up to 4096 hexadecimal digits, and given back to
// the scripts as it is.
func TestConnectKeepsTheLongStoreIDsOfDataFilesAndMailboxes(t *testing.T) {
	pst, exchange := strings.Repeat("0A", 300), strings.Repeat("B1", 2000)
	b := mailapptest.New()
	b.Answer(mailapp.OutlookAccounts, `{"ok": true, "data": {"accounts": [
  {"id": "`+pst+`", "name": "PST", "addresses": ["alice@home.test"]},
  {"id": "`+exchange+`", "name": "Exchange", "addresses": ["alice@corp.test"]},
  {"id": "`+strings.Repeat("C", 4097)+`", "name": "Too long", "addresses": ["a@too.test"]},
  {"id": "`+strings.Repeat("G", 600)+`", "name": "Not hex", "addresses": ["a@nothex.test"]}
]}}`)
	ids, err := mailapp.Connect(b, email.KindOutlookClassic)(context.Background(), "pc", email.Account{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || string(ids[0].Config["appAccount"]) != `"`+pst+`"` || string(ids[1].Config["appAccount"]) != `"`+exchange+`"` {
		t.Fatalf("identities %+v", ids)
	}
	b.Answer(mailapp.OutlookList, `{"ok": true, "data": {"messages": []}}`)
	m, err := mailapp.New(email.Account{Address: "alice@corp.test", App: &email.AppAccount{AccountID: exchange}}, b, email.KindOutlookClassic)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Check(context.Background()); err != nil {
		t.Errorf("check: %v", err)
	}
	if _, err := m.List(context.Background(), email.Query{}); err != nil {
		t.Fatal(err)
	}
	runs := b.Runs()
	if v := in(t, runs[len(runs)-1]); v["account"] != exchange {
		t.Errorf("list given %s", runs[len(runs)-1].In)
	}
	apple := mailapptest.New()
	apple.Answer(mailapp.AppleAccounts, `{"ok": true, "data": {"accounts": [
  {"id": "`+pst+`", "name": "Long", "addresses": ["alice@icloud.test"]}
]}}`)
	if _, err := mailapp.Connect(apple, email.KindAppleMail)(context.Background(), "mac", email.Account{}, nil); !errors.Is(err, mailapp.ErrAppAccountMissing) {
		t.Errorf("an Apple Mail id over 512: %v", err)
	}
}
