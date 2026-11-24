package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/emersion/go-message/mail"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of Gmail accounts (E10-7).
//
// Google is faked on loopback by googleFake (google_fake_test.go): its
// authorization server, its Gmail API over TLS and the system browser. The
// steps here are Google's side, shared by the settings' sign-in
// (connect_steps_test.go) and the tools and the panel (the world of
// email_tools_steps_test.go), and the tools' own Gmail steps. Kleia reaches
// the gmail kind through gmail_seam_test.go only.

// initGoogle sets Google up afresh for every scenario and returns it.
func initGoogle(sc *godog.ScenarioContext) func() *googleFake {
	var g *googleFake
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		g = newGoogleFake()
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		g.close()
		return ctx, nil
	})

	// Google and its mailboxes.
	step(sc, `^Google's sign-in, faked on loopback, knows Kleia's client "([^"]+)" with the secret "([^"]+)" and the Google account "([^"]+)"$`,
		func(client, secret, user string) error {
			if err := g.knows(client, secret, user); err != nil {
				return err
			}
			g.set(func() { g.kleia = [2]string{client, secret} })
			return nil
		})
	step(sc, `^Kleia is built without a Google client of its own$`, func() {
		g.set(func() { g.kleia = [2]string{} })
	})
	step(sc, `^the Gmail mailbox of "([^"]+)" holds the messages:$`, func(user string, table *godog.Table) error {
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		for _, r := range rows {
			date, err := time.Parse(time.RFC3339, r["date"])
			if err != nil {
				return fmt.Errorf("date %q: %w", r["date"], err)
			}
			g.hold(user, &gmailMessage{
				id: r["id"], thread: r["thread"], from: r["from"], subject: r["subject"], date: date, unread: r["seen"] != "yes",
			})
		}
		return nil
	})
	step(sc, `^the Gmail mailbox of "([^"]+)" holds the message "([^"]+)"$`, func(user, subject string) {
		g.hold(user, &gmailMessage{
			id: "18c0f", from: "Google <no-reply@accounts.google.test>", subject: subject, date: referenceDate.Add(-time.Hour),
		})
	})
	step(sc, `^the Gmail mailbox of "([^"]+)" also holds the unread message "([^"]+)" from "([^"]+)", dated (\S+), with "([^"]+)" attached and the HTML body:$`,
		func(user, subject, from, date, attachment string, body *godog.DocString) error {
			at, err := time.Parse(time.RFC3339, date)
			if err != nil {
				return fmt.Errorf("date %q: %w", date, err)
			}
			g.hold(user, &gmailMessage{
				id: "18c4d", from: from, subject: subject, date: at, unread: true, html: body.Content, attachment: attachment,
			})
			return nil
		})
	step(sc, `^the Gmail message "([^"]+)" carries the headers:$`, func(subject string, table *godog.Table) error {
		m, err := g.message(subject)
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, r := range rows {
			switch r["header"] {
			case "Message-ID":
				m.messageID = r["value"]
			case "References":
				m.references = r["value"]
			case "In-Reply-To":
				m.inReplyTo = r["value"]
			default:
				return fmt.Errorf("the fake Gmail message cannot carry the header %q", r["header"])
			}
		}
		return nil
	})

	// What the user does in Google's page, and how Google answers.
	step(sc, `^the user refuses the access in Google's page$`, func() { g.set(func() { g.consent = consentDeny }) })
	step(sc, `^the user allows only "([^"]+)" in Google's page$`, func(short string) error {
		scope, err := gmailScope(short)
		g.set(func() { g.granted = []string{scope} })
		return err
	})
	step(sc, `^before the user allows the access, another page calls Kleia's sign-in address with another state$`, func() {
		g.set(func() { g.consent = consentStray })
	})
	step(sc, `^Google's access tokens expire as soon as they are issued$`, func() { g.set(func() { g.expired = true }) })
	step(sc, `^Google's access tokens expire as soon as they are issued, and each renewal hands out a new refresh token$`, func() {
		g.set(func() { g.expired, g.rotate = true, true })
	})
	step(sc, `^Google no longer accepts the refresh token$`, func() { g.set(func() { g.refreshFail = "invalid_grant" }) })
	step(sc, `^Google's token endpoint does not answer$`, func() { g.auth.Close() })
	step(sc, `^Google's token endpoint answers with a server error$`, func() { g.set(func() { g.refreshFail = "server_error" }) })

	// What Google saw.
	step(sc, `^the browser was opened once, on Google's consent page for the client "([^"]+)", asking with a PKCE challenge for offline access to (.+)$`,
		func(client, scopes string) error { return expectConsent(g, client, quotedList(scopes)) })
	step(sc, `^Google gave its code once, to Kleia's loopback address, against the verifier of that challenge$`, func() error {
		return expectExchange(g)
	})
	step(sc, `^Kleia's sign-in address no longer answers$`, func() error {
		answers, err := g.redirectAnswers()
		if err != nil {
			return err
		}
		if answers {
			return errors.New("Kleia still listens on its sign-in address after the sign-in ended")
		}
		return nil
	})
	step(sc, `^that call was turned away with the status (\d+)$`, func(status int) error {
		seen := g.snapshot()
		if seen.stray == nil {
			return errors.New("no call was made to Kleia's sign-in address with another state")
		}
		if *seen.stray != status {
			return fmt.Errorf("the call with another state was answered %d, expected %d", *seen.stray, status)
		}
		return nil
	})
	step(sc, `^Google renewed the access token at least (\d+) times, and the browser was opened only for the sign-in$`, func(n int) error {
		seen := g.snapshot()
		if seen.renewals < n {
			return fmt.Errorf("Google renewed the access token %d time(s), expected at least %d", seen.renewals, n)
		}
		return expectOpenedOnce(seen)
	})
	step(sc, `^the browser was opened only for the sign-in$`, func() error { return expectOpenedOnce(g.snapshot()) })

	// The Gmail API.
	step(sc, `^the Gmail API was asked to change nothing$`, func() error {
		if changes := g.snapshot().changes; len(changes) != 0 {
			return fmt.Errorf("the Gmail API was asked to change a mailbox: %q", changes)
		}
		return nil
	})
	step(sc, `^the Gmail API was asked for no attachment$`, func() error {
		if fetched := g.snapshot().fetched; len(fetched) != 0 {
			return fmt.Errorf("the Gmail API was asked for the attachments of %q", fetched)
		}
		return nil
	})
	step(sc, `^"([^"]+)" is still unread in its Gmail mailbox$`, func(subject string) error {
		m, err := g.message(subject)
		if err != nil {
			return err
		}
		if !m.unread {
			return fmt.Errorf("%q was marked read", subject)
		}
		return nil
	})
	step(sc, `^Gmail was given one message to send, in the thread "([^"]+)"$`, func(thread string) error {
		s, err := sentThroughGmail(g)
		if err != nil {
			return err
		}
		return sameValue("Gmail thread of the message sent", s.thread, thread)
	})
	step(sc, `^the message given to Gmail has the headers:$`, func(table *godog.Table) error {
		msg, err := gmailSentMessage(g)
		if err != nil {
			return err
		}
		return expectMessageHeaders("message given to Gmail", &msg.Header, table)
	})

	return func() *googleFake { return g }
}

func expectConsent(g *googleFake, client string, short []string) error {
	seen := g.snapshot()
	if len(seen.opened) != 1 || len(seen.consents) != 1 {
		return fmt.Errorf("the browser was opened %d time(s) and Google's consent page asked %d time(s), expected once each: %q",
			len(seen.opened), len(seen.consents), seen.opened)
	}
	if err := g.browserErrors(); err != nil {
		return err
	}
	q := seen.consents[0]
	scopes := strings.Fields(q.Get("scope"))
	var errs []error
	for _, s := range short {
		full, err := gmailScope(s)
		if err != nil {
			return err
		}
		if !slices.Contains(scopes, full) {
			errs = append(errs, fmt.Errorf("the consent page asks for %q, without %s", scopes, full))
		}
	}
	errs = append(errs,
		sameValue("client asked for", q.Get("client_id"), client),
		sameValue("access_type", q.Get("access_type"), "offline"),
		sameValue("code_challenge_method", q.Get("code_challenge_method"), "S256"),
	)
	if n := len(q.Get("code_challenge")); n != 43 {
		errs = append(errs, fmt.Errorf("the PKCE challenge is %d characters long, expected 43 (S256, base64url)", n))
	}
	if len(q.Get("state")) < 43 {
		errs = append(errs, fmt.Errorf("the state %q is shorter than 32 random bytes in base64url", q.Get("state")))
	}
	if !loopbackRedirect(q.Get("redirect_uri")) {
		errs = append(errs, fmt.Errorf("the redirect URI %q is not http on loopback, at the root path", q.Get("redirect_uri")))
	}
	return errors.Join(errs...)
}

func expectExchange(g *googleFake) error {
	seen := g.snapshot()
	if len(seen.exchanges) != 1 {
		return fmt.Errorf("Google was asked %d time(s) to exchange a code, expected once", len(seen.exchanges))
	}
	ex := seen.exchanges[0]
	if !ex.verifierMatch {
		return errors.New("the code was exchanged without the verifier of the PKCE challenge")
	}
	if len(seen.consents) != 1 {
		return fmt.Errorf("%d consent(s) for one exchange", len(seen.consents))
	}
	return sameValue("redirect URI of the exchange", ex.redirect, seen.consents[0].Get("redirect_uri"))
}

func expectOpenedOnce(seen googleSeen) error {
	if len(seen.opened) != 1 {
		return fmt.Errorf("the browser was opened %d time(s), expected once, for the sign-in: %q", len(seen.opened), seen.opened)
	}
	return nil
}

func sentThroughGmail(g *googleFake) (gmailSend, error) {
	sent := g.snapshot().sent
	if len(sent) != 1 {
		return gmailSend{}, fmt.Errorf("Gmail was given %d message(s) to send, expected one", len(sent))
	}
	return sent[0], nil
}

func gmailSentMessage(g *googleFake) (*mail.Reader, error) {
	s, err := sentThroughGmail(g)
	if err != nil {
		return nil, err
	}
	r, err := mail.CreateReader(bytes.NewReader(s.raw))
	if err != nil {
		return nil, fmt.Errorf("the message given to Gmail is not a message: %w", err)
	}
	return r, nil
}

// The tools and the panel on a Gmail account.

// gmailAccount is a Gmail account of the tools' settings.
type gmailAccount struct {
	id, address string
}

// gmailTools is the Gmail side of the tools' world.
type gmailTools struct {
	accounts []gmailAccount
	keychain *accountKeychain // the refresh tokens
	cache    any              // Kleia's token cache, kept for the scenario
}

func initGmail(sc *godog.ScenarioContext, world func() *emailToolsWorld, google func() *googleFake) {
	step(sc, `^the Gmail account "([^"]+)" of "([^"]+)" was signed in from the settings$`,
		func(id, user string) error {
			w := world()
			client, _ := google().kleiaClient()
			refresh, err := google().signedIn(client, user)
			if err != nil {
				return err
			}
			w.gmail.accounts = append(w.gmail.accounts, gmailAccount{id: id, address: user})
			w.gmail.keychain.values[module.AccountSecretRef(email.ID, id, "refreshtoken")] = refresh
			return nil
		})
	step(sc, `^the model sees only the subjects (.+)$`, func(subjects string) error {
		listed, err := world().latestListing()
		if err != nil {
			return err
		}
		got := make([]string, 0, len(listed.Messages))
		for _, m := range listed.Messages {
			got = append(got, m.Subject)
		}
		if want := quotedList(subjects); !slices.Equal(got, want) {
			return fmt.Errorf("the model sees %q, expected %q", got, want)
		}
		return nil
	})
	step(sc, `^the model is told the Message-ID of the message given to Gmail$`, func() error {
		content, err := world().result(email.ToolSend)
		if err != nil {
			return err
		}
		var res struct {
			MessageID string `json:"messageId"`
		}
		if err := json.Unmarshal([]byte(content), &res); err != nil {
			return fmt.Errorf("the model is told %q, not a sending result: %w", content, err)
		}
		msg, err := gmailSentMessage(google())
		if err != nil {
			return err
		}
		header := strings.TrimSpace(msg.Header.Get("Message-Id"))
		if header == "" {
			return errors.New("the message given to Gmail has no Message-ID")
		}
		return sameValue("message id told to the model", res.MessageID, header)
	})
	step(sc, `^the panel receives the HTML body of "([^"]+)" exactly as Gmail holds it$`, func(subject string) error {
		m, err := google().message(subject)
		if err != nil {
			return err
		}
		opened := world().panel.message
		if opened == nil {
			return errors.New("the user opened no message")
		}
		if strings.TrimSpace(opened.HTML) != strings.TrimSpace(m.html) {
			return fmt.Errorf("the panel receives the HTML %q, expected it as Gmail holds it: %q", opened.HTML, m.html)
		}
		return nil
	})
}

// gmailSettings adds the Gmail accounts to the tools' settings, as Save
// writes them to config.yaml: the address, no secret.
func (w *emailToolsWorld) gmailSettings(accounts map[string]ports.AccountConfig) {
	for _, a := range w.gmail.accounts {
		cfg, _ := json.Marshal(map[string]string{"address": a.address})
		accounts[a.id] = ports.AccountConfig{Kind: gmailKind, Config: cfg}
	}
}

// withGmailAccounts wires the gmail kind when the scenario has a Gmail
// account; the dependencies are unchanged otherwise.
func (w *emailToolsWorld) withGmailAccounts(d email.Deps) (email.Deps, error) {
	if len(w.gmail.accounts) == 0 {
		return d, nil
	}
	g := w.google()
	client, err := g.apiClient()
	if err != nil {
		return d, err
	}
	kleia, secret := g.kleiaClient()
	return withGmail(d, gmailRig{
		authURL: g.authURL(), tokenURL: g.tokenURL(), apiBase: g.apiBase(), client: client,
		store: w.gmail.keychain, open: g.open, cache: &w.gmail.cache,
		builtinClient: kleia, builtinSecret: secret,
	})
}
