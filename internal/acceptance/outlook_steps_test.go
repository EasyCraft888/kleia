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

// Steps of Outlook accounts (E10-8).
//
// Microsoft is faked on loopback by microsoftFake (microsoft_fake_test.go):
// its identity platform, Microsoft Graph over TLS and the system browser.
// The steps here are Microsoft's side, shared by the settings' sign-in
// (outlook_connect_steps_test.go) and the tools and the panel (the world of
// email_tools_steps_test.go), and the tools' own Outlook steps. Kleia
// reaches the outlook kind through outlook_seam_test.go only.

// initMicrosoft sets Microsoft up afresh for every scenario and returns it.
func initMicrosoft(sc *godog.ScenarioContext) func() *microsoftFake {
	var ms *microsoftFake
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		ms = newMicrosoftFake()
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		ms.close()
		return ctx, nil
	})

	// Microsoft, its accounts and their inboxes.
	step(sc, `^Microsoft's sign-in, faked on loopback, knows the public client "([^"]+)" and the Microsoft account "([^"]+)"$`,
		func(client, user string) error { return ms.knows(client, user) })
	step(sc, `^the profile of "([^"]+)" gives the mail address "([^"]+)"$`, func(user, address string) {
		ms.set(func() { ms.mailbox(user).mail = address })
	})
	step(sc, `^the profile of "([^"]+)" gives no mail address$`, func(user string) {
		ms.set(func() { ms.mailbox(user).mail = "" })
	})
	step(sc, `^the Outlook inbox of "([^"]+)" holds the messages:$`, func(user string, table *godog.Table) error {
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		for _, r := range rows {
			date, err := time.Parse(time.RFC3339, r["date"])
			if err != nil {
				return fmt.Errorf("date %q: %w", r["date"], err)
			}
			ms.hold(user, &graphMessage{id: r["id"], from: r["from"], subject: r["subject"], date: date, unread: r["seen"] != "yes"})
		}
		return nil
	})
	step(sc, `^the Outlook inbox of "([^"]+)" holds the message "([^"]+)"$`, func(user, subject string) {
		ms.hold(user, &graphMessage{
			id: "AAMkAGE0=", from: "Microsoft <no-reply@microsoft.test>", subject: subject, date: referenceDate.Add(-time.Hour),
		})
	})
	step(sc, `^the Outlook inbox of "([^"]+)" also holds the unread message "([^"]+)" from "([^"]+)", dated (\S+), with "([^"]+)" attached and the HTML body:$`,
		func(user, subject, from, date, attachment string, body *godog.DocString) error {
			at, err := time.Parse(time.RFC3339, date)
			if err != nil {
				return fmt.Errorf("date %q: %w", date, err)
			}
			ms.hold(user, &graphMessage{
				id: "AAMkAGE5=", from: from, subject: subject, date: at, unread: true, html: body.Content, attachment: attachment,
			})
			return nil
		})
	step(sc, `^the Outlook inbox of "([^"]+)" also holds (\d+) read messages "([^"]+)", received before "([^"]+)", and the unread message "([^"]+)", received before them$`,
		func(user string, n int, subject, after, unread string) error {
			newest, err := ms.message(after)
			if err != nil {
				return err
			}
			for i := range n {
				ms.hold(user, &graphMessage{
					id: fmt.Sprintf("AAMkAGR%03d=", i), from: "Dana <dana@shop.test>", subject: subject,
					date: newest.date.Add(-time.Duration(i+1) * time.Minute),
				})
			}
			ms.hold(user, &graphMessage{
				id: "AAMkAGA0=", from: "Dana <dana@shop.test>", subject: unread, unread: true,
				date: newest.date.Add(-time.Duration(n+1) * time.Minute),
			})
			return nil
		})
	step(sc, `^the Outlook message "([^"]+)" carries the headers:$`, func(subject string, table *godog.Table) error {
		msg, err := ms.message(subject)
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		ms.mu.Lock()
		defer ms.mu.Unlock()
		for _, r := range rows {
			switch r["header"] {
			case "Message-ID":
				msg.messageID = r["value"]
			case "References":
				msg.references = r["value"]
			case "In-Reply-To":
				msg.inReplyTo = r["value"]
			default:
				return fmt.Errorf("the fake Outlook message cannot carry the header %q", r["header"])
			}
		}
		return nil
	})

	// How Microsoft answers.
	step(sc, `^Microsoft's access tokens expire as soon as they are issued$`, func() { ms.set(func() { ms.expired = true }) })
	step(sc, `^Microsoft no longer accepts the refresh token$`, func() { ms.set(func() { ms.refreshFail = "invalid_grant" }) })
	step(sc, `^Microsoft's token endpoint does not answer$`, func() { ms.login.Close() })
	step(sc, `^Microsoft's token endpoint answers with a server error$`, func() { ms.set(func() { ms.refreshFail = "server_error" }) })

	// What Microsoft saw.
	step(sc, `^the browser was opened once, on Microsoft's consent page of the tenant "([^"]+)" for the client "([^"]+)", asking with a PKCE challenge for (.+)$`,
		func(tenant, client, scopes string) error {
			return expectMicrosoftConsent(ms, tenant, client, quotedList(scopes))
		})
	step(sc, `^Microsoft gave its code once, to Kleia's loopback address on "([^"]+)", against the verifier of that challenge, and was sent no client secret$`,
		func(host string) error { return expectMicrosoftExchange(ms, host) })
	step(sc, `^Kleia's loopback address for Microsoft no longer answers$`, func() error {
		answers, err := ms.redirectAnswers()
		if err != nil {
			return err
		}
		if answers {
			return errors.New("Kleia still listens on its sign-in address after the sign-in ended")
		}
		return nil
	})
	step(sc, `^Microsoft renewed the access token at least (\d+) times, and the browser was opened only for the sign-in$`, func(n int) error {
		seen := ms.snapshot()
		if seen.renewals < n {
			return fmt.Errorf("Microsoft renewed the access token %d time(s), expected at least %d", seen.renewals, n)
		}
		return expectOpenedOnceBy(seen.opened)
	})
	step(sc, `^the browser was opened once only, for the Microsoft sign-in$`, func() error {
		return expectOpenedOnceBy(ms.snapshot().opened)
	})

	// Microsoft Graph.
	step(sc, `^every request to Microsoft Graph asked for immutable ids$`, func() error {
		seen := ms.snapshot()
		if len(seen.requests) == 0 {
			return errors.New("Microsoft Graph received no request")
		}
		if len(seen.mutableIDs) != 0 {
			return fmt.Errorf(`these Graph requests came without Prefer: IdType="ImmutableId": %q`, seen.mutableIDs)
		}
		return nil
	})
	step(sc, `^Microsoft Graph was asked to change nothing$`, func() error {
		if changes := ms.snapshot().changes; len(changes) != 0 {
			return fmt.Errorf("Microsoft Graph was asked to change a mailbox: %q", changes)
		}
		return nil
	})
	step(sc, `^Microsoft Graph was asked for no attachment content$`, func() error {
		if fetched := ms.snapshot().fetched; len(fetched) != 0 {
			return fmt.Errorf("Microsoft Graph was asked for content: %q", fetched)
		}
		return nil
	})
	step(sc, `^"([^"]+)" is still unread in its Outlook mailbox$`, func(subject string) error {
		msg, err := ms.message(subject)
		if err != nil {
			return err
		}
		if !msg.unread {
			return fmt.Errorf("%q was marked read", subject)
		}
		return nil
	})
	step(sc, `^Microsoft Graph was given one MIME message to send$`, func() error {
		_, err := sentThroughGraph(ms)
		return err
	})
	step(sc, `^the MIME message given to Microsoft Graph has the headers:$`, func(table *godog.Table) error {
		msg, err := graphSentMessage(ms)
		if err != nil {
			return err
		}
		return expectMessageHeaders("MIME message given to Microsoft Graph", &msg.Header, table)
	})

	return func() *microsoftFake { return ms }
}

func expectMicrosoftConsent(ms *microsoftFake, tenant, client string, scopes []string) error {
	seen := ms.snapshot()
	if len(seen.opened) != 1 || len(seen.consents) != 1 {
		return fmt.Errorf("the browser was opened %d time(s) and Microsoft's consent page asked %d time(s), expected once each: %q",
			len(seen.opened), len(seen.consents), seen.opened)
	}
	if err := ms.browserErrors(); err != nil {
		return err
	}
	c := seen.consents[0]
	asked := strings.Fields(c.query.Get("scope"))
	for i, s := range asked {
		asked[i] = graphScope(s)
	}
	var errs []error
	for _, s := range scopes {
		if !slices.Contains(asked, s) {
			errs = append(errs, fmt.Errorf("the consent page asks for %q, without %s", asked, s))
		}
	}
	errs = append(errs,
		sameValue("tenant of the consent page", c.tenant, tenant),
		sameValue("client asked for", c.query.Get("client_id"), client),
		sameValue("code_challenge_method", c.query.Get("code_challenge_method"), "S256"),
	)
	if n := len(c.query.Get("code_challenge")); n != 43 {
		errs = append(errs, fmt.Errorf("the PKCE challenge is %d characters long, expected 43 (S256, base64url)", n))
	}
	if len(c.query.Get("state")) < 43 {
		errs = append(errs, fmt.Errorf("the state %q is shorter than 32 random bytes in base64url", c.query.Get("state")))
	}
	if c.query.Has("client_secret") {
		errs = append(errs, errors.New("the consent page was given a client secret"))
	}
	return errors.Join(errs...)
}

func expectMicrosoftExchange(ms *microsoftFake, host string) error {
	seen := ms.snapshot()
	if len(seen.exchanges) != 1 || len(seen.consents) != 1 {
		return fmt.Errorf("Microsoft was asked %d time(s) to exchange a code after %d consent(s), expected once each",
			len(seen.exchanges), len(seen.consents))
	}
	ex := seen.exchanges[0]
	var errs []error
	if ex.secretSent {
		errs = append(errs, errors.New("a client secret was sent to Microsoft's token endpoint: Kleia is a public client"))
	}
	if !ex.verifierMatch {
		errs = append(errs, errors.New("the code was exchanged without the verifier of the PKCE challenge"))
	}
	if !localhostRedirect(ex.redirect) || !strings.HasPrefix(ex.redirect, "http://"+host+":") {
		errs = append(errs, fmt.Errorf("the code was given to %q, not to http://%s:<port>", ex.redirect, host))
	}
	errs = append(errs,
		sameValue("redirect URI of the exchange", ex.redirect, seen.consents[0].query.Get("redirect_uri")),
		sameValue("tenant of the exchange", ex.tenant, seen.consents[0].tenant),
	)
	return errors.Join(errs...)
}

func expectOpenedOnceBy(opened []string) error {
	if len(opened) != 1 {
		return fmt.Errorf("the browser was opened %d time(s), expected once, for the sign-in: %q", len(opened), opened)
	}
	return nil
}

func sentThroughGraph(ms *microsoftFake) (graphSend, error) {
	sent := ms.snapshot().sent
	if len(sent) != 1 {
		return graphSend{}, fmt.Errorf("Microsoft Graph was given %d message(s) to send, expected one", len(sent))
	}
	if !sent[0].mime {
		return graphSend{}, fmt.Errorf("Microsoft Graph was given a JSON message, which loses In-Reply-To and References, not MIME: %s", sent[0].raw)
	}
	return sent[0], nil
}

func graphSentMessage(ms *microsoftFake) (*mail.Reader, error) {
	s, err := sentThroughGraph(ms)
	if err != nil {
		return nil, err
	}
	r, err := mail.CreateReader(bytes.NewReader(s.raw))
	if err != nil {
		return nil, fmt.Errorf("the MIME message given to Microsoft Graph is not a message: %w", err)
	}
	return r, nil
}

// The tools and the panel on an Outlook account.

// outlookAccount is an Outlook account of the tools' settings.
type outlookAccount struct {
	id, address, client string
}

// outlookTools is the Outlook side of the tools' world. Its token cache is
// the Gmail side's: one per world, as cmd/assistant keeps one.
type outlookTools struct {
	accounts []outlookAccount
	keychain *accountKeychain // the refresh tokens
}

func initOutlook(sc *godog.ScenarioContext, world func() *emailToolsWorld, microsoft func() *microsoftFake) {
	step(sc, `^the Outlook account "([^"]+)" of "([^"]+)" was signed in from the settings with the client "([^"]+)"$`,
		func(id, user, client string) error {
			w := world()
			refresh, err := microsoft().signedIn(client, user)
			if err != nil {
				return err
			}
			w.outlook.accounts = append(w.outlook.accounts, outlookAccount{id: id, address: user, client: client})
			w.outlook.keychain.values[module.AccountSecretRef(email.ID, id, "refreshtoken")] = refresh
			return nil
		})
	step(sc, `^the model is told it searched only the (\d+) most recent matches of the account "([^"]+)"$`, func(n int, id string) error {
		limits, err := world().searchLimits()
		if err != nil {
			return err
		}
		want := searchLimit{Account: id, SearchedRecent: n}
		if !slices.Contains(limits, want) {
			return fmt.Errorf("the model is told the search limits %+v, expected %+v among them", limits, want)
		}
		return nil
	})
	step(sc, `^the model is told of no search limit$`, func() error {
		limits, err := world().searchLimits()
		if err != nil {
			return err
		}
		if len(limits) != 0 {
			return fmt.Errorf("the model is told the search limits %+v, expected none", limits)
		}
		return nil
	})
	step(sc, `^the model is told the Message-ID of the message given to Microsoft Graph$`, func() error {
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
		msg, err := graphSentMessage(microsoft())
		if err != nil {
			return err
		}
		header := strings.TrimSpace(msg.Header.Get("Message-Id"))
		if header == "" {
			return errors.New("the MIME message given to Microsoft Graph has no Message-ID")
		}
		return sameValue("message id told to the model", res.MessageID, header)
	})
	step(sc, `^the panel receives the HTML body of "([^"]+)" exactly as Outlook holds it$`, func(subject string) error {
		msg, err := microsoft().message(subject)
		if err != nil {
			return err
		}
		opened := world().panel.message
		if opened == nil {
			return errors.New("the user opened no message")
		}
		if strings.TrimSpace(opened.HTML) != strings.TrimSpace(msg.html) {
			return fmt.Errorf("the panel receives the HTML %q, expected it as Outlook holds it: %q", opened.HTML, msg.html)
		}
		return nil
	})
}

// searchLimit is a limit of a search, as email.search tells it to the
// model (E10-8, the shape of E10-9).
type searchLimit struct {
	Account        string `json:"account"`
	SearchedRecent int    `json:"searchedRecent"`
}

func (w *emailToolsWorld) searchLimits() ([]searchLimit, error) {
	content, err := w.result("email.search")
	if err != nil {
		return nil, err
	}
	var res struct {
		Limits []searchLimit `json:"limits"`
	}
	if err := json.Unmarshal([]byte(content), &res); err != nil {
		return nil, fmt.Errorf("email.search returned %q, not a listing: %w", content, err)
	}
	return res.Limits, nil
}

// outlookSettings adds the Outlook accounts to the tools' settings, as Save
// writes them to config.yaml: the client ID and the address, the tenant
// left to its default, no secret.
func (w *emailToolsWorld) outlookSettings(accounts map[string]ports.AccountConfig) {
	for _, a := range w.outlook.accounts {
		cfg, _ := json.Marshal(map[string]string{"clientId": a.client, "address": a.address})
		accounts[a.id] = ports.AccountConfig{Kind: outlookKind, Config: cfg}
	}
}

// withOutlookAccounts wires the outlook kind when the scenario has an
// Outlook account; the dependencies are unchanged otherwise.
func (w *emailToolsWorld) withOutlookAccounts(d email.Deps) (email.Deps, error) {
	if len(w.outlook.accounts) == 0 {
		return d, nil
	}
	ms := w.microsoft()
	client, err := ms.graphClient()
	if err != nil {
		return d, err
	}
	return withOutlook(d, outlookRig{
		loginBase: ms.loginBase(), graphBase: ms.graphBase(), client: client,
		store: w.outlook.keychain, open: ms.open, cache: &w.gmail.cache,
	})
}
