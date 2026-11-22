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
	"github.com/easycraft/kleia/internal/modules/email/imap"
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
	// Built-in modules: their tools are registered when the module resolves
	// enabled at startup; their accounts are reread on every call.
	modules := []module.Module{email.Module{}}
	mail := mailDeps(config.Current, secrets)
	if enabled(modules, config.Current(), email.ID) {
		if err := register(core, tools, email.Tools(mail)); err != nil {
			return err
		}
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
		}, catalogue(modules)),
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

// catalogue lists the built-in modules for the settings.
type catalogue []module.Module

func (c catalogue) Manifests() []module.Manifest {
	out := make([]module.Manifest, 0, len(c))
	for _, m := range c {
		out = append(out, m.Manifest())
	}
	return out
}

// enabled tells whether the module id resolves enabled.
func enabled(modules []module.Module, settings ports.Settings, id string) bool {
	for _, st := range module.Resolve(modules, settings) {
		if st.ID == id {
			if st.Problem != "" {
				log.Printf("%s", st.Problem)
			}
			return st.Enabled
		}
	}
	return false
}

// register wraps the handlers by the security core and registers them.
func register(core *command.Core, tools *registry.Registry, handlers []command.Handler) error {
	for _, h := range handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			return fmt.Errorf("tool %s: %w", h.Spec().Name, err)
		}
		if err := tools.Register(cmd); err != nil {
			return fmt.Errorf("tools: %w", err)
		}
	}
	return nil
}

// mailDeps are the email module's openers, by account kind: the IMAP
// adapter reads, the SMTP adapter sends.
func mailDeps(settings func() ports.Settings, secrets ports.Secrets) email.Deps {
	return email.Deps{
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
	}
}
