package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/email"
	imapadapter "github.com/easycraft/kleia/internal/modules/email/imap"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of the email read tools (E10-2): email.list, email.search and
// email.read, called by the agent loop.
//
// The agent runs with a scripted model and the real security core (policy
// with the email defaults, Command, registry). The tools read their accounts
// from in-memory settings (modules.email.accounts, ADR 0019) and open each
// account with the real IMAP adapter, against one fake IMAP server over
// loopback TLS that holds one user per account. Passwords come from an
// in-memory secret store, under module/email/accounts/<account>/password.

// emailAccountKind is the kind of the generic IMAP/SMTP account.
const emailAccountKind = "imap_smtp"

// toolAccount is an account the scenario configured.
type toolAccount struct {
	id       string
	username string
	user     *imapmemserver.User // nil: the account's server is unreachable
	port     int
	unseen   uint32
	address  string       // the sender address; the username when the scenario names none
	smtpPort int          // the SMTP server; a closed port when the scenario sends nothing
	sent     sentCopyArgs // the Sent folder settings (E10-11)
}

// plannedCall is a tool call the model makes, one per turn. read, when set,
// is the subject of the message to read, by the id the latest listing gave;
// replyTo, the subject of the message the call replies to, whose id the
// model puts in inReplyTo (E10-10).
type plannedCall struct {
	tool    string
	args    string
	read    string
	replyTo string
}

type emailToolsWorld struct {
	server *emailWorld // the fake IMAP server, shared by the accounts
	smtp   *smtpServer // the fake SMTP server, shared by the accounts (E10-3)
	clock  time.Time   // what the email sender's clock reads
	// toolTimeout is the core's time limit of a call; agentToolTimeout when
	// zero (E10-11).
	toolTimeout time.Duration
	enabled     bool
	accounts    []*toolAccount
	secrets     fakeSecrets
	rules       []ports.PermissionRule
	tainted     bool // the conversation already holds external content

	plan      []plannedCall
	model     *emailModel
	approver  *commandtest.Approver
	decision  ports.Decision // what the user answers to every approval
	unchanged bool           // the user sends back the proposed arguments as edited ones (E10-5)
	atAsk     []int          // messages the SMTP server held at each approval
	journal   *commandtest.Journal
	reply     replyState // what happens around a reply (E10-10)
	conv      ports.Conversation
	finished  []agent.ToolCallFinished
	sendErr   error

	google func() *googleFake // Google, faked on loopback (E10-7)
	gmail  gmailTools         // the Gmail accounts (E10-7)

	microsoft func() *microsoftFake // Microsoft, faked on loopback (E10-8)
	outlook   outlookTools          // the Outlook accounts (E10-8)

	mail    func() *appleMailFake // Apple Mail, behind the fake automation bridge (E10-9)
	mailApp []mailAppAccount      // the Apple Mail accounts (E10-9)

	panel *emailPanelWorld // the email panel's side of the world (E10-4)

	files *mailFiles // the allowed folder the attachments come from (E46-1)

	// The permissions around email.send (E46-4): the dedicated grants of
	// the user's defaults, in their policy; grants, where the core saves
	// what the user grants from a dialog, unset unless a scenario answers
	// "always"; requests registers the core tool permissions.request.
	contaminatedGrants []ports.Grant
	grants             *commandtest.Grants
	requests           bool
}

func initEmailTools(sc *godog.ScenarioContext, google func() *googleFake, microsoft func() *microsoftFake, mail func() *appleMailFake) {
	var w *emailToolsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &emailToolsWorld{
			secrets:  fakeSecrets{},
			decision: ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce},
			journal:  &commandtest.Journal{Log: &commandtest.Log{}},
			google:   google,
			gmail:    gmailTools{keychain: &accountKeychain{values: map[ports.SecretRef]string{}}},

			microsoft: microsoft,
			outlook:   outlookTools{keychain: &accountKeychain{values: map[ports.SecretRef]string{}}},

			mail: mail,
		}
		w.approver = &commandtest.Approver{Log: &commandtest.Log{}, Decide: w.decide}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		return ctx, errors.Join(w.server.close(), w.smtp.close(), w.files.close())
	})
	initEmailSend(sc, func() *emailToolsWorld { return w })
	initEmailPanel(sc, func() *emailToolsWorld { return w })
	initEmailDraft(sc, func() *emailToolsWorld { return w })
	initEmailSent(sc, func() *emailToolsWorld { return w })
	initEmailReply(sc, func() *emailToolsWorld { return w })
	initGmail(sc, func() *emailToolsWorld { return w }, google)
	initOutlook(sc, func() *emailToolsWorld { return w }, microsoft)
	initMailApp(sc, func() *emailToolsWorld { return w }, mail)
	initEmailSendAttachments(sc, func() *emailToolsWorld { return w })
	initEmailSendAttachmentsApps(sc, func() *emailToolsWorld { return w })
	initEmailSendAttachmentsReview(sc, func() *emailToolsWorld { return w })
	initEmailSendAttachmentsContaminated(sc, func() *emailToolsWorld { return w })

	// Settings and accounts.
	step(sc, `^the email module is enabled$`, func() { w.enabled = true })
	step(sc, `^the email account "([^"]+)" for "([^"]+)" holds the messages:$`, func(id, username string, table *godog.Table) error {
		acc, err := w.addAccount(id, username)
		if err != nil {
			return err
		}
		return acc.appendTable(table)
	})
	step(sc, `^the email account "([^"]+)" for "([^"]+)" whose server is unreachable$`, func(id, username string) error {
		return w.addUnreachable(id, username)
	})
	step(sc, `^no email account is configured$`, func() error {
		if len(w.accounts) != 0 {
			return fmt.Errorf("%d email account(s) already configured", len(w.accounts))
		}
		return nil
	})
	step(sc, `^the user's permission rules set "([^"]+)" to "([^"]+)"$`, func(pattern, level string) {
		w.rules = append(w.rules, ports.PermissionRule{Pattern: pattern, Level: ports.PermissionLevel(level)})
	})
	step(sc, `^the conversation already holds external content$`, func() { w.tainted = true })

	// What the model does.
	step(sc, `^the model calls "(email\.[a-z]+)" with (\{.*\})$`, func(tool, args string) error {
		if !json.Valid([]byte(args)) {
			return fmt.Errorf("invalid JSON arguments %s", args)
		}
		w.plan = append(w.plan, plannedCall{tool: tool, args: args})
		return nil
	})
	step(sc, `^the model calls, one after the other:$`, func(table *godog.Table) error {
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		for _, r := range rows {
			call, err := parsePlannedCall(r["tool"], r["arguments"])
			if err != nil {
				return err
			}
			w.plan = append(w.plan, call)
		}
		return nil
	})

	// The action.
	// Shared with the web search scenarios: a scenario that set the web
	// search world up asks through it.
	step(sc, `^the user asks Kleia "([^"]+)"$`, func(ctx context.Context, text string) error {
		if searchModule != nil {
			return searchModule.send(ctx, text)
		}
		return w.send(ctx, text)
	})

	// Outcomes of a call.
	step(sc, `^the call to "(email\.[^"]+)" succeeds$`, func(tool string) error {
		return w.expectStatus(tool, command.StatusSuccess)
	})
	step(sc, `^the calls to "([^"]+)", "([^"]+)" and "([^"]+)" succeed$`, func(a, b, c string) error {
		return errors.Join(
			w.expectStatus(a, command.StatusSuccess),
			w.expectStatus(b, command.StatusSuccess),
			w.expectStatus(c, command.StatusSuccess),
		)
	})
	step(sc, `^the call to "([^"]+)" is refused as invalid, naming the accounts "([^"]+)" and "([^"]+)"$`, func(tool, a, b string) error {
		if err := w.expectStatus(tool, command.StatusInvalidArgs); err != nil {
			return err
		}
		content, err := w.result(tool)
		if err != nil {
			return err
		}
		for _, id := range []string{a, b} {
			if !strings.Contains(content, id) {
				return fmt.Errorf("the refusal does not name the account %q: %q", id, content)
			}
		}
		return nil
	})
	step(sc, `^the call to "([^"]+)" fails because no email account is configured$`, func(tool string) error {
		if err := w.expectStatus(tool, command.StatusFailed); err != nil {
			return err
		}
		content, err := w.result(tool)
		if err != nil {
			return err
		}
		if !strings.Contains(content, email.ErrNoAccount.Error()) {
			return fmt.Errorf("the model is told %q, expected it to say %q", content, email.ErrNoAccount.Error())
		}
		return nil
	})

	// What the model sees.
	step(sc, `^the model sees the messages, in order:$`, func(table *godog.Table) error {
		listed, err := w.latestListing()
		if err != nil {
			return err
		}
		return expectListed(listed.Messages, table)
	})
	step(sc, `^the model sees no account error$`, func() error {
		listed, err := w.latestListing()
		if err != nil {
			return err
		}
		if len(listed.Errors) != 0 {
			return fmt.Errorf("account errors %+v", listed.Errors)
		}
		return nil
	})
	step(sc, `^the model sees the account "([^"]+)" failing with "([^"]+)"$`, func(id, text string) error {
		listed, err := w.latestListing()
		if err != nil {
			return err
		}
		for _, e := range listed.Errors {
			if e.Account == id {
				return sameValue("error of "+id, e.Error, text)
			}
		}
		return fmt.Errorf("no error for the account %q in %+v", id, listed.Errors)
	})
	step(sc, `^the id the model was given for "([^"]+)" starts with "([^"]+)"$`, func(subject, prefix string) error {
		id, err := w.model.listedID(subject)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(id, prefix) || len(id) == len(prefix) {
			return fmt.Errorf("id %q, expected %q followed by the message id", id, prefix)
		}
		return nil
	})
	step(sc, `^the model reads a message from "([^"]+)" with the subject "([^"]+)" and the text "([^"]+)"$`, func(from, subject, text string) error {
		content, err := w.result("email.read")
		if err != nil {
			return err
		}
		var msg readMessage
		if err := json.Unmarshal([]byte(content), &msg); err != nil {
			return fmt.Errorf("the model received %q, not a message: %w", content, err)
		}
		return errors.Join(
			sameValue("from", renderFrom(msg.From), from),
			sameValue("subject", msg.Subject, subject),
			sameValue("text", strings.TrimSpace(msg.Text), text),
		)
	})
	step(sc, `^the conversation is contaminated by the content of "([^"]+)"$`, func(tool string) error {
		if !w.conv.Contaminated {
			return errors.New("the conversation is not contaminated")
		}
		return w.expectExternal(tool)
	})

	// Approvals.
	step(sc, `^no approval was asked$`, func() error {
		if reqs := w.approver.Requests(); len(reqs) != 0 {
			return fmt.Errorf("%d approval(s) asked, the first for %q", len(reqs), reqs[0].Tool)
		}
		return nil
	})
	step(sc, `^an approval was asked for "([^"]+)" only$`, func(tool string) error {
		var asked []string
		for _, r := range w.approver.Requests() {
			asked = append(asked, r.Tool)
		}
		if !slices.Equal(asked, []string{tool}) {
			return fmt.Errorf("approvals asked for %q, expected only %q", asked, tool)
		}
		return nil
	})

	// The server.
	step(sc, `^the message "([^"]+)" of the account "([^"]+)" is still unread on the server$`, func(subject, id string) error {
		return w.expectUnseen(subject, id)
	})
}

var (
	readArgRe  = regexp.MustCompile(`^the message "([^"]+)"$`)
	replyArgRe = regexp.MustCompile(`^a reply to "([^"]+)" with (\{.*\})$`)
)

func parsePlannedCall(tool, args string) (plannedCall, error) {
	if m := readArgRe.FindStringSubmatch(args); m != nil {
		return plannedCall{tool: tool, read: m[1]}, nil
	}
	if m := replyArgRe.FindStringSubmatch(args); m != nil {
		if !json.Valid([]byte(m[2])) {
			return plannedCall{}, fmt.Errorf("%s: invalid JSON arguments %s", tool, m[2])
		}
		return plannedCall{tool: tool, args: m[2], replyTo: m[1]}, nil
	}
	if !json.Valid([]byte(args)) {
		return plannedCall{}, fmt.Errorf("%s: arguments %q are neither JSON nor `the message \"…\"`", tool, args)
	}
	return plannedCall{tool: tool, args: args}, nil
}

// Accounts.

// ensureServer starts the fake IMAP server shared by the accounts: implicit
// TLS, with a certificate the adapter is told to trust.
func (w *emailToolsWorld) ensureServer() error {
	if w.server != nil {
		return nil
	}
	w.server = &emailWorld{mem: imapmemserver.New(), secrets: fakeSecrets{}}
	return w.server.start(implicitTLS)
}

func (w *emailToolsWorld) addAccount(id, username string) (*toolAccount, error) {
	if err := w.ensureServer(); err != nil {
		return nil, err
	}
	user := imapmemserver.NewUser(username, emailPassword)
	if err := user.Create(emailInbox, nil); err != nil {
		return nil, fmt.Errorf("inbox of %s: %w", id, err)
	}
	w.server.mem.AddUser(user)
	acc := &toolAccount{id: id, username: username, user: user, port: w.server.account.Port}
	w.accounts = append(w.accounts, acc)
	w.secrets[accountPassword(id)] = emailPassword
	return acc, nil
}

// addUnreachable configures an account whose server refuses connections: a
// loopback port that was free a moment ago.
func (w *emailToolsWorld) addUnreachable(id, username string) error {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("listener address %v", ln.Addr())
	}
	if err := ln.Close(); err != nil {
		return fmt.Errorf("close: %w", err)
	}
	w.accounts = append(w.accounts, &toolAccount{id: id, username: username, port: addr.Port})
	w.secrets[accountPassword(id)] = emailPassword
	return nil
}

func accountPassword(id string) ports.SecretRef {
	return ports.SecretRef("module/email/accounts/" + id + "/password")
}

func (a *toolAccount) appendTable(table *godog.Table) error {
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	for _, r := range rows {
		date, err := time.Parse(time.RFC3339, r["date"])
		if err != nil {
			return fmt.Errorf("date %q: %w", r["date"], err)
		}
		seen := r["seen"] == "yes"
		if !seen {
			a.unseen++
		}
		raw := rawMessage(r["from"], r["subject"], date, "Hello Alice.", false)
		if err := appendTo(a.user, raw, seen, date); err != nil {
			return err
		}
	}
	return nil
}

// settings is what the user configured, as config.yaml would hold it.
func (w *emailToolsWorld) settings() ports.Settings {
	accounts := make(map[string]ports.AccountConfig, len(w.accounts))
	for _, a := range w.accounts {
		address, smtpPort := a.address, a.smtpPort
		if address == "" {
			address = a.username
		}
		if smtpPort == 0 {
			smtpPort = unusedSMTPPort
		}
		imapCfg := map[string]any{"host": "127.0.0.1", "port": a.port, "security": "tls"}
		smtpCfg := map[string]any{"host": "127.0.0.1", "port": smtpPort, "security": "tls"}
		if a.sent.sentMailbox != nil {
			imapCfg["sentMailbox"] = *a.sent.sentMailbox
		}
		if a.sent.savesSentCopy != nil {
			smtpCfg["savesSentCopy"] = *a.sent.savesSentCopy
		}
		cfg, _ := json.Marshal(map[string]any{
			"username": a.username,
			"address":  address,
			"imap":     imapCfg,
			"smtp":     smtpCfg,
		})
		accounts[a.id] = ports.AccountConfig{Kind: emailAccountKind, Config: cfg}
	}
	w.gmailSettings(accounts)
	w.outlookSettings(accounts)
	w.mailAppSettings(accounts)
	return ports.Settings{
		Modules: map[string]ports.ModuleConfig{
			"email": {Enabled: w.enabled, Config: json.RawMessage(`{}`), Accounts: accounts},
		},
		Permissions:    slices.Clone(w.rules),
		AllowedFolders: w.files.allowed(),
	}
}

// open is the opener of the imap_smtp kind: the real IMAP adapter, trusting
// the fake server's certificate.
func (w *emailToolsWorld) open(acc email.Account) (email.Mailbox, error) {
	tc, err := testCertificate()
	if err != nil {
		return nil, err
	}
	mb, err := imapadapter.New(acc, w.secrets, imapadapter.WithRootCAs(tc.cert.Leaf))
	if err != nil {
		return nil, fmt.Errorf("new IMAP mailbox: %w", err)
	}
	return mb, nil
}

// Agent.

// send assembles what cmd/assistant assembles — the module resolved from the
// settings, its tools wrapped by the core with the email defaults, the
// registry — and runs one exchange of the agent.
func (w *emailToolsWorld) send(ctx context.Context, text string) error {
	settings := w.settings()
	if err := expectModuleEnabled(settings); err != nil {
		return err
	}
	defaults := slices.Clone(email.DefaultRules)
	if w.requests {
		// Its built-in default (corePolicy): the dialog is its content.
		defaults = append(defaults, ports.PermissionRule{Pattern: command.PermissionRequestName, Level: ports.LevelAuto})
	}
	p, err := policy.WithDefaults(settings.Permissions, defaults...)
	if err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	p = p.WithGrants(w.contaminatedGrants)
	timeout := agentToolTimeout
	if w.toolTimeout > 0 {
		timeout = w.toolTimeout
	}
	coreDeps := command.Deps{Policy: p, Approver: w.approver, Journal: w.journal, Timeout: timeout}
	if w.grants != nil {
		coreDeps.Permissions, coreDeps.Grants = w.grants.Perms, w.grants
	}
	core, err := command.NewCore(coreDeps)
	if err != nil {
		return fmt.Errorf("core: %w", err)
	}
	tools := registry.New()
	deps, err := w.withGmailAccounts(w.withSentFolder(email.Deps{
		Settings:   w.settings,
		Open:       map[string]func(email.Account) (email.Mailbox, error){emailAccountKind: w.open},
		OpenSender: map[string]func(email.Account) (email.Sender, error){emailAccountKind: w.openSender},
	}))
	if err != nil {
		return err
	}
	if deps, err = w.withOutlookAccounts(deps); err != nil {
		return err
	}
	if deps, err = w.withMailAppAccounts(deps); err != nil {
		return err
	}
	deps = withDownloadDetector(withAttachmentGuard(deps, w.filesDeps()), w.filesDeps())
	handlers := email.Tools(deps)
	for _, h := range handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			return fmt.Errorf("tool %s: %w", h.Spec().Name, err)
		}
		if err := tools.Register(cmd); err != nil {
			return fmt.Errorf("registry: %w", err)
		}
	}
	if w.requests {
		cmd, err := core.Wrap(core.PermissionRequest(tools.Lookup))
		if err != nil {
			return fmt.Errorf("permissions.request: %w", err)
		}
		if err := tools.Register(cmd); err != nil {
			return fmt.Errorf("registry: %w", err)
		}
	}
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if f, ok := e.(agent.ToolCallFinished); ok {
			w.finished = append(w.finished, f)
		}
	})
	w.model = &emailModel{LLM: llmtest.New(), plan: w.plan, beforeReply: w.reply.beforeReply}
	a, err := agent.New(w.model, tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	w.conv = ports.Conversation{ID: "mail", Contaminated: w.tainted}
	w.sendErr = a.Send(ctx, &w.conv, text)
	return nil
}

// expectModuleEnabled checks that the settings enable the email module and
// that every configured account is valid for its kind.
func expectModuleEnabled(settings ports.Settings) error {
	for _, st := range module.Resolve([]module.Module{email.Module{}}, settings) {
		if st.ID != "email" {
			continue
		}
		if !st.Enabled {
			return fmt.Errorf("the email module is disabled: %s", st.Problem)
		}
		for _, acc := range st.Accounts {
			if acc.Error != nil {
				return fmt.Errorf("the email account %q is invalid: %w", acc.ID, acc.Error)
			}
		}
		return nil
	}
	return errors.New("no email module in the catalogue")
}

// emailModel is the scripted model: one planned tool call per turn, then a
// final answer. A read takes the id of its message from the latest listing
// the model received, as a real model would.
type emailModel struct {
	*llmtest.LLM
	plan    []plannedCall
	turn    int
	listing listResult // latest email.list or email.search result received
	err     error
	// beforeReply runs just before a reply call, once its original's id
	// is known (E10-10).
	beforeReply []func() error
}

func (m *emailModel) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	m.observe(req)
	if m.turn >= len(m.plan) {
		m.Push(llmtest.Text("Done."))
		return m.LLM.Complete(ctx, req) //nolint:wrapcheck // the fake's own error
	}
	planned := m.plan[m.turn]
	m.turn++
	args := planned.args
	if planned.read != "" {
		id, err := m.listedID(planned.read)
		if err != nil {
			// Nothing to read: the model gives up, the checks report why.
			m.err = err
			m.turn = len(m.plan)
			m.Push(llmtest.Text("I found nothing to read."))
			return m.LLM.Complete(ctx, req) //nolint:wrapcheck // the fake's own error
		}
		raw, _ := json.Marshal(map[string]string{"id": id})
		args = string(raw)
	}
	if planned.replyTo != "" {
		var err error
		if args, err = m.replyArgs(planned); err != nil {
			// Nothing to reply to: the model gives up, the checks report why.
			m.err = err
			m.turn = len(m.plan)
			m.Push(llmtest.Text("I found nothing to reply to."))
			return m.LLM.Complete(ctx, req) //nolint:wrapcheck // the fake's own error
		}
	}
	m.Push(llmtest.Calls("", llmtest.Call(fmt.Sprintf("call-%d", m.turn), planned.tool, args)))
	return m.LLM.Complete(ctx, req) //nolint:wrapcheck // the fake's own error
}

// observe keeps the latest listing among the tool results of the request.
func (m *emailModel) observe(req ports.Request) {
	names := map[string]string{}
	for _, msg := range req.Messages {
		for _, p := range msg.Parts {
			switch p := p.(type) {
			case ports.ToolCallPart:
				names[p.ID] = p.Name
			case ports.ToolResultPart:
				if n := names[p.CallID]; (n == "email.list" || n == "email.search") && !p.IsError {
					var l listResult
					if json.Unmarshal([]byte(p.Content), &l) == nil {
						m.listing = l
					}
				}
			}
		}
	}
}

// replyArgs are the planned arguments with inReplyTo, the id the latest
// listing gave for the original; what the scenario planned before the reply
// runs once that id is known.
func (m *emailModel) replyArgs(planned plannedCall) (string, error) {
	id, err := m.listedID(planned.replyTo)
	if err != nil {
		return "", err
	}
	for _, f := range m.beforeReply {
		if err := f(); err != nil {
			return "", err
		}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(planned.args), &fields); err != nil {
		return "", fmt.Errorf("reply arguments %s: %w", planned.args, err)
	}
	fields["inReplyTo"], _ = json.Marshal(id) // a string always marshals
	raw, err := json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf("reply arguments: %w", err)
	}
	return string(raw), nil
}

func (m *emailModel) listedID(subject string) (string, error) {
	for _, msg := range m.listing.Messages {
		if msg.Subject == subject {
			return msg.ID, nil
		}
	}
	return "", fmt.Errorf("the model was shown no %q to read: %+v", subject, m.listing.Messages)
}

// What the tools return, as JSON.

type listedMessage struct {
	ID             string          `json:"id"`
	Account        string          `json:"account"`
	From           json.RawMessage `json:"from"`
	Subject        string          `json:"subject"`
	Date           string          `json:"date"`
	Seen           bool            `json:"seen"`
	HasAttachments bool            `json:"hasAttachments"`
}

type listResult struct {
	Messages []listedMessage `json:"messages"`
	Errors   []struct {
		Account string `json:"account"`
		Error   string `json:"error"`
	} `json:"errors"`
}

type readMessage struct {
	ID        string          `json:"id"`
	From      json.RawMessage `json:"from"`
	Subject   string          `json:"subject"`
	Date      string          `json:"date"`
	Text      string          `json:"text"`
	Truncated bool            `json:"truncated"`
}

// renderFrom shows a sender as "Name <address>", whether the tool gives it
// as a string or as an object with a name and an email.
func renderFrom(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var a struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if json.Unmarshal(raw, &a) == nil {
		return formatAddress(email.Address{Name: a.Name, Email: a.Email})
	}
	return string(raw)
}

// Checks.

func (w *emailToolsWorld) exchanged() error {
	if w.model == nil {
		return errors.New("the user asked nothing")
	}
	if w.model.err != nil {
		return w.model.err
	}
	if w.sendErr != nil {
		return fmt.Errorf("the exchange failed: %w", w.sendErr)
	}
	return nil
}

func (w *emailToolsWorld) expectStatus(tool string, want command.Status) error {
	if err := w.exchanged(); err != nil {
		return err
	}
	for _, f := range w.finished {
		if f.Name == tool {
			if f.Status != want {
				return fmt.Errorf("%s ended %q (%s), expected %q", tool, f.Status, f.Result, want)
			}
			return nil
		}
	}
	return fmt.Errorf("%s was not called", tool)
}

// result is what the model received from the last call of the tool.
func (w *emailToolsWorld) result(tool string) (string, error) {
	if err := w.exchanged(); err != nil {
		return "", err
	}
	part, _, err := w.lastResult(tool)
	if err != nil {
		return "", err
	}
	return part.Content, nil
}

func (w *emailToolsWorld) lastResult(tool string) (ports.ToolResultPart, ports.Message, error) {
	names := map[string]string{}
	var found ports.ToolResultPart
	var in ports.Message
	ok := false
	for _, msg := range w.conv.Messages {
		for _, p := range msg.Parts {
			switch p := p.(type) {
			case ports.ToolCallPart:
				names[p.ID] = p.Name
			case ports.ToolResultPart:
				if names[p.CallID] == tool {
					found, in, ok = p, msg, true
				}
			}
		}
	}
	if !ok {
		return ports.ToolResultPart{}, ports.Message{}, fmt.Errorf("no result of %s in the conversation", tool)
	}
	return found, in, nil
}

func (w *emailToolsWorld) latestListing() (listResult, error) {
	if err := w.exchanged(); err != nil {
		return listResult{}, err
	}
	var content, tool string
	for _, name := range []string{"email.list", "email.search"} {
		if part, _, err := w.lastResult(name); err == nil {
			content, tool = part.Content, name
		}
	}
	if tool == "" {
		return listResult{}, errors.New("the model received no listing")
	}
	var l listResult
	if err := json.Unmarshal([]byte(content), &l); err != nil {
		return listResult{}, fmt.Errorf("%s returned %q, not a listing: %w", tool, content, err)
	}
	return l, nil
}

func expectListed(got []listedMessage, table *godog.Table) error {
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	if len(got) != len(rows) {
		return fmt.Errorf("%d messages shown, expected %d: %+v", len(got), len(rows), got)
	}
	for i, r := range rows {
		m := got[i]
		row := fmt.Sprintf("row %d", i+1)
		if m.ID == "" {
			return fmt.Errorf("%s: message without id", row)
		}
		date, err := time.Parse(time.RFC3339, m.Date)
		if err != nil {
			return fmt.Errorf("%s: date %q: %w", row, m.Date, err)
		}
		if err := errors.Join(
			sameValue(row+" account", m.Account, r["account"]),
			sameValue(row+" from", renderFrom(m.From), r["from"]),
			sameValue(row+" subject", m.Subject, r["subject"]),
			sameDate(date, r["date"]),
			sameValue(row+" seen", yesNo(m.Seen), r["seen"]),
		); err != nil {
			return err
		}
	}
	return nil
}

// expectExternal checks that the tool's result entered the history as
// external, untrusted content.
func (w *emailToolsWorld) expectExternal(tool string) error {
	part, msg, err := w.lastResult(tool)
	if err != nil {
		return err
	}
	if !part.Untrusted || msg.Origin != ports.OriginExternal {
		return fmt.Errorf("the result of %s is of origin %q, untrusted %v: expected external and untrusted", tool, msg.Origin, part.Untrusted)
	}
	return nil
}

// expectUnseen checks, on the server itself, that nothing was marked read.
func (w *emailToolsWorld) expectUnseen(subject, id string) error {
	for _, a := range w.accounts {
		if a.id != id || a.user == nil {
			continue
		}
		st, err := a.user.Status(emailInbox, &imap.StatusOptions{NumUnseen: true})
		if err != nil {
			return fmt.Errorf("server status: %w", err)
		}
		if st.NumUnseen == nil {
			return errors.New("the server did not report its unread count")
		}
		if *st.NumUnseen != a.unseen {
			return fmt.Errorf("%q was marked read: %d unread on the server, expected %d", subject, *st.NumUnseen, a.unseen)
		}
		return nil
	}
	return fmt.Errorf("no reachable account %q", id)
}
