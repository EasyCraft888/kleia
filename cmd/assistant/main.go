// Command assistant est la racine de composition : elle assemble les ports,
// les adaptateurs et les modules. C'est le seul package autorisé à le faire.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/easycraft/kleia"
	"github.com/easycraft/kleia/internal/adapters/keyring"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/gmail"
	"github.com/easycraft/kleia/internal/modules/email/imap"
	"github.com/easycraft/kleia/internal/modules/email/mailapp"
	"github.com/easycraft/kleia/internal/modules/email/oauth"
	"github.com/easycraft/kleia/internal/modules/email/outlook"
	"github.com/easycraft/kleia/internal/modules/email/smtp"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// systemPrompt frames the assistant. Tools come with their own descriptions.
const systemPrompt = "You are Kleia, an executive assistant running on the user's computer. " +
	"Answer in the user's language, concisely, in Markdown. Use the available tools to act; " +
	"the user validates sensitive actions."

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx := context.Background()
	dirs, err := appdirs.Default()
	if err != nil {
		return fmt.Errorf("directories: %w", err)
	}
	config := yamlconfig.New(dirs.ConfigFile())
	// An invalid file starts the application in safe mode: the settings show
	// the problems, nothing is fatal.
	var invalid *yamlconfig.InvalidError
	if _, err := config.Load(ctx); err != nil && !errors.As(err, &invalid) {
		return fmt.Errorf("settings: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(dirs.Database), 0o700); err != nil {
		return fmt.Errorf("data directory: %w", err)
	}
	store, err := sqlite.Open(ctx, dirs.Database)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer func() { _ = store.Close() }()

	desktop, err := wails.NewDesktop(kleia.Frontend)
	if err != nil {
		return fmt.Errorf("window: %w", err)
	}
	// Notification centre: codes and parameters only; the frontend writes the
	// native notifications in the user's language.
	var center *wails.NotificationCenter
	center = wails.NewNotificationCenter(desktop.EmitData, desktop.NativeNotifications(func(id string) { center.Opened(id) }), config.Current)

	tracker, err := cost.NewTracker(store, config.Current, cost.WithNotifier(center))
	if err != nil {
		return fmt.Errorf("costs: %w", err)
	}
	if err := os.MkdirAll(dirs.Journal, 0o700); err != nil {
		return fmt.Errorf("journal directory: %w", err)
	}
	journal, err := sqlite.OpenJournal(ctx, filepath.Join(dirs.Journal, "journal.db"), sqlite.JournalOptions{})
	if err != nil {
		return fmt.Errorf("journal: %w", err)
	}
	defer func() { _ = journal.Close() }()

	// Security core: every tool call goes through policy → Command → journal
	// (ADR 0005). Validations are relayed to the interface by the hub.
	approvals := wails.NewApprovalService(center)
	rules, err := corePolicy(config.Current().Permissions)
	if err != nil {
		rules = nil // invalid rules: everything asks for validation
	}
	core, err := command.NewCore(command.Deps{
		Policy:   rules,
		Approver: agent.NewHub(desktop.AgentSink()).Approver(approvals),
		Journal:  journal,
	})
	if err != nil {
		return fmt.Errorf("security core: %w", err)
	}
	secrets := keyring.New()
	tools := registry.New()
	// Core tools; the modules (E8) register theirs here the same way.
	questions := wails.NewQuestionService(desktop.Emit)
	askUser, err := core.Wrap(askuser.New(questions))
	if err != nil {
		return fmt.Errorf("ask_user: %w", err)
	}
	if err := tools.Register(askUser); err != nil {
		return fmt.Errorf("tools: %w", err)
	}
	// Built-in modules: their tools are registered while the module resolves
	// enabled, at startup and on every change of the settings; their
	// accounts are reread on every call.
	modules := []module.Module{email.Module{}}
	mail := mailDeps(config.Current, secrets, oauth.NewCache(), desktop.OpenURL)
	switches := &moduleTools{
		wrap: core.Wrap, tools: tools, modules: modules,
		handlers: map[string]func() []command.Handler{email.ID: func() []command.Handler { return email.Tools(mail) }},
	}
	if err := switches.sync(config.Current()); err != nil {
		return err
	}

	models := catalog.New(config.Current, secrets)
	sessions, err := session.New(session.Deps{
		Store:  store,
		Models: models,
		Usage:  tracker,
		Tools:  tools,
		Sink:   desktop.AgentSink(),
		System: systemPrompt,
		Changed: func(ports.ConversationID) {
			desktop.Emit(wails.ConversationsChangedEvent)
		},
	})
	if err != nil {
		return fmt.Errorf("sessions: %w", err)
	}

	desktop.Bind(wails.Services{
		Preferences:   wails.NewPreferencesService(config),
		Conversations: wails.NewConversationService(store, desktop.Emit),
		Chat:          wails.NewChatService(sessions, store, config.Current),
		Models:        wails.NewModelService(sessions, models, tracker, config.Current),
		Costs:         wails.NewCostService(tracker, store, config.Current),
		// The email panel reads through the module's use case, outside the
		// security core; with the module disabled it answers email.no_account.
		Email:         wails.NewEmailService(email.NewInbox(mail)),
		Approvals:     approvals,
		Notifications: center,
		// The settings are the only way to change the permissions; a change
		// applies to the security core at once.
		Questions: questions,
		Settings: wails.NewSettingsService(config, secrets, func(s ports.Settings) {
			if p, err := corePolicy(s.Permissions); err == nil {
				core.SetPolicy(p)
			}
			// A module switched off loses its tools on the next turn.
			if err := switches.sync(s); err != nil {
				log.Printf("modules: %v", err)
			}
		}, catalogue{
			modules:    modules,
			testers:    map[string]module.AccountTester{email.ID: email.NewAccountTester(mail)},
			connectors: map[string]module.AccountConnector{email.ID: email.NewAccountConnector(mail)},
			available:  map[string]func(string) bool{email.ID: email.KindAvailable(mail)},
		}),
	})
	if err := desktop.Run(); err != nil {
		return fmt.Errorf("run: %w", err)
	}
	return nil
}

// corePolicy is the user's policy plus the defaults of the core tools and
// of the modules: asking the user a question (ask_user) and reading mail
// need no validation of their own, unless a rule of the user says otherwise.
func corePolicy(rules []ports.PermissionRule) (*policy.Policy, error) {
	defaults := append([]ports.PermissionRule{{Pattern: askuser.Name, Level: ports.LevelAuto}}, email.DefaultRules...)
	p, err := policy.WithDefaults(rules, defaults...)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	return p, nil
}

// catalogue lists the built-in modules for the settings, with the
// connection test and the connect step of their accounts.
type catalogue struct {
	modules    []module.Module
	testers    map[string]module.AccountTester
	connectors map[string]module.AccountConnector
	available  map[string]func(kind string) bool
}

func (c catalogue) Manifests() []module.Manifest {
	out := make([]module.Manifest, 0, len(c.modules))
	for _, m := range c.modules {
		out = append(out, m.Manifest())
	}
	return out
}

func (c catalogue) Tester(moduleID string) module.AccountTester {
	return c.testers[moduleID]
}

func (c catalogue) Connector(moduleID string) module.AccountConnector {
	return c.connectors[moduleID]
}

// KindAvailable is whether a kind of the module can be used on this
// computer (ADR 0022); it never reaches an app.
func (c catalogue) KindAvailable(moduleID string) func(kind string) bool {
	return c.available[moduleID]
}

// moduleTools keeps the tools of the built-in modules registered while the
// module resolves enabled: registered once when it is switched on, removed
// when it is switched off.
type moduleTools struct {
	wrap     func(command.Handler) (*command.Command, error)
	tools    *registry.Registry
	modules  []module.Module
	handlers map[string]func() []command.Handler // by module id

	mu sync.Mutex
	on map[string]bool
}

// sync registers or unregisters each module's tools from the settings.
func (m *moduleTools) sync(settings ports.Settings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.on == nil {
		m.on = map[string]bool{}
	}
	for _, st := range module.Resolve(m.modules, settings) {
		handlers, ok := m.handlers[st.ID]
		switch {
		case !ok:
		case st.Enabled && !m.on[st.ID]:
			if err := register(m.wrap, m.tools, handlers()); err != nil {
				m.tools.UnregisterPrefix(st.ID)
				return err
			}
			m.on[st.ID] = true
		case !st.Enabled && m.on[st.ID]:
			m.tools.UnregisterPrefix(st.ID)
			m.on[st.ID] = false
		}
		if !st.Enabled && st.Problem != "" {
			log.Printf("%s", st.Problem)
		}
	}
	return nil
}

// register wraps the handlers by the security core and registers them.
func register(wrap func(command.Handler) (*command.Command, error), tools *registry.Registry, handlers []command.Handler) error {
	cmds := make([]*command.Command, 0, len(handlers))
	for _, h := range handlers {
		cmd, err := wrap(h)
		if err != nil {
			return fmt.Errorf("tool %s: %w", h.Spec().Name, err)
		}
		cmds = append(cmds, cmd)
	}
	if err := tools.Register(cmds...); err != nil {
		return fmt.Errorf("tools: %w", err)
	}
	return nil
}

// mailDeps are the email module's openers, by account kind: the IMAP
// adapter reads, the SMTP adapter sends; the Gmail and the Outlook adapters
// do both, their access tokens in the cache, their refresh token in the
// keychain, signed in in the browser open opens (ADR 0020).
func mailDeps(settings func() ports.Settings, secrets *keyring.Store, tokens *oauth.Cache, open func(string) error) email.Deps {
	d := email.Deps{
		Settings: settings,
		Open: map[string]func(email.Account) (email.Mailbox, error){
			email.KindIMAPSMTP: func(acc email.Account) (email.Mailbox, error) {
				mb, err := imap.New(acc, secrets)
				if err != nil {
					return nil, fmt.Errorf("imap: %w", err)
				}
				return mb, nil
			},
		},
		OpenSender: map[string]func(email.Account) (email.Sender, error){
			email.KindIMAPSMTP: func(acc email.Account) (email.Sender, error) {
				s, err := smtp.New(acc, secrets)
				if err != nil {
					return nil, fmt.Errorf("smtp: %w", err)
				}
				return s, nil
			},
		},
		Check: map[string]email.CheckFunc{email.KindIMAPSMTP: checkIMAPSMTP},
		OpenSentFolder: map[string]func(email.Account, string) (email.SentFolder, error){
			email.KindIMAPSMTP: func(acc email.Account, fallback string) (email.SentFolder, error) {
				f, err := imap.NewSentFolder(acc, secrets, fallback)
				if err != nil {
					return nil, fmt.Errorf("imap: %w", err)
				}
				return f, nil
			},
		},
		Connect: map[string]email.ConnectFunc{},
	}
	google := oauth.Google()
	d.Open[email.KindGmail] = func(acc email.Account) (email.Mailbox, error) {
		src, err := tokens.Source(google, acc, secrets)
		if err != nil {
			return nil, fmt.Errorf("gmail: %w", err)
		}
		return gmail.New(acc, src) //nolint:wrapcheck // the port's errors
	}
	d.OpenSender[email.KindGmail] = func(acc email.Account) (email.Sender, error) {
		src, err := tokens.Source(google, acc, secrets)
		if err != nil {
			return nil, fmt.Errorf("gmail: %w", err)
		}
		return gmail.NewSender(acc, src) //nolint:wrapcheck // the port's errors
	}
	d.Check[email.KindGmail] = func(ctx context.Context, side string, acc email.Account, typed ports.Secrets) error {
		return checkGmail(ctx, side, acc, tokens, oauth.ReadOnly(typed))
	}
	d.Connect[email.KindGmail] = gmail.Connect(google, open)
	d.Open[email.KindOutlook] = func(acc email.Account) (email.Mailbox, error) {
		src, err := outlookTokens(acc, tokens, secrets)
		if err != nil {
			return nil, err
		}
		return outlook.New(acc, src) //nolint:wrapcheck // the port's errors
	}
	d.OpenSender[email.KindOutlook] = func(acc email.Account) (email.Sender, error) {
		src, err := outlookTokens(acc, tokens, secrets)
		if err != nil {
			return nil, err
		}
		return outlook.NewSender(acc, src) //nolint:wrapcheck // the port's errors
	}
	d.Check[email.KindOutlook] = func(ctx context.Context, side string, acc email.Account, typed ports.Secrets) error {
		return checkOutlook(ctx, side, acc, tokens, oauth.ReadOnly(typed))
	}
	d.Connect[email.KindOutlook] = outlook.Connect(oauth.Microsoft, open)
	withMailApps(&d, map[string]mailapp.Bridge{
		email.KindAppleMail:      mailapp.OSAScript{},
		email.KindOutlookClassic: mailapp.PowerShell{},
	}, mailapp.Detect)
	return d
}

// withMailApps adds the kinds of the mail apps installed on the machine,
// each reached through its bridge (ADR 0022): Apple Mail through
// osascript, classic Outlook through PowerShell. A kind is available where
// detect finds its app; detecting never asks the app anything.
func withMailApps(d *email.Deps, bridges map[string]mailapp.Bridge, detect func() map[string]bool) {
	if d.Available == nil {
		d.Available = map[string]func() bool{}
	}
	for kind, bridge := range bridges {
		withMailApp(d, kind, bridge, detect)
	}
}

// withMailApp adds one kind of mail app, reached through bridge.
func withMailApp(d *email.Deps, kind string, bridge mailapp.Bridge, detect func() map[string]bool) {
	d.Open[kind] = func(acc email.Account) (email.Mailbox, error) {
		return mailapp.New(acc, bridge, kind) //nolint:wrapcheck // the port's errors
	}
	d.OpenSender[kind] = func(acc email.Account) (email.Sender, error) {
		return mailapp.NewSender(acc, bridge, kind) //nolint:wrapcheck // the port's errors
	}
	d.Check[kind] = func(ctx context.Context, side string, acc email.Account, _ ports.Secrets) error {
		if side == module.SideRead {
			mb, err := mailapp.New(acc, bridge, kind)
			if err != nil {
				return fmt.Errorf("mailapp: %w", err)
			}
			return mb.Check(ctx) //nolint:wrapcheck // the port's errors
		}
		s, err := mailapp.NewSender(acc, bridge, kind)
		if err != nil {
			return fmt.Errorf("mailapp: %w", err)
		}
		return s.Check(ctx) //nolint:wrapcheck // the port's errors
	}
	d.Connect[kind] = mailapp.Connect(bridge, kind)
	d.Available[kind] = func() bool { return detect()[kind] }
}

// outlookTokens is the token source of an outlook account, on the
// Microsoft identity platform of its tenant.
func outlookTokens(acc email.Account, tokens *oauth.Cache, store oauth.Store) (*oauth.Source, error) {
	if acc.OAuth == nil {
		return nil, fmt.Errorf("outlook: %w: not an OAuth account", email.ErrInvalidAccount)
	}
	src, err := tokens.Source(oauth.Microsoft(acc.OAuth.Tenant), acc, store)
	if err != nil {
		return nil, fmt.Errorf("outlook: %w", err)
	}
	return src, nil
}

// checkOutlook is the connection test of an outlook account: its inbox on
// the reading side, the sending permission on the sending side. A refresh
// token replaced during the test is not written back.
func checkOutlook(ctx context.Context, side string, acc email.Account, tokens *oauth.Cache, store oauth.Store) error {
	src, err := outlookTokens(acc, tokens, store)
	if err != nil {
		return err
	}
	if side == module.SideRead {
		mb, err := outlook.New(acc, src)
		if err != nil {
			return fmt.Errorf("outlook: %w", err)
		}
		return mb.Check(ctx) //nolint:wrapcheck // the port's errors, wrapped by the adapter
	}
	s, err := outlook.NewSender(acc, src)
	if err != nil {
		return fmt.Errorf("outlook: %w", err)
	}
	return s.Check(ctx) //nolint:wrapcheck // the port's errors, wrapped by the adapter
}

// checkGmail is the connection test of a gmail account: its profile on the
// reading side, the sending scope on the sending side. A refresh token
// replaced during the test is not written back.
func checkGmail(ctx context.Context, side string, acc email.Account, tokens *oauth.Cache, store oauth.Store) error {
	src, err := tokens.Source(oauth.Google(), acc, store)
	if err != nil {
		return fmt.Errorf("gmail: %w", err)
	}
	if side == module.SideRead {
		mb, err := gmail.New(acc, src)
		if err != nil {
			return fmt.Errorf("gmail: %w", err)
		}
		return mb.Check(ctx) //nolint:wrapcheck // the port's errors, wrapped by the adapter
	}
	s, err := gmail.NewSender(acc, src)
	if err != nil {
		return fmt.Errorf("gmail: %w", err)
	}
	return s.Check(ctx) //nolint:wrapcheck // the port's errors, wrapped by the adapter
}

// checkIMAPSMTP is the connection test of an imap_smtp account: the IMAP
// adapter on the reading side, the SMTP adapter on the sending side, on the
// secrets the settings give.
func checkIMAPSMTP(ctx context.Context, side string, acc email.Account, secrets ports.Secrets) error {
	if side == module.SideRead {
		mb, err := imap.New(acc, secrets)
		if err != nil {
			return fmt.Errorf("imap: %w", err)
		}
		return mb.Check(ctx) //nolint:wrapcheck // the port's errors, wrapped by the adapter
	}
	s, err := smtp.New(acc, secrets)
	if err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	return s.Check(ctx) //nolint:wrapcheck // the port's errors, wrapped by the adapter
}
