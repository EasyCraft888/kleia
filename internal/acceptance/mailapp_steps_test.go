package acceptance_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of Apple Mail accounts (E10-9, ADR 0029).
//
// Apple Mail is faked by appleMailFake (mailapp_fake_test.go), behind the
// automation bridge: no real mail app runs. The steps here are Apple Mail's
// side, shared by the settings (initConnectMail, on the world of
// accounts_steps_test.go) and by the tools and the panel (initMailApp, on
// the world of email_tools_steps_test.go). Kleia reaches the apple_mail
// kind through mailapp_seam_test.go only.

// initAppleMail sets Apple Mail up afresh for every scenario and returns it.
func initAppleMail(sc *godog.ScenarioContext) func() *appleMailFake {
	var m *appleMailFake
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		m = newAppleMailFake()
		return ctx, nil
	})

	// Apple Mail, its accounts and their inboxes.
	step(sc, `^Apple Mail is installed on this Mac and holds the accounts:$`, func(table *godog.Table) error {
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		return m.install(appleMailKind, rows)
	})
	step(sc, `^classic Outlook is installed on this Windows computer and holds the accounts:$`, func(table *godog.Table) error {
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		return m.install(outlookClassicKind, rows)
	})
	step(sc, `^the (Apple Mail|classic Outlook) inbox of "([^"]+)" holds the messages:$`, func(app, address string, table *godog.Table) error {
		if err := m.is(app); err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		for _, r := range rows {
			date, err := time.Parse(time.RFC3339, r["date"])
			if err != nil {
				return fmt.Errorf("date %q: %w", r["date"], err)
			}
			if err := m.hold(address, &appleMessage{from: r["from"], subject: r["subject"], date: date, read: r["seen"] == "yes"}); err != nil {
				return err
			}
		}
		return nil
	})
	step(sc, `^the (Apple Mail|classic Outlook) inbox of "([^"]+)" holds the message "([^"]+)"$`, func(app, address, subject string) error {
		if err := m.is(app); err != nil {
			return err
		}
		return m.hold(address, &appleMessage{
			from: "Apple <no-reply@apple.test>", subject: subject, date: referenceDate.Add(-time.Hour),
		})
	})
	step(sc, `^the (Apple Mail|classic Outlook) inbox of "([^"]+)" also holds (\d+) read messages "([^"]+)", received before "([^"]+)", and the message "([^"]+)", received before them$`,
		func(app, address string, n int, subject, after, older string) error {
			if err := m.is(app); err != nil {
				return err
			}
			newest, err := m.message(after)
			if err != nil {
				return err
			}
			for i := range n {
				if err := m.hold(address, &appleMessage{
					from: "News <news@shop.test>", subject: subject, read: true,
					date: newest.date.Add(-time.Duration(i+1) * time.Minute),
				}); err != nil {
					return err
				}
			}
			return m.hold(address, &appleMessage{
				from: "Dana <dana@shop.test>", subject: older,
				date: newest.date.Add(-time.Duration(n+1) * time.Minute),
			})
		})
	step(sc, `^the (Apple Mail|classic Outlook) message "([^"]+)" carries the headers:$`, func(app, subject string, table *godog.Table) error {
		if err := m.is(app); err != nil {
			return err
		}
		msg, err := m.message(subject)
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, r := range rows {
			switch r["header"] {
			case "Message-ID":
				msg.messageID = r["value"]
			case "References":
				msg.references = r["value"]
			default:
				return fmt.Errorf("the fake %s message cannot carry the header %q", app, r["header"])
			}
		}
		return nil
	})

	// What happened to Apple Mail.
	step(sc, `^macOS refuses Kleia the control of Apple Mail$`, func() { m.set(func() { m.denied = true }) })
	step(sc, `^the user denies Kleia access in Outlook's programmatic-access warning$`, func() error {
		if err := m.is("classic Outlook"); err != nil {
			return err
		}
		m.set(func() { m.denied = true })
		return nil
	})
	step(sc, `^(Apple Mail|classic Outlook) is no longer available on this computer$`, func(app string) error {
		if err := m.is(app); err != nil {
			return err
		}
		m.set(func() { m.installed = false })
		return nil
	})
	step(sc, `^the Mail account "([^"]+)" was removed from Apple Mail$`, func(name string) error {
		a, err := m.account(name)
		if err != nil {
			return err
		}
		m.set(func() { a.removed = true })
		return nil
	})

	// What Apple Mail did.
	step(sc, `^(Apple Mail|classic Outlook) sent one new message from the (?:Mail|Outlook) account "([^"]+)" to "([^"]+)", about "([^"]+)", reading "([^"]+)"$`,
		func(app, name, to, subject, text string) error {
			if err := m.is(app); err != nil {
				return err
			}
			out, err := m.sentOne(name)
			if err != nil {
				return err
			}
			if out.replyTo != "" {
				return fmt.Errorf("%s sent a reply to %s, expected a new message", app, out.replyTo)
			}
			if len(out.cc) != 0 || len(out.bcc) != 0 {
				return fmt.Errorf("%s also sent the message to cc %q and bcc %q", app, out.cc, out.bcc)
			}
			return errors.Join(
				sameValue("recipients", strings.Join(out.to, ", "), to),
				sameValue("subject", out.subject, subject),
				sameValue("text", strings.TrimSpace(out.text), text),
			)
		})
	step(sc, `^Apple Mail sent one reply, without opening a window, to the message "([^"]+)" of the Mail account "([^"]+)", to "([^"]+)", reading "([^"]+)"$`,
		func(messageID, name, to, text string) error {
			out, err := m.sentOne(name)
			if err != nil {
				return err
			}
			var errs []error
			if out.openingWindow {
				errs = append(errs, errors.New("the reply opened a window in Mail"))
			}
			return errors.Join(append(errs,
				sameValue("original replied to", out.replyTo, messageID),
				sameValue("recipients", strings.Join(out.to, ", "), to),
				sameValue("text", strings.TrimSpace(out.text), text),
			)...)
		})
	step(sc, `^classic Outlook sent one reply, made with its own Reply, to the message "([^"]+)" of the Outlook account "([^"]+)", to "([^"]+)", reading "([^"]+)"$`,
		func(messageID, name, to, text string) error {
			if err := m.is("classic Outlook"); err != nil {
				return err
			}
			out, err := m.sentOne(name)
			if err != nil {
				return err
			}
			return errors.Join(
				m.repliedThrough(sendScript(outlookClassicKind), messageID),
				sameValue("original replied to", out.replyTo, messageID),
				sameValue("recipients", strings.Join(out.to, ", "), to),
				sameValue("text", strings.TrimSpace(out.text), text),
			)
		})
	step(sc, `^(Apple Mail|classic Outlook) sent nothing$`, func(app string) error {
		if err := m.is(app); err != nil {
			return err
		}
		if _, sent := m.snapshot(); len(sent) != 0 {
			return fmt.Errorf("%s sent %d message(s): %+v", app, len(sent), sent)
		}
		return nil
	})
	step(sc, `^(Apple Mail|classic Outlook) was asked for its accounts only$`, func(app string) error {
		if err := m.is(app); err != nil {
			return err
		}
		want := accountsScript(mailApps[app])
		runs, _ := m.snapshot()
		if len(runs) == 0 {
			return fmt.Errorf("%s was asked nothing", app)
		}
		for _, r := range runs {
			if r.script != want {
				return fmt.Errorf("%s was asked to run %q with %s, expected only %s: %q", app, r.script, r.in, want, scripts(runs))
			}
		}
		return nil
	})

	return func() *appleMailFake { return m }
}

// sentOne is the only message Apple Mail sent, from the Mail account named.
func (m *appleMailFake) sentOne(name string) (appleOutgoing, error) {
	a, err := m.account(name)
	if err != nil {
		return appleOutgoing{}, err
	}
	_, sent := m.snapshot()
	if len(sent) != 1 {
		return appleOutgoing{}, fmt.Errorf("Apple Mail sent %d message(s), expected one: %+v", len(sent), sent)
	}
	if sent[0].account != a.id {
		return appleOutgoing{}, fmt.Errorf("Apple Mail sent from the account %q, expected %q (%s)", sent[0].account, a.id, name)
	}
	return sent[0], nil
}

// repliedThrough checks that the app's own reply went through the script
// named, given the Message-ID of the original as data.
func (m *appleMailFake) repliedThrough(script, messageID string) error {
	runs, _ := m.snapshot()
	for _, r := range runs {
		var in struct {
			ReplyTo string `json:"replyTo"`
		}
		if r.script == script && json.Unmarshal(r.in, &in) == nil && in.ReplyTo == messageID {
			return nil
		}
	}
	return fmt.Errorf("no run of %s replied to %s: %q", script, messageID, scripts(runs))
}

// started tells whether the scenario set Apple Mail up.
func (m *appleMailFake) started() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.installed || len(m.accounts) != 0
}

func (m *appleMailFake) installedKind() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.kind
}

func (m *appleMailFake) isInstalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.installed
}

func scripts(runs []appleRun) []string {
	out := make([]string, 0, len(runs))
	for _, r := range runs {
		out = append(out, r.script)
	}
	return out
}

// The tools and the panel on an Apple Mail account.

// mailAppAccount is an account of a mail app (Apple Mail, classic Outlook)
// of the tools' settings.
type mailAppAccount struct {
	id, kind, appAccount, address string
}

func initMailApp(sc *godog.ScenarioContext, world func() *emailToolsWorld, mail func() *appleMailFake) {
	step(sc, `^the (Apple Mail|classic Outlook) account "([^"]+)" was added from the settings for the (?:Mail|Outlook) account of "([^"]+)"$`, func(app, id, address string) error {
		if err := mail().is(app); err != nil {
			return err
		}
		a, err := mail().account(address)
		if err != nil {
			return err
		}
		w := world()
		w.mailApp = append(w.mailApp, mailAppAccount{id: id, kind: mailApps[app], appAccount: a.id, address: a.address})
		return nil
	})
	step(sc, `^the message "([^"]+)" is deleted from (Apple Mail|classic Outlook) while the user approves the reply$`, func(subject, app string) error {
		if err := mail().is(app); err != nil {
			return err
		}
		w := world()
		w.reply.atApproval = append(w.reply.atApproval, func() error { return mail().remove(subject) })
		return nil
	})
	step(sc, `^the model is told it searched only the (\d+) most recent messages of the account "([^"]+)"$`, func(n int, id string) error {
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
	step(sc, `^the model is told no Message-ID$`, func() error {
		content, err := world().result(email.ToolSend)
		if err != nil {
			return err
		}
		var res map[string]json.RawMessage
		if err := json.Unmarshal([]byte(content), &res); err != nil {
			return fmt.Errorf("the model is told %q, not a sending result: %w", content, err)
		}
		if id, ok := res["messageId"]; ok {
			return fmt.Errorf("the model is told the Message-ID %s, which Apple Mail never gave", id)
		}
		return nil
	})
	step(sc, `^the call to "([^"]+)" fails because the email was refused, and nothing was sent$`, func(tool string) error {
		w := world()
		if err := w.expectStatus(tool, command.StatusFailed); err != nil {
			return err
		}
		content, err := w.result(tool)
		if err != nil {
			return err
		}
		if !strings.Contains(content, email.ErrSendRefused.Error()) {
			return fmt.Errorf("the model is told %q, expected it to say %q", content, email.ErrSendRefused.Error())
		}
		return nil
	})
	step(sc, `^the panel lists "([^"]+)" from the account "([^"]+)"$`, func(subject, id string) error {
		page, err := world().panel.listed()
		if err != nil {
			return err
		}
		for _, m := range page.Messages {
			if m.Subject == subject && m.Account == id {
				return nil
			}
		}
		return fmt.Errorf("the panel lists no %q from %q: %+v", subject, id, page.Messages)
	})
}

// mailAppSettings adds the accounts of the mail app to the tools'
// settings, as Save writes them to config.yaml: the app's id of the
// account and its address.
func (w *emailToolsWorld) mailAppSettings(accounts map[string]ports.AccountConfig) {
	for _, a := range w.mailApp {
		cfg, _ := json.Marshal(map[string]string{"appAccount": a.appAccount, "address": a.address})
		accounts[a.id] = ports.AccountConfig{Kind: a.kind, Config: cfg}
	}
}

// withMailAppAccounts wires the kind of the mail app when the scenario has
// an account of it; the dependencies are unchanged otherwise.
func (w *emailToolsWorld) withMailAppAccounts(d email.Deps) (email.Deps, error) {
	if len(w.mailApp) == 0 {
		return d, nil
	}
	m := w.mail()
	return withMailApp(d, mailAppRig{
		mail: m, kind: m.installedKind(), installed: m.isInstalled,
		staging: w.outgoing(), now: w.senderClock,
	})
}

// The settings.

// mailAppPage is what the settings' side of a scenario keeps: the
// module page as the settings screen received it, and how many scripts
// Apple Mail had run just before.
type mailAppPage struct {
	modules   json.RawMessage
	runsSoFar int
}

func initConnectMail(sc *godog.ScenarioContext, world func() *accountsWorld) {
	connected := func(app, id string) error {
		w := world()
		if err := w.mail().is(app); err != nil {
			return err
		}
		w.connectMail(id, mailApps[app])
		if w.err != nil {
			return fmt.Errorf("the connection of %q was refused: %s", id, described(w.err))
		}
		return nil
	}
	step(sc, `^the user connects, from the settings, the (Apple Mail|classic Outlook) account "([^"]+)"$`, func(app, id string) error {
		w := world()
		if err := w.mail().is(app); err != nil {
			return err
		}
		w.connectMail(id, mailApps[app])
		return nil
	})
	step(sc, `^the user connected, from the settings, the (Apple Mail|classic Outlook) account "([^"]+)"$`, connected)
	step(sc, `^the user saves the (Apple Mail|classic Outlook) account "([^"]+)" with the (?:Mail|Outlook) account of "([^"]+)" picked$`, func(app, id, address string) error {
		return world().saveMail(id, mailApps[app], address)
	})
	step(sc, `^the user connected and saved, from the settings, the (Apple Mail|classic Outlook) account "([^"]+)" with the (?:Mail|Outlook) account of "([^"]+)"$`,
		func(app, id, address string) error {
			if err := connected(app, id); err != nil {
				return err
			}
			w := world()
			if err := w.saveMail(id, mailApps[app], address); err != nil {
				return err
			}
			if w.err != nil {
				return fmt.Errorf("saving %q was refused: %s", id, described(w.err))
			}
			return nil
		})
	step(sc, `^the user opens the settings of the email module$`, func() error {
		w := world()
		runs, _ := w.mail().snapshot()
		w.mailApp.runsSoFar = len(runs)
		raw, err := json.Marshal(w.service.Modules(context.Background()))
		if err != nil {
			return fmt.Errorf("the module pages are not JSON: %w", err)
		}
		w.mailApp.modules = raw
		return nil
	})

	step(sc, `^the connection offers the (?:Mail|Outlook) accounts, in order:$`, func(table *godog.Table) error {
		return world().expectMailIdentities(table)
	})
	step(sc, `^the configuration file gives the (Apple Mail|classic Outlook) account "([^"]+)" the (?:store )?id "([^"]+)" and the address "([^"]+)", and nothing else$`,
		func(app, id, appAccount, address string) error {
			return world().expectMailAccount(id, mailApps[app], appAccount, address)
		})
	step(sc, `^the settings offer the kind "([^"]+)" for a new account, but not the kind "([^"]+)"$`, func(offered, hidden string) error {
		kinds, _, err := world().emailPage()
		if err != nil {
			return err
		}
		var errs []error
		if k, ok := kinds[offered]; !ok || k.Available == nil || !*k.Available {
			errs = append(errs, fmt.Errorf("the settings do not offer the kind %q for a new account: %+v", offered, k))
		}
		if k, ok := kinds[hidden]; !ok {
			errs = append(errs, fmt.Errorf("the settings no longer describe the kind %q, which an account saved earlier needs, only %q",
				hidden, slices.Sorted(maps.Keys(kinds))))
		} else if k.Available == nil || *k.Available {
			errs = append(errs, fmt.Errorf("the settings offer the kind %q for a new account where it is not available", hidden))
		}
		return errors.Join(errs...)
	})
	step(sc, `^the settings list the account "([^"]+)" of kind "([^"]+)"$`, func(id, kind string) error {
		_, accounts, err := world().emailPage()
		if err != nil {
			return err
		}
		for _, a := range accounts {
			if a.ID == id {
				return sameValue("kind of "+id, a.Kind, kind)
			}
		}
		return fmt.Errorf("the settings list no account %q: %+v", id, accounts)
	})
	step(sc, `^opening the settings asked (Apple Mail|classic Outlook) nothing$`, func(app string) error {
		w := world()
		if err := w.mail().is(app); err != nil {
			return err
		}
		runs, _ := w.mail().snapshot()
		if asked := runs[w.mailApp.runsSoFar:]; len(asked) != 0 {
			return fmt.Errorf("opening the settings asked %s to run %q", app, scripts(asked))
		}
		return nil
	})
}

// connectMail calls the settings' connect step for an account of kind, as
// the account form does when the user clicks "Connect to Mail" (or
// "Connect to Outlook"): nothing typed. What it returns is
// kept as the JSON the interface receives.
func (w *accountsWorld) connectMail(id, kind string) {
	w.remember()
	w.connected = nil
	ctx, cancel := context.WithTimeout(context.Background(), signInTimeout)
	defer cancel()
	out, err := settingsCall(w.service, "ConnectAccount", ctx, email.ID, id, kind, json.RawMessage(`{}`))
	w.err = err
	if err != nil {
		return
	}
	if len(out) != 1 {
		w.err = fmt.Errorf("ConnectAccount returned %d values besides its error, expected the connection view", len(out))
		return
	}
	raw, err := json.Marshal(out[0])
	if err != nil {
		w.err = fmt.Errorf("the connection view is not JSON: %w", err)
		return
	}
	w.connected = raw
}

func (w *accountsWorld) mailIdentities() (connectView, error) {
	if w.err != nil {
		return connectView{}, fmt.Errorf("the connection was refused: %s", described(w.err))
	}
	if w.connected == nil {
		return connectView{}, errors.New("the user did not connect to Mail")
	}
	var v connectView
	if err := json.Unmarshal(w.connected, &v); err != nil {
		return connectView{}, fmt.Errorf("the connection view %s: %w", w.connected, err)
	}
	return v, nil
}

// saveMail saves the account form as the picker fills it with the Mail
// account picked: the fields of that identity, nothing typed.
func (w *accountsWorld) saveMail(id, kind, address string) error {
	v, err := w.mailIdentities()
	if err != nil {
		return err
	}
	for _, ident := range v.Identities {
		if ident.Address != address {
			continue
		}
		cfg, err := json.Marshal(ident.Config)
		if err != nil {
			return fmt.Errorf("the identity of %s: %w", address, err)
		}
		w.remember()
		_, w.err = settingsCall(w.service, "AddAccount", context.Background(), email.ID, id, kind, json.RawMessage(cfg))
		return nil
	}
	return fmt.Errorf("the connection offers no Mail account %q to pick: %s", address, w.connected)
}

func (w *accountsWorld) expectMailIdentities(table *godog.Table) error {
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	v, err := w.mailIdentities()
	if err != nil {
		return err
	}
	if len(v.Identities) != len(rows) {
		return fmt.Errorf("the connection offers %d Mail account(s), expected %d: %s", len(v.Identities), len(rows), w.connected)
	}
	var errs []error
	for i, r := range rows {
		ident := v.Identities[i]
		row := fmt.Sprintf("Mail account %d", i+1)
		if keys := slices.Sorted(maps.Keys(ident.Config)); !slices.Equal(keys, []string{"address", "appAccount"}) {
			errs = append(errs, fmt.Errorf("%s fills the fields %q, expected only address and appAccount", row, keys))
		}
		errs = append(errs,
			sameValue(row+" address", ident.Address, r["address"]),
			sameValue(row+" address field", fmt.Sprint(ident.Config["address"]), r["address"]),
			sameValue(row+" appAccount field", fmt.Sprint(ident.Config["appAccount"]), cmp.Or(r["id"], r["store id"])),
		)
	}
	return errors.Join(errs...)
}

func (w *accountsWorld) expectMailAccount(id, kind, appAccount, address string) error {
	accounts, err := w.savedAccounts()
	if err != nil {
		return err
	}
	a, ok := accounts[id]
	if !ok {
		return fmt.Errorf("config.yaml has no account %q", id)
	}
	var cfg map[string]any
	if err := json.Unmarshal(a.Config, &cfg); err != nil {
		return fmt.Errorf("account %q: %w", id, err)
	}
	if keys := slices.Sorted(maps.Keys(cfg)); !slices.Equal(keys, []string{"address", "appAccount"}) {
		return fmt.Errorf("config.yaml gives the account %q the fields %q, expected only address and appAccount", id, keys)
	}
	return errors.Join(
		sameValue("kind", a.Kind, kind),
		sameValue("appAccount", fmt.Sprint(cfg["appAccount"]), appAccount),
		sameValue("address", fmt.Sprint(cfg["address"]), address),
	)
}

// mailKindView is an account kind of the email module page, as the
// settings screen reads it; Available is nil when the page does not say.
type mailKindView struct {
	Available *bool `json:"available"`
}

type mailAccountView struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// emailPage is the email module page the user opened last.
func (w *accountsWorld) emailPage() (map[string]mailKindView, []mailAccountView, error) {
	if w.mailApp.modules == nil {
		return nil, nil, errors.New("the user did not open the settings of the email module")
	}
	var pages []struct {
		ID           string                  `json:"id"`
		AccountKinds map[string]mailKindView `json:"accountKinds"`
		Accounts     []mailAccountView       `json:"accounts"`
	}
	if err := json.Unmarshal(w.mailApp.modules, &pages); err != nil {
		return nil, nil, fmt.Errorf("the module pages %s: %w", w.mailApp.modules, err)
	}
	for _, p := range pages {
		if p.ID == email.ID {
			return p.AccountKinds, p.Accounts, nil
		}
	}
	return nil, nil, errors.New("the settings list no email module")
}
