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
	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/adapters/docextract"
	"github.com/easycraft/kleia/internal/adapters/imageconv"
	"github.com/easycraft/kleia/internal/adapters/keyring"
	"github.com/easycraft/kleia/internal/adapters/mcpclient"
	"github.com/easycraft/kleia/internal/adapters/notesfs"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/modules/notes"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/modules/todo"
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

	// Attachments (E17): the bytes in a content-addressed store, held from
	// their registration to the save of their message (ADR 0014). At
	// startup, the blobs no message references are swept; at quit, those
	// registered and never sent are deleted.
	blobs := attachmentfs.New(dirs.Attachments)
	// The copies of the attachments the user opens (E17-7): those a crashed
	// session left are swept, one goes with its blob, all at quit.
	copies := wails.NewAttachmentCopies("")
	if err := copies.Sweep(); err != nil {
		log.Printf("attachment copies sweep: %v", err)
	}
	// The text of the PDFs (E17-10): anydoc compiled to WASI, run under
	// wazero; compiled in the background now, from its cache after the
	// first start.
	extractor := docextract.New(docextract.Options{CacheDir: dirs.CompiledWasm})
	defer func() { _ = extractor.Close(context.WithoutCancel(ctx)) }()
	go func() {
		if err := extractor.Warm(ctx); err != nil {
			log.Printf("document extractor: %v", err)
		}
	}()
	attachments := attachment.NewKeeper(store, blobs, func() ports.AttachmentLimits { return config.Current().Attachments },
		attachment.WithOnDelete(copies.Forget), attachment.WithImageConverter(imageconv.New()),
		attachment.WithTextExtractor(extractor))
	if err := attachments.Sweep(ctx, time.Now(), attachment.SweepGrace); err != nil {
		log.Printf("attachments sweep: %v", err)
	}

	desktop, err := wails.NewDesktop(kleia.Frontend, wails.DesktopOptions{
		// The WebView reads attachment bytes only through this handler, by id.
		Attachments: wails.AttachmentHandler(blobs),
		OnShutdown: func() {
			if err := attachments.Discard(context.WithoutCancel(ctx)); err != nil {
				log.Printf("attachments: %v", err)
			}
			if err := copies.Remove(); err != nil {
				log.Printf("attachment copies: %v", err)
			}
		},
	})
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
	// Files module (E8): always registered, no settings page yet. The guard
	// reads the allowed folders of the current settings on each call.
	filesDeps := filesDeps(config.Current, dirs)
	if err := registerFiles(core, tools, filesDeps); err != nil {
		return fmt.Errorf("files: %w", err)
	}
	// Tasks module (E8): a Markdown file in the data folder, readable and
	// editable by hand. Its tools and the tasks view share one store; every
	// change refreshes the views.
	tasks := todo.NewStore(todo.Deps{
		Path:    filepath.Join(dirs.Data, todo.FileName),
		Changed: func() { desktop.Emit(wails.TasksChangedEvent) },
	})
	if err := registerTools(core, tools, tasks.Handlers()); err != nil {
		return fmt.Errorf("tasks: %w", err)
	}
	// Notes module (E8-6): Kleia's own Markdown notes, one file per note in
	// the data folder. The tools only know the NoteStore port; they and the
	// notes view (E8-7) share one store, and every write of either refreshes
	// the views.
	noteStore := notesfs.New(notesfs.Deps{Dir: filepath.Join(dirs.Data, notesfs.FolderName)})
	notesChanged := func() { desktop.Emit(wails.NotesChangedEvent) }
	if err := registerTools(core, tools, notes.Handlers(notes.Deps{Store: noteStore, Changed: notesChanged})); err != nil {
		return fmt.Errorf("notes: %w", err)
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
	// MCP servers (E8-8): their tools join the registry as "<server>.<tool>",
	// through the same security core; each server is supervised on its own.
	mcpServers := mcpclient.New(mcpclient.Deps{
		Core: core, Registry: tools, Secrets: secrets,
		Changed: func() { desktop.Emit(wails.MCPChangedEvent) },
	})
	mcpServers.Start(ctx, config.Current().MCPServers)
	defer mcpServers.Stop()

	models := catalog.New(config.Current, secrets)
	sessions, err := session.New(session.Deps{
		Store:  store,
		Models: models,
		Usage:  tracker,
		Tools:  tools,
		Sink:   desktop.AgentSink(),
		System: systemPrompt,
		// The attachments of a message, resolved for the model by the agent.
		Attachments: attachments,
		Blobs:       blobs,
		// The summaries of the texts over the text budget (E17-9), held
		// with their attachment, and the budget of the settings.
		Summaries: attachments,
		Limits:    func() ports.AttachmentLimits { return config.Current().Attachments },
		Extractor: extractor,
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
		Chat: wails.NewChatService(sessions, store, attachments, dirs.Protected(), config.Current,
			wails.WithFilePicker(desktop.FilePicker(), desktop.EmitData), wails.WithFileDrops(desktop.FileDrops(), desktop.EmitData),
			wails.WithBlobs(blobs), wails.WithTextExtractor(extractor),
			wails.WithOpener(desktop.FileOpener(), copies), wails.WithSaveDialog(desktop.SaveDialog())),
		Models: wails.NewModelService(sessions, models, tracker, config.Current),
		Costs:  wails.NewCostService(tracker, store, config.Current),
		// The preview of a file the user clicks: same folder rules as the
		// module, outside the agent loop.
		Files: wails.NewFilesService(filesDeps),
		// The tasks view: direct actions of the user on the task file.
		Tasks: wails.NewTasksService(tasks),
		// The notes view: direct actions of the user on the notes folder.
		Notes: wails.NewNotesService(noteStore, notesChanged),
		// The MCP servers section: a change starts or stops the server at once.
		MCP:           wails.NewMCPService(config, secrets, mcpServers),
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

// filesDeps are the dependencies of the files module, shared by its tools and
// the preview of the interface. A file under the user's Downloads folder, or
// carrying the system's download marker, is external content.
func filesDeps(settings func() ports.Settings, dirs appdirs.Dirs) files.Deps {
	var downloads []string
	if home, err := os.UserHomeDir(); err == nil {
		downloads = append(downloads, filepath.Join(home, "Downloads"))
	}
	return files.Deps{
		Settings:   settings,
		Protected:  dirs.Protected(),
		Downloaded: files.DownloadDetector(downloads...),
	}
}

// registerFiles wraps the tools of the files module.
func registerFiles(core *command.Core, tools *registry.Registry, deps files.Deps) error {
	return registerTools(core, tools, files.Handlers(deps))
}

// registerTools wraps the tools of a module and registers them.
func registerTools(core *command.Core, tools *registry.Registry, handlers []command.Handler) error {
	cmds := make([]*command.Command, 0, len(handlers))
	for _, h := range handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			return fmt.Errorf("%s: %w", h.Spec().Name, err)
		}
		cmds = append(cmds, cmd)
	}
	if err := tools.Register(cmds...); err != nil {
		return fmt.Errorf("tools: %w", err)
	}
	return nil
}

// corePolicy is the user's policy plus the defaults of the core tools, unless
// a rule of the user says otherwise: asking the user a question (ask_user)
// needs no validation of its own, nor do saving and searching a memory (in a
// tainted conversation, a memory save still asks, ADR 0005); in the allowed
// folders, reading, creating and moving run on their own while deleting asks
// the user (files.Defaults); every task and note tool runs on its own
// (todo.Defaults, notes.Defaults).
func corePolicy(rules []ports.PermissionRule) (*policy.Policy, error) {
	defaults := append([]ports.PermissionRule{
		{Pattern: askuser.Name, Level: ports.LevelAuto},
		{Pattern: memory.SaveName, Level: ports.LevelAuto},
		{Pattern: memory.SearchName, Level: ports.LevelAuto},
	}, files.Defaults()...)
	defaults = append(defaults, todo.Defaults()...)
	defaults = append(defaults, notes.Defaults()...)
	p, err := policy.WithDefaults(rules, defaults...)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	return p, nil
}
