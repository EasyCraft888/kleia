package email_test

import (
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
)

func TestIndexTextHeaderBlockAndBody(t *testing.T) {
	m := email.Message{
		From:    email.Address{Name: "Bob", Email: "bob@example.test"},
		To:      []email.Address{{Name: "Alice", Email: "alice@work.test"}, {Email: "carol@work.test"}},
		Cc:      []email.Address{{Email: "dave@work.test"}},
		Subject: "Budget review",
		Date:    time.Date(2026, 3, 10, 10, 0, 0, 0, time.FixedZone("CET", 3600)),
		Text:    "The pelican budget is approved.\r\n",
	}
	want := "From: Bob <bob@example.test>\nTo: Alice <alice@work.test>, carol@work.test\nCc: dave@work.test\n" +
		"Subject: Budget review\nDate: 2026-03-10T09:00:00Z\n\nThe pelican budget is approved."
	if got := email.IndexText(m); got != want {
		t.Errorf("text\n%q\nwant\n%q", got, want)
	}
	if got := email.IndexText(email.Message{Subject: "Empty"}); got != "Subject: Empty" {
		t.Errorf("no body: %q", got)
	}
	if got := email.IndexText(email.Message{Subject: "Two\r\nlines", From: email.Address{Name: "Bob\nX", Email: "bob@example.test"}}); got != "From: Bob X <bob@example.test>\nSubject: Two  lines" {
		t.Errorf("header values on one line: %q", got)
	}
}

func TestIndexTextBody(t *testing.T) {
	cases := []struct {
		name, subject, text, html string
		keep, drop                []string
	}{
		{name: "quoted lines and their attribution",
			text: "Agreed, ship it.\n\nOn Tue, 10 Mar 2026 at 09:00, Bob <bob@example.test> wrote:\n> The pelican budget.\n>> Older.\n",
			keep: []string{"Agreed, ship it."}, drop: []string{"pelican", "Older", "wrote"}},
		{name: "an attribution cut over two lines",
			text: "Yes.\nOn Tue, 10 Mar 2026 at 09:00, Bob\n<bob@example.test> wrote:\n> The pelican.",
			keep: []string{"Yes."}, drop: []string{"pelican", "Bob", "wrote"}},
		{name: "a French attribution",
			text: "D'accord.\nLe mar. 10 mars 2026, Bob a écrit :\n> Le pélican.", keep: []string{"D'accord."}, drop: []string{"pélican", "écrit"}},
		{name: "the signature",
			text: "See you.\n-- \nAlice Martin\nPhone 555-0199", keep: []string{"See you."}, drop: []string{"Alice Martin", "555-0199"}},
		{name: "a double dash in the text is not a signature",
			text: "Range 1 -- 5.\n--x\nEnd.", keep: []string{"Range 1 -- 5.", "--x", "End."}},
		{name: "Outlook's original message",
			text: "Fine.\n\n-----Original Message-----\nFrom: Bob\nThe pelican.", keep: []string{"Fine."}, drop: []string{"pelican", "Original"}},
		{name: "a forward keeps the forwarded message, quotes included",
			text: "FYI.\n-- \nAlice\n\n---------- Forwarded message ---------\nFrom: Bob\n> The pelican.\n-- \nBob's phone",
			keep: []string{"FYI.", "Forwarded message", "> The pelican.", "Bob's phone"}, drop: []string{"Alice"}},
		{name: "a forward by its subject", subject: "Fwd: plans",
			text: "On Tue, Bob wrote:\n> The pelican.", keep: []string{"The pelican.", "wrote"}},
		{name: "HTML", html: "<html><head><title>T</title></head><body><p>The <b>heron</b> count.</p></body></html>",
			keep: []string{"The heron count."}, drop: []string{"<b>", "<p>", "T\n"}},
		{name: "a Gmail quote",
			html: `<div dir="ltr">Count me in.</div><br><div class="gmail_quote"><div class="gmail_attr">On Tue, Bob wrote:<br></div>` +
				`<blockquote class="gmail_quote">The <div>pelican</div> budget.</blockquote></div><p>After.</p>`,
			keep: []string{"Count me in.", "After."}, drop: []string{"pelican", "wrote"}},
		{name: "a Gmail forward is kept",
			html: `<div>FYI</div><div class="gmail_quote"><div class="gmail_attr">---------- Forwarded message ---------<br>From: Bob</div><div>The pelican.</div></div>`,
			keep: []string{"FYI", "The pelican."}},
		{name: "an Apple Mail quote",
			html: `<div>Sure.</div><div><br><blockquote type="cite"><div>The pelican.</div></blockquote></div>`, keep: []string{"Sure."}, drop: []string{"pelican"}},
		{name: "a Thunderbird quote",
			html: `<p>Sure.</p><div class="moz-cite-prefix">On Tue, Bob wrote:<br></div><blockquote type="cite">The pelican.</blockquote>`,
			keep: []string{"Sure."}, drop: []string{"pelican", "wrote"}},
		{name: "an Outlook reply",
			html: `<div>Done.</div><div id="appendonsend"></div><hr style="x"><div id="divRplyFwdMsg"><b>From:</b> Bob</div><div>The pelican.</div>`,
			keep: []string{"Done."}, drop: []string{"pelican", "Bob"}},
		{name: "an Outlook rule",
			html: `<div>Done.</div><hr id="stopSpelling">The pelican.`, keep: []string{"Done."}, drop: []string{"pelican"}},
		{name: "a quote never closed drops the rest",
			html: `<p>Mine.</p><blockquote type="cite">The pelican`, keep: []string{"Mine."}, drop: []string{"pelican"}},
		{name: "Outlook's history under a rule",
			text: "Noted, thanks.\n\n________________________________\nFrom: Bob <bob@example.test>\nSent: Tuesday, March 10, 2026 9:00 AM\nTo: Alice\nSubject: Budget review\n\nThe pelican.",
			keep: []string{"Noted, thanks."}, drop: []string{"pelican", "Sent:", "____"}},
		{name: "Outlook's history in French, without a rule",
			text: "C'est noté.\n\nDe\u00a0: Bob <bob@example.test>\nEnvoyé\u00a0: mardi 10 mars 2026 09:00\nÀ\u00a0: Alice\nObjet\u00a0: Budget\n\nLe pélican.",
			keep: []string{"C'est noté."}, drop: []string{"pélican", "Envoyé"}},
		{name: "Outlook's history in German, its headers in bold",
			text: "Gut.\n__________\n*Von:* Bob\n*Gesendet:* Dienstag\n\nDer Pelikan.", keep: []string{"Gut."}, drop: []string{"Pelikan"}},
		{name: "a From: line of the text is not a history",
			text: "From: the board, the budget.\nTo be approved.", keep: []string{"From: the board, the budget.", "To be approved."}},
		{name: "an attribution with a no-break space",
			text: "Oui.\nLe 10 mars 2026 à 09:00, Bob <bob@example.test> a écrit\u202f:\n> Le pélican.", keep: []string{"Oui."}, drop: []string{"pélican", "écrit"}},
		{name: "two lines that only look like a split attribution",
			text: "On the other hand, Carol\nwrote: the plan is fine.\nOn reflection she\nwrote:", keep: []string{"On the other hand, Carol", "wrote: the plan", "On reflection she", "wrote:"}},
		{name: "a forward marker inside a quote does not make a forward",
			text: "Yes.\n> ---------- Forwarded message ---------\n> The pelican.", keep: []string{"Yes."}, drop: []string{"pelican", "Forwarded"}},
		{name: "the sender's own blockquote is kept",
			html: `<p>As the report says:</p><blockquote>The heron count is up.</blockquote>`, keep: []string{"As the report says:", "The heron count is up."}},
		{name: "a forward marker inside a quote container does not make a forward",
			html: `<div>Yes.</div><blockquote type="cite"><div>---------- Forwarded message ---------</div><div>The pelican.</div></blockquote>`,
			keep: []string{"Yes."}, drop: []string{"pelican", "Forwarded"}},
		{name: "a lone angle bracket and a tag never closed",
			html: `<p>1 < 2</p><p>end <b`, keep: []string{"1 < 2", "end <b"}},
	}
	for _, c := range cases {
		got := email.IndexText(email.Message{Subject: c.subject, Text: c.text, HTML: c.html})
		for _, k := range c.keep {
			if !strings.Contains(got, k) {
				t.Errorf("%s: %q lost in %q", c.name, k, got)
			}
		}
		for _, d := range c.drop {
			if strings.Contains(got, d) {
				t.Errorf("%s: %q kept in %q", c.name, d, got)
			}
		}
	}
}
