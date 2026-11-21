// Command assistant est la racine de composition : elle assemble les ports,
// les adaptateurs et les modules. C'est le seul package autorisé à le faire.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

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
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/modules/websearch"
	"github.com/easycraft/kleia/internal/modules/websearch/tavily"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// systemPrompt frames the assistant. Tools come with their own descriptions.
const systemPrompt = "You are Kleia, an executive assistant running on the user's computer. " +
	"Answer in the user's language, concisely, in Markdown. Use the available tools to act; " +
	"the user validates sensitive actions."

// webSearchTimeout bounds a request to the web search provider.
const webSearchTimeout = 30 * time.Second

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
	tools := registry.New()
	// Core tools, always registered.
	questions := wails.NewQuestionService(desktop.Emit)
	askUser, err := core.Wrap(askuser.New(questions))
	if err != nil {
		return fmt.Errorf("ask_user: %w", err)
	}
	if err := tools.Register(askUser); err != nil {
		return fmt.Errorf("tools: %w", err)
	}

	secrets := keyring.New()
	// Built-in modules: their tools are wrapped once, and registered while
	// the user's settings enable the module.
	modules, err := builtinModules(core, tools, secrets, store)
	if err != nil {
		return err
	}
	if err := modules.Apply(config.Current()); err != nil {
		return fmt.Errorf("modules: %w", err)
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
		Approvals:     approvals,
		Notifications: center,
		Questions:     questions,
		// The memory list is a user action, not a tool call: direct to the
		// store, not journaled, available while the module is disabled.
		Memory: wails.NewMemoryService(store),
		// The web search history is a user action too, read from the saved
		// conversations; it says whether the module is on, by the single
		// resolution rule of the modules.
		WebSearch: wails.NewWebSearchService(store, func() bool {
			return module.Resolve([]module.Module{manifestOf{websearch.Manifest()}}, config.Current())[0].Enabled
		}),
		// The settings are the only way to change the permissions and the
		// modules; a change applies to the security core and the registry at
		// once, from the next message.
		Settings: wails.NewSettingsService(config, secrets, func(s ports.Settings) {
			if p, err := corePolicy(s.Permissions); err == nil {
				core.SetPolicy(p)
			}
			if err := modules.Apply(s); err != nil {
				log.Printf("modules: %v", err)
			}
		}, modules),
	})
	if err := desktop.Run(); err != nil {
		return fmt.Errorf("run: %w", err)
	}
	return nil
}

// manifestOf is a module known by its manifest alone.
type manifestOf struct{ m module.Manifest }

func (x manifestOf) Manifest() module.Manifest { return x.m }

// builtinModules wraps the tools of the built-in modules with the security
// core, in a catalog that registers them in tools.
func builtinModules(core *command.Core, tools *registry.Registry, secrets ports.Secrets, memories ports.MemoryStore) (*builtin.Catalog, error) {
	provider, err := tavily.New(secrets, tavily.Config{
		APIKey:     module.SecretRef(websearch.ID, websearch.APIKeyPointer),
		HTTPClient: &http.Client{Timeout: webSearchTimeout},
	})
	if err != nil {
		return nil, fmt.Errorf("web search: %w", err)
	}
	search, err := core.Wrap(websearch.New(provider))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", websearch.Name, err)
	}
	var remember []*command.Command
	for _, h := range memory.New(memories, time.Now) {
		cmd, err := core.Wrap(h)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", h.Spec().Name, err)
		}
		remember = append(remember, cmd)
	}
	return builtin.New(tools,
		builtin.Module{Manifest: websearch.Manifest(), Commands: []*command.Command{search}},
		builtin.Module{Manifest: memory.Manifest(), Commands: remember},
	), nil
}

// corePolicy is the user's policy plus the defaults of the core tools:
// asking the user a question (ask_user), saving and searching a memory need
// no validation of their own, unless a rule of the user says otherwise. In
// a tainted conversation, a memory save still asks (ADR 0005).
func corePolicy(rules []ports.PermissionRule) (*policy.Policy, error) {
	p, err := policy.WithDefaults(rules,
		ports.PermissionRule{Pattern: askuser.Name, Level: ports.LevelAuto},
		ports.PermissionRule{Pattern: memory.SaveName, Level: ports.LevelAuto},
		ports.PermissionRule{Pattern: memory.SearchName, Level: ports.LevelAuto},
	)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	return p, nil
}
