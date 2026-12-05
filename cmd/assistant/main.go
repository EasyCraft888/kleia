// Command assistant is the composition root: it assembles the ports,
// the adapters and the modules. It is the only package allowed to do so.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia"
	"github.com/easycraft/kleia/internal/adapters/agentfiles"
	"github.com/easycraft/kleia/internal/adapters/applog"
	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/adapters/imageconv"
	"github.com/easycraft/kleia/internal/adapters/keyring"
	"github.com/easycraft/kleia/internal/adapters/mcpcatalog"
	"github.com/easycraft/kleia/internal/adapters/mcpclient"
	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/notesfs"
	"github.com/easycraft/kleia/internal/adapters/procsup"
	"github.com/easycraft/kleia/internal/adapters/skillfs"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	artifactorigin "github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/explain"
	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/coderun"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/gmail"
	"github.com/easycraft/kleia/internal/modules/email/imap"
	"github.com/easycraft/kleia/internal/modules/email/mailapp"
	"github.com/easycraft/kleia/internal/modules/email/outlook"
	"github.com/easycraft/kleia/internal/modules/email/smtp"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/modules/help"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/modules/notes"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/modules/scratchpad"
	"github.com/easycraft/kleia/internal/modules/skills"
	"github.com/easycraft/kleia/internal/modules/subagent"
	"github.com/easycraft/kleia/internal/modules/todo"
	"github.com/easycraft/kleia/internal/modules/websearch"
	"github.com/easycraft/kleia/internal/modules/websearch/brave"
	"github.com/easycraft/kleia/internal/modules/websearch/tavily"
	"github.com/easycraft/kleia/internal/modules/websearch/webpage"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// systemPrompt frames the assistant. Tools come with their own descriptions.
const systemPrompt = "You are Kleia, an executive assistant running on the user's computer. " +
	"Answer in the user's language, concisely, in Markdown. Use the available tools to act; " +
	"the user validates sensitive actions. When the user asks how Kleia works or how to do something in it, " +
	"look it up in the user guide with the help tools before answering, and name the page you used."

// webSearchTimeout bounds a request to the web search provider, or a page
// read.
const webSearchTimeout = 30 * time.Second

func main() {
	// Kleia's executable doubles as the supervisor of the programs it runs
	// (whisper-cli): it never returns in that mode.
	procsup.RunSupervisorIfAsked()
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// tellRetiredSettings drops the settings an older version wrote and this
// one no longer reads (ADR 0086), and tells the user once which ones.
func tellRetiredSettings(ctx context.Context, config *yamlconfig.Store, notifier ports.Notifier) {
	retired, err := config.DropRetired()
	if err != nil {
		slog.Warn("retired settings not removed", "error", err)
		return
	}
	if len(retired) == 0 {
		return
	}
	_ = notifier.Notify(ctx, ports.Notification{
		Source: "config",
		Code:   ports.NotifyConfigRetired,
		Params: map[string]string{"keys": strings.Join(retired, ", ")},
	})
}

// tellReservedServers tells the user which MCP servers of the file took
// the id of a built-in module (ADR 0099, K-13): they are kept as written,
// secrets included, but never started, and the settings show why on each
// of them. The notice is given at each launch, until they are renamed.
func tellReservedServers(ctx context.Context, settings ports.Settings, notifier ports.Notifier) {
	ids := ports.ReservedServers(settings.MCPServers)
	if len(ids) == 0 {
		return
	}
	_ = notifier.Notify(ctx, ports.Notification{
		Source: "config",
		Code:   ports.NotifyConfigReservedServers,
		Params: map[string]string{"ids": strings.Join(ids, ", ")},
	})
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

	// One incognito instance for the logs, the security core and the Wails
	// service. Every slog record, the Wails ones included, goes through the
	// logs switch (ADR 0036).
	incog := incognito.New(config.Current)
	applog.Install(os.Stderr, incog)

	if err := os.MkdirAll(filepath.Dir(dirs.Database), 0o700); err != nil {
		return fmt.Errorf("data directory: %w", err)
	}
	store, err := sqlite.Open(ctx, dirs.Database)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer func() { _ = store.Close() }()

	// Attachments (E17): the bytes in a content-addressed store, held from
	// their registration to the save of their message (ADR 0030). At
	// startup, the blobs no message references are swept; at quit, those
	// registered and never sent are deleted.
	blobs := attachmentfs.New(dirs.Attachments)
	// The copies of the attachments the user opens (E17-7): those a crashed
	// session left are swept, one goes with its blob, all at quit.
	copies := wails.NewAttachmentCopies("")
	if err := copies.Sweep(); err != nil {
		log.Printf("attachment copies sweep: %v", err)
	}
	// The private copies of the files a mail app attached (ADR 0085): the
	// send folders older than an hour are swept.
	if err := mailapp.Sweep(dirs.Outgoing, time.Now()); err != nil {
		log.Printf("outgoing attachments sweep: %v", err)
	}
	secrets := keyring.New()
	models := catalog.New(config.Current, secrets)
	// Every reader of documents asks the gate of document analysis, built
	// from the settings and rebuilt on every change. Kleia embeds no reader
	// (E38-18) and the Kleia toolkit's module is the only one (ADR 0086):
	// it reads the types it supports once the user chose it, at the toolkit
	// endpoint of the settings, remote, and gated by the user's consent,
	// only off loopback and not trusted; until then a type is
	// document_analysis.not_configured.
	// The Kleia toolkit is reached through its gateway, over gRPC (ADR
	// 0084): one client, its connection following the toolkit's address.
	// Its semantic index is this installation's (<data>/installation-id):
	// without an id, the toolkit's index fails with
	// knowledge.store_unreachable.
	installation, err := toolkitgrpc.InstallationID(dirs.Installation)
	if err != nil {
		slog.Warn("installation id unavailable", "code", string(errcode.KnowledgeStoreUnreachable))
	}
	toolkit := toolkitgrpc.New(toolkitgrpc.Options{Secrets: secrets, Installation: installation})
	defer func() { _ = toolkit.Close() }()
	documents, err := newDocumentAnalysis(config.Current(), documentToolkit(toolkit))
	if err != nil {
		return err
	}
	var attachments *attachment.Keeper // built once the history router exists

	// The cards of the artifacts (ADR 0088): their viewer is served by the
	// asset handler, so the service exists before the window; it opens and
	// shows files through the desktop, once there.
	// A page's requests run as artifact.fetch through the security core,
	// built later (pageFetch); what the user allows them beyond an opening
	// is a rule of their settings, saved through the settings service
	// (pageRules, F7-12).
	shell := &desktopShell{}
	pages := &pageFetch{}
	rulesOfPages := &pageRules{config: config}
	artifacts := wails.NewArtifactService(wails.ArtifactDeps{
		Settings: config.Current, SettingsStore: rulesOfPages, Policy: pages.Policy, Protected: dirs.Protected(), Opener: shell, Files: shell,
		Records: store, Fetch: pages,
	})
	// The images and PDFs the side panel shows (E26-7): served by the asset
	// handler too, through the files tools' guard at each request.
	fileViews := wails.NewFileViews(files.Deps{Settings: config.Current, Protected: dirs.Protected()}.Guard)

	desktop, err := wails.NewDesktop(kleia.Frontend, wails.DesktopOptions{
		Logger: slog.Default(),
		// The WebView reads attachment bytes only through this handler, by id.
		Attachments: wails.AttachmentHandler(blobs),
		// The viewer reads a page only by its token, under its policy.
		Artifacts: wails.ArtifactViewHandler(artifacts),
		// The side panel reads an image or a PDF only by its token.
		FileViews: wails.FileViewHandler(fileViews),
		OnShutdown: func() {
			if attachments != nil {
				if err := attachments.Discard(context.WithoutCancel(ctx)); err != nil {
					log.Printf("attachments: %v", err)
				}
			}
			if err := copies.Remove(); err != nil {
				log.Printf("attachment copies: %v", err)
			}
		},
	})
	if err != nil {
		return fmt.Errorf("window: %w", err)
	}
	shell.desktop = desktop
	// Notification centre: codes and parameters only; the frontend writes the
	// native notifications in the user's language.
	var center *wails.NotificationCenter
	center = wails.NewNotificationCenter(desktop.EmitData, desktop.NativeNotifications(func(id string) { center.Opened(id) }), config.Current)
	tellRetiredSettings(ctx, config, center)
	tellReservedServers(ctx, config.Current(), center)

	// The incognito conversation predicate comes from the history router
	// built below; the tracker reads it lazily.
	var convs *history.History
	tracker, err := cost.NewTracker(store, config.Current, cost.WithNotifier(center), cost.WithIncognito(incog),
		cost.WithIncognitoConversation(func(id ports.ConversationID) bool { return convs != nil && convs.IsIncognito(id) }))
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
	rules, err := corePolicy(config.Current().Permissions, config.Current().Contamination, config.Current().ContaminatedGrants)
	if err != nil {
		rules = nil // invalid rules: everything asks for validation
	}
	// Conversations go through the history switch: incognito ones stay in
	// memory (ADR 0036). Everything that reads conversations uses it.
	inMemory := memstore.New()
	// "Yes, always, even in contaminated conversations" saved to the user's
	// defaults goes to config.yaml and applies at once (ADR 0079).
	defaultGrantsSaver := &defaultGrants{}
	convs, err = history.New(history.Deps{
		Persisted: store,
		Memory:    inMemory,
		Mode:      incog,
		OnCurrent: func(id ports.ConversationID) { desktop.EmitData(wails.CurrentConversationEvent, string(id)) },
		// A new conversation gets a copy of the rules the user wrote
		// (ADR 0069), saved with it: kleia.db, or memory when incognito.
		// It chooses no search scope: the default one applies (E26-8).
		Defaults: func() ports.ConversationSettings {
			return ports.ConversationSettings{Permissions: ports.ClonePermissions(config.Current().Permissions)}
		},
		PersistedSettings: store,
		MemorySettings:    inMemory,
		SaveDefaultGrant:  defaultGrantsSaver.save,
	})
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	// Kleia's notes, one Markdown file per note in the data folder: a source
	// of the semantic search, and the store of the notes module below.
	notesFiles := notesfs.New(notesfs.Deps{Dir: filepath.Join(dirs.Data, notesfs.FolderName)})
	// The email module's openers, by account kind: its tools and the
	// semantic search's feed read the mail through them.
	// One token cache for every module signed in with OAuth (ADR 0080).
	tokens := oauth.NewCache()
	mail := mailDeps(config.Current, secrets, tokens, desktop.OpenURL, dirs.Outgoing)
	// The calendar module's factories, its accounts its own (ADR 0080).
	cal := calendarDeps(config.Current, secrets, tokens, desktop.OpenURL)
	cal = withCalDAVAndICS(cal, config.Current, secrets, dirs.Protected())
	// The contacts module's factories, its accounts its own (ADR 0081).
	people := contactsDeps(config.Current, secrets, tokens, desktop.OpenURL)
	people = withCardDAVAndVCF(people, config.Current, secrets, dirs.Protected())
	// One feed of the mail, for the indexer and for the folders the
	// settings offer.
	mailFeed := email.NewFeed(mail)
	// The contacts, for the contact sources and the email rules naming a
	// contact or a group (ADR 0081).
	peopleDir := contacts.NewDirectory(people)
	// Semantic search (E16): the indexer runs in the background until Kleia
	// stops; a change of the settings asks for a pass at once.
	// The past conversations and the memory are sources too (ADR 0066), the
	// mail of the email sources (ADR 0068) and the contacts (ADR 0081).
	semantic, err := newKnowledge(ctx, dirs, config.Current, secrets, toolkit, notesFiles, convs, store, documents, desktop.EmitData,
		knowledge.NewContactRules(contactResolver{dir: peopleDir}), mailFeed, contacts.NewFeed(people))
	if err != nil {
		return err
	}
	knowledgeCtx, stopKnowledge := context.WithCancel(ctx)
	defer func() {
		stopKnowledge() // the pass in flight stops before the index closes
		semantic.Close()
	}()
	semantic.indexer.Start(knowledgeCtx)
	// Kleia's memory as the memory module and the memory list write to it:
	// every save and deletion keeps the knowledge index in step.
	memories := semantic.memories(store)

	// The attachments keeper deletes the conversations: through Kleia, a
	// deleted conversation leaves the knowledge index at once.
	attachments = attachment.NewKeeper(semantic.conversations(convs), blobs, func() ports.AttachmentLimits { return config.Current().Attachments },
		attachment.WithOnDelete(copies.Forget), attachment.WithImageConverter(imageconv.New()),
		attachment.WithTextExtractor(documents))
	if err := attachments.Sweep(ctx, time.Now(), attachment.SweepGrace); err != nil {
		log.Printf("attachments sweep: %v", err)
	}
	preferences := wails.NewPreferencesService(config)
	// The light model of the micro-features (ADR 0098): the user's choice,
	// otherwise the toolkit's when it advertises one in Toolkit.Info, asked
	// in the background at start and after the toolkit's address is saved.
	// The micro-features reach it through lightModel alone; the toolkit's
	// light model is the gateway's LightModel.Complete (F15-3).
	lightOffer := lightmodel.NewOffer(func(ctx context.Context, settings ports.ToolkitSettings) ([]ports.Capability, error) {
		info, err := toolkit.Info(ctx, settings)
		return info.Capabilities, err //nolint:wrapcheck // the offer reads the code only
	})
	go lightOffer.Refresh(ctx, config.Current().Toolkit)
	lightModel := lightmodel.New(lightmodel.Deps{
		Settings: config.Current, Offer: lightOffer, Models: models, Usage: tracker, Toolkit: toolkit.LightModel,
	})
	// The light model summarizes the command of a confirmation while the
	// user reads it (ADR 0070, ADR 0098), under its command_summaries switch.
	explainer := explain.New(lightModel, preferences.ShownLanguage)
	core, err := command.NewCore(command.Deps{
		Incognito: incog,
		Policy:    rules,
		// Each conversation's own rules, which can only restrict the user's
		// (ADR 0069): the core reads them itself, on each call.
		Permissions: convs.Permissions(),
		// What the user grants a conversation from a permission request is
		// saved with its settings (ADR 0079).
		Grants: convs.Grants(),
		// An incognito conversation's grants stay in its memory store: it
		// never saves one to the user's defaults (ADR 0036, ADR 0079).
		IsIncognito: convs.IsIncognito,
		Approver:    agent.NewHub(desktop.AgentSink()).Explaining(explainer).Approver(approvals),
		Journal:     journal,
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
	// The model asks for a permission; only the user grants it (ADR 0079).
	// It finds the tool asked for among those registered at the call.
	permissionRequest, err := core.Wrap(core.PermissionRequest(tools.Lookup))
	if err != nil {
		return fmt.Errorf("permissions.request: %w", err)
	}
	if err := tools.Register(askUser, permissionRequest); err != nil {
		return fmt.Errorf("tools: %w", err)
	}
	// Files module (E8): always registered, no settings page yet. The guard
	// reads the allowed folders of the current settings on each call.
	filesDeps := filesDeps(config.Current, dirs, documents)
	// Reading back an artifact of a contaminated conversation, or one
	// changed outside Kleia, contaminates the reader (ADR 0088): the files
	// tools and the files the user attaches ask the records of kleia.db.
	origins := artifactorigin.NewOrigins(store)
	filesDeps.Origins = origins
	// email.send reads its attachments through the files tools' guard: the
	// same allowed folders and protected zones (ADR 0085).
	mail.Guard = func(context.Context) (*fsguard.Guard, error) { return filesDeps.Guard() }
	// It marks the attachments that came from the Internet as the files
	// tools detect them, for the approval view (ADR 0085).
	mail.Downloaded = filesDeps.Downloaded
	// The files code runs produce, held in memory for their conversation
	// until a write tool writes one (ADR 0087); gone when the conversation
	// is deleted, or when Kleia quits; past their budget, the oldest go.
	staged := memstore.NewStagedFiles(memstore.StagedBudget)
	filesDeps.Staged = staged
	// Python for the model (ADR 0087): each run goes to the engine of the
	// frontend, a fresh interpreter in an isolated frame. Its inputs are
	// read as files.read reads them.
	codeRuns, codeEngine := wails.NewCodeRuns(desktop.Emit)
	runCode, err := core.Wrap(coderun.New(codeEngine).WithFiles(filesDeps, staged))
	if err != nil {
		return fmt.Errorf("code.run: %w", err)
	}
	if err := tools.Register(runCode); err != nil {
		return fmt.Errorf("tools: %w", err)
	}
	if err := registerFiles(core, tools, filesDeps); err != nil {
		return fmt.Errorf("files: %w", err)
	}
	// Exporting a conversation writes its file with files.create (F1-9).
	exportWriter, ok := tools.Lookup(files.CreateName)
	if !ok {
		return fmt.Errorf("%s: not registered", files.CreateName)
	}
	// Artifacts (ADR 0088): the pages the assistant makes, in the artifacts
	// folder or another allowed one, with their records in kleia.db; none
	// in incognito. A change tells the interface which file it rewrote.
	if err := registerTools(core, tools, artifact.Handlers(artifact.Deps{
		Settings: config.Current, Protected: dirs.Protected(), Store: store, Incognito: incog,
		Changed: func(path string) { desktop.EmitData(wails.ArtifactChangedEvent, path) },
		Staged:  staged,
	})); err != nil {
		return fmt.Errorf("artifacts: %w", err)
	}
	// A page's brokered request (ADR 0088): wrapped by the core, journaled,
	// but never registered, so never offered to the model; the viewer's
	// service calls it. Its client connects only to public addresses.
	if pages.command, err = core.Wrap(artifact.NewFetch(artifact.FetchDeps{})); err != nil {
		return fmt.Errorf("%s: %w", artifact.FetchName, err)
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
	// the views. Every write through Kleia keeps the knowledge index in step.
	noteStore := semantic.notes(notesFiles)
	notesChanged := func() { desktop.Emit(wails.NotesChangedEvent) }
	if err := registerTools(core, tools, notes.Handlers(notes.Deps{Store: noteStore, Changed: notesChanged})); err != nil {
		return fmt.Errorf("notes: %w", err)
	}
	// Scratchpad module (ADR 0052): the model's working document of each
	// conversation, kept with it (in memory for an incognito one).
	scratchpads := convs.Scratchpads(store, inMemory)
	if err := registerTools(core, tools, scratchpad.Handlers(scratchpad.Deps{Store: scratchpads})); err != nil {
		return fmt.Errorf("scratchpad: %w", err)
	}
	// Help module (ADR 0006): the user guide embedded in the binary, read by
	// the assistant to explain Kleia. Trusted content, read on its own.
	guide, err := help.Load(kleia.UserGuide)
	if err != nil {
		return fmt.Errorf("help: %w", err)
	}
	helpDeps := help.Deps{Guide: guide, Language: func() string { return config.Current().Language }}
	if err := registerTools(core, tools, help.Handlers(helpDeps)); err != nil {
		return fmt.Errorf("help: %w", err)
	}

	// Skills (E18, ADR 0017): folders of instructions in the data folder. The
	// session lists the enabled ones in the system prompt at each message;
	// skills.load reads one, through the security core.
	skillStore := skillfs.New(skillfs.Deps{
		Dir:     filepath.Join(dirs.Data, skillfs.FolderName),
		Changed: func() { desktop.Emit(wails.SkillsChangedEvent) },
	})
	if err := registerTools(core, tools, []command.Handler{skills.New(skillStore)}); err != nil {
		return fmt.Errorf("skills: %w", err)
	}

	// Built-in modules: their tools are wrapped once, and registered while
	// the user's settings enable the module; the email accounts are reread
	// on every call.
	// The CLI runner (ADR 0099, restating ADR 0053): installed programs,
	// through their profiles, each a privileged module the user enables.
	cliDeps, programs := newCLIDeps(config.Current, dirs)
	// The transcriber of the attachments and the dictation follows the
	// transcription choice of the settings (E38-3), with the system ffmpeg:
	// found once, run without a shell.
	transcriber := newFollowingTranscriber(config.Current, secrets, programs, cliDeps.Runner, toolkit)
	modules, err := builtinModules(core, tools, config.Current, secrets, memories, incog, convs, mail, semantic.search(convs.Settings()), cal, people,
		cliDeps)
	if err != nil {
		return err
	}
	if err := modules.Apply(config.Current()); err != nil {
		return fmt.Errorf("modules: %w", err)
	}
	// MCP servers (E8-8): their tools join the registry as "<server>.<tool>",
	// through the same security core; each server is supervised on its own.
	// An OAuth server signs in through the system browser (ADR 0044);
	// GitHub's with Kleia's own app (ADR 0049).
	kleiaClients := mcpKleiaClients()
	mcpServers := mcpclient.New(mcpclient.Deps{
		Core: core, Registry: tools, Secrets: secrets, Open: desktop.OpenURL,
		KleiaClients: kleiaClients,
		Changed:      func() { desktop.Emit(wails.MCPChangedEvent) },
	})
	mcpServers.Start(ctx, config.Current().MCPServers)
	defer mcpServers.Stop()

	apply := func(s ports.Settings) {
		if p, err := corePolicy(s.Permissions, s.Contamination, s.ContaminatedGrants); err == nil {
			core.SetPolicy(p)
		}
		if err := modules.Apply(s); err != nil {
			log.Printf("modules: %v", err)
		}
		// The gate of document analysis first: a change of the consent
		// retries the documents the indexer could not index (ADR 0066).
		documents.settingsSaved(s)
		semantic.settingsSaved(s)
		applyTranscription(transcriber, config.Current)
	}
	// Sub-agents (E37-1, ADR 0059): a core tool, always registered, whose
	// sub-agent calls the tools of this same registry (read on each call)
	// through the security core. Registered after the MCP servers started,
	// it keeps its name all the same: the "core." prefix is already taken by
	// core.ask_user, registered first, so no MCP server named "core" can
	// claim it (mcpclient refuses a prefix a foreign tool uses). The
	// sub-agent's calls are priced and recorded by the tracker (E37-2).
	// Sub-agents work in the background (E37-3, ADR 0061): the wait and
	// stop tools share the delegate's running sub-agents, whose ends reach
	// the interface; the number at once is read from the settings at each
	// delegation. The assistant starts the standard agents Kleia ships by
	// name (E39-1, ADR 0063), and the user's own agents of the "agents"
	// folder of the configuration folder (E39-3), those the user left on in
	// the settings (E39-2).
	userAgents := agentfiles.New(filepath.Join(dirs.Config, agentfiles.FolderName), subagent.Forbidden())
	standardAgents, agents, err := agentCatalogs(config.Current, userAgents)
	if err != nil {
		return fmt.Errorf("delegate: %w", err)
	}
	delegate := subagent.New(tools, models, tracker, desktop.AgentSink(),
		func() int { return config.Current().SubAgents.MaxParallel }, agents)
	if err := registerTools(core, tools, delegate.Handlers()); err != nil {
		return fmt.Errorf("delegate: %w", err)
	}
	sessions, err := session.New(session.Deps{
		Store:  convs,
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
		Extractor: documents,
		// The transcripts of audio and video, by the transcription choice.
		Transcriber: transcriber,
		// The skills of the user (E18).
		Skills: skillStore,
		// The scratchpads, recalled in the system prompt (ADR 0052).
		Scratchpads: scratchpads,
		// The conversations' instructions, after the global prompt (ADR 0069).
		Settings: convs.Settings(),
		Changed: func(ports.ConversationID) {
			desktop.Emit(wails.ConversationsChangedEvent)
		},
	})
	if err != nil {
		return fmt.Errorf("sessions: %w", err)
	}
	// Turning incognito on or off stops the request running on the
	// conversation it discards.
	convs.SetCanceller(sessions.Cancel)

	// The tools of Settings › Sub-agents and of "Write with help": those the
	// user's rules offer, outside any conversation.
	offeredTools := func() []ports.ToolSpec { return tools.Tools(ctx, "") }
	// Dedicated grants of contaminated conversations (ADR 0079): never a
	// once-only nor a forbidden tool.
	canGrant := grantable(tools, core.Policy)
	// "Write with help" drafts a new agent of the user's with the default
	// model, priced and recorded with no conversation (E39-4).
	settingsService := wails.WithTools(wails.WithTargetKinds(wails.WithFolderPicker(wails.WithAgentDrafter(wails.WithUserAgents(wails.WithStandardAgents(wails.WithModelLister(wails.NewSettingsService(config, semantic.watchKeys(secrets), apply, catalogue{
		Catalog: modules,
		testers: map[string]module.AccountTester{
			email.ID: email.NewAccountTester(mail), calendar.ID: calendar.NewAccountTester(cal),
			contacts.ID: contacts.NewAccountTester(people),
		},
		checkers: map[string]module.AccountChecker{
			calendar.ID: calendar.NewAccountChecker(cal), contacts.ID: contacts.NewAccountChecker(people),
		},
		connectors: map[string]module.AccountConnector{
			email.ID: email.NewAccountConnector(mail), calendar.ID: calendar.NewAccountConnector(cal),
			contacts.ID: contacts.NewAccountConnector(people),
		},
		available: map[string]func(string) bool{
			email.ID: email.KindAvailable(mail), calendar.ID: calendar.KindAvailable(cal), contacts.ID: contacts.KindAvailable(people),
		},
		programs: programs,
	}), models), standardAgents), userAgents, offeredTools, subagent.Forbidden()),
		subagent.NewDrafter(models, tracker, offeredTools)), desktop.PickFolder), withPageFetchKinds(tools.TargetKinds, pages)),
		// The tools a dedicated grant of contaminated conversations may
		// name (ADR 0079).
		grantableTools(tools, canGrant))
	// "Yes, always, even in contaminated conversations" saved to the
	// user's defaults goes through the settings' own lock.
	// The default presentation template, chosen in Settings › Allowed
	// folders (F7-10).
	wails.WithTemplatePicker(settingsService, desktop.PickPresentationTemplate)
	defaultGrantsSaver.saveWith(func(g ports.Grant) error { return wails.SaveDefaultGrant(settingsService, g) })
	rulesOfPages.updateWith(func(change func(*ports.Settings) error) error { return wails.UpdateSettings(settingsService, change) })
	desktop.Bind(wails.Services{
		Preferences: preferences,
		// "Fork from here" copies a conversation up to an answer (ADR 0091).
		Conversations: wails.WithForker(wails.WithRemover(wails.NewConversationServiceWithOpener(convs, desktop.Emit, convs.Open),
			func(ctx context.Context, id ports.ConversationID) error {
				// A running request would save the conversation again.
				if err := sessions.Stop(ctx, id); err != nil {
					return err //nolint:wrapcheck // the context's error, classified at the boundary
				}
				if err := attachments.DeleteConversation(ctx, id); err != nil {
					return err //nolint:wrapcheck // already coded
				}
				// The files its code runs produced go with it.
				staged.DropConversation(id)
				return nil
			}), convs.Fork),
		Chat: wails.NewChatService(sessions, convs, attachments, dirs.Protected(), config.Current,
			wails.WithFilePicker(desktop.FilePicker(), desktop.EmitData), wails.WithFileDrops(desktop.FileDrops(), desktop.EmitData),
			wails.WithBlobs(blobs), wails.WithTextExtractor(documents), wails.WithArtifactOrigins(origins),
			wails.WithOpener(desktop.FileOpener(), copies), wails.WithSaveDialog(desktop.SaveDialog()),
			// Export writes the conversation where the user chose (ADR 0092).
			wails.WithExportWriter(exportWriter),
			// The user cancels a running sub-agent from its block (E37-4).
			wails.WithSubAgents(delegate),
			// A reopened conversation reads its tool calls as actions (F1-8).
			wails.WithToolActivities(tools)),
		Models: wails.NewModelService(sessions, models, tracker, config.Current),
		Costs:  wails.NewCostService(tracker, convs, config.Current),
		// The email panel reads through the module's use case, outside the
		// security core; with the module disabled it answers email.no_account.
		Email: wails.NewEmailService(email.NewInbox(mail)),
		// Settings › Calendar: the calendar of each connected Gmail or
		// Outlook account, turned on with a sign-in of its own.
		Calendar: wails.NewCalendarService(settingsService, cal.Connected, calendar.NewAgenda(cal)),
		// Settings › Contacts: the contacts of each connected Gmail or
		// Outlook account, turned on with a sign-in of their own; and the
		// contacts panel, read outside the core.
		Contacts: wails.NewContactsService(settingsService, people.Connected, contacts.NewDirectory(people)),
		// The preview of a file the user clicks: same folder rules as the
		// module, outside the agent loop; it opens and shows files as the
		// artifact cards do.
		Files: wails.NewFilesService(filesDeps, convs, wails.WithFileViews(fileViews), wails.WithFileActions(shell, shell)),
		// The tasks view: direct actions of the user on the task file.
		Tasks: wails.NewTasksService(tasks),
		// The notes view: direct actions of the user on the notes folder.
		Notes: wails.NewNotesService(noteStore, notesChanged),
		// The MCP servers section: a change starts or stops the server at once.
		MCP: wails.NewMCPService(config, secrets, mcpServers, wails.WithKleiaClients(kleiaClients)),
		// The semantic search section: each change saves and starts a pass.
		Knowledge: semantic.service(config, desktop.PickFilesAndFolders, mailFeed.Folders, peopleDir),
		// The Documents section: each change saves and rebuilds the router.
		Documents: documents.service(config, semantic.settingsSaved),
		// The Skills section: direct actions of the user on the skills
		// folder, and the import of a skill from a folder or an archive.
		Skills: wails.NewSkillsService(skillStore, wails.SkillsDeps{
			Pick: desktop.PickSkillSource,
			Read: skillfs.ReadSource,
			Name: skillfs.SourceName,
		}),
		// Incognito lives in memory only; no tool exposes it (ADR 0036).
		Incognito:     wails.NewIncognitoService(convs, desktop.EmitData),
		Approvals:     approvals,
		Notifications: center,
		Questions:     questions,
		CodeRuns:      codeRuns,
		// The cards of the artifacts: status, open, show in folder, viewer.
		Artifacts: artifacts,
		// The memory list is a user action, not a tool call: direct to the
		// store, not journaled, available while the module is disabled.
		Memory: wails.NewMemoryService(memories),
		// The web search history is a user action too, read from the saved
		// conversations; it says whether the module is on, by the single
		// resolution rule of the modules.
		WebSearch: wails.NewWebSearchService(store, func() bool {
			return module.Resolve([]module.Module{manifestOf{websearch.Manifest()}}, config.Current())[0].Enabled
		}),
		// The settings are the only way to change the permissions and the
		// modules; a change applies to the security core and the registry at
		// once, from the next message.
		Settings: settingsService,
		// The dictation, on the same transcriber as the session: bytes in,
		// text out, nothing kept.
		Dictation: wails.NewDictationService(transcriber, config.Current),
		// The transcription provider: a saved choice switches the
		// transcriber at once.
		Transcription: wails.NewTranscriptionService(wails.TranscriptionDeps{
			Store: config, Applied: func(ports.Settings) { applyTranscription(transcriber, config.Current) },
			Now: time.Now, Locator: programs,
		}),
		// The Kleia toolkit endpoint: a new address moves the transcriber,
		// the document router and the embedder at once.
		// Its health is the gateway's grpc.health.v1, then whether it
		// accepts the key the section writes to the keychain (E45-2).
		Toolkit: wails.NewToolkitService(wails.ToolkitDeps{
			Store: config, Applied: func(saved ports.Settings) {
				apply(saved)
				go lightOffer.Refresh(ctx, saved.Toolkit)
			}, Now: time.Now, Health: toolkit.Health,
			Info: toolkit.CheckRevision, CheckKey: toolkit.CheckKey, Secrets: semantic.watchKeys(secrets),
		}),
		// The light model of the micro-features and their switches: read
		// by the helper at each call.
		LightModel: wails.NewLightModelService(wails.LightModelDeps{Store: config, Offer: lightModel}),
		// The setup wizard of the first launch: whether it opens, and that
		// the user went through it; each choice is saved by its section.
		Setup: wails.NewSetupService(wails.SetupDeps{Store: config, Now: time.Now}),
		// The settings of one conversation, changed by the user only: a
		// rule looser than the user's is refused, and a change forgets the
		// conversation's session approvals (ADR 0069).
		ConversationSettings: wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
			Store:     convs.Settings(),
			Ceiling:   core.Policy,
			Tools:     tools.Names,
			Defaults:  func() []ports.PermissionRule { return config.Current().Permissions },
			Forget:    core.ForgetConversation,
			Grantable: canGrant,
			Knowledge: func() ports.KnowledgeSettings { return config.Current().Knowledge },
			// The account and folder constraints of a rule (ADR 0079).
			Accounts:   func() []string { return slices.Sorted(maps.Keys(config.Current().Modules[email.ID].Accounts)) },
			PickFolder: desktop.PickFolder,
			Kinds:      tools.TargetKinds,
		}),
	})
	if err := desktop.Run(); err != nil {
		return fmt.Errorf("run: %w", err)
	}
	return nil
}

// desktopShell opens and shows files through the desktop, which exists
// after the services that need it are built.
type desktopShell struct{ desktop *wails.Desktop }

func (shell *desktopShell) OpenFile(path string) error {
	return shell.desktop.FileOpener().OpenFile(path) //nolint:wrapcheck // classified by the service
}

func (shell *desktopShell) OpenFileManager(path string, selectFile bool) error {
	return shell.desktop.FileManager().OpenFileManager(path, selectFile) //nolint:wrapcheck // classified by the service
}

// pageFetch runs a page's request through artifact.fetch, wrapped once the
// security core exists, after the viewer's service that needs it, and
// reads the policy the core resolves it under.
type pageFetch struct {
	core    *command.Core
	command *command.Command
}

// Policy is the policy of a conversation's calls (command.Core.PolicyFor),
// the viewer's ArtifactDeps.Policy.
func (fetch *pageFetch) Policy(ctx context.Context, conversation ports.ConversationID) (*policy.Policy, error) {
	if fetch.core == nil {
		return nil, errors.New("artifact.fetch: not ready")
	}
	return fetch.core.PolicyFor(ctx, conversation) //nolint:wrapcheck // the viewer wraps it
}

func (fetch *pageFetch) Execute(ctx context.Context, invocation command.Invocation, args json.RawMessage) (command.Result, error) {
	if fetch.command == nil {
		return command.Result{}, errors.New("artifact.fetch: not ready")
	}
	return fetch.command.Execute(ctx, invocation, args) //nolint:wrapcheck // the service maps the result
}

// manifestOf is a module known by its manifest alone.
type manifestOf struct{ m module.Manifest }

func (x manifestOf) Manifest() module.Manifest { return x.m }

// builtinModules wraps the tools of the built-in modules with the security
// core, in a catalog that registers them in tools.
func builtinModules(core *command.Core, tools *registry.Registry, settings func() ports.Settings, secrets ports.Secrets,
	memories ports.MemoryStore, incognito ports.Incognito, convs memory.Conversations, mail email.Deps, knowledgeSearch command.Handler,
	cal calendar.Deps, people contacts.Deps, cliDeps cli.Deps,
) (*builtin.Catalog, error) {
	// The provider is the one the module's settings name, read on every
	// search.
	webConfig := func() websearch.Config { return websearch.ParseConfig(settings().Modules[websearch.ID].Config) }
	client := &http.Client{Timeout: webSearchTimeout}
	tavilySearch, err := tavily.New(secrets, tavily.Config{
		APIKey:     module.SecretRef(websearch.ID, websearch.APIKeyPointer),
		HTTPClient: client,
	})
	if err != nil {
		return nil, fmt.Errorf("web search: %w", err)
	}
	braveSearch, err := brave.New(secrets, brave.Config{
		APIKey:     module.SecretRef(websearch.ID, websearch.BraveAPIKeyPointer),
		HTTPClient: client,
	})
	if err != nil {
		return nil, fmt.Errorf("web search: %w", err)
	}
	search, err := core.Wrap(websearch.NewSelecting(webConfig, websearch.Providers{Brave: braveSearch, Tavily: tavilySearch}))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", websearch.Name, err)
	}
	// The page reader connects only to public addresses (E9-7).
	fetch, err := core.Wrap(websearch.NewFetch(webpage.New(webpage.Config{HTTPClient: webpage.NewClient(webSearchTimeout)})))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", websearch.FetchName, err)
	}
	remember, err := wrapAll(core, memory.New(memories, time.Now, incognito, convs))
	if err != nil {
		return nil, err
	}
	mailTools, err := wrapAll(core, email.Tools(mail))
	if err != nil {
		return nil, err
	}
	calendarTools, err := wrapAll(core, calendar.Tools(cal))
	if err != nil {
		return nil, err
	}
	contactsTools, err := wrapAll(core, contacts.Tools(people))
	if err != nil {
		return nil, err
	}
	semantic, err := core.Wrap(knowledgeSearch)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", knowledge.SearchName, err)
	}
	programs, err := cliModules(core, cliDeps, cliProfiles())
	if err != nil {
		return nil, err
	}
	return builtin.New(tools, append([]builtin.Module{
		{Manifest: websearch.Manifest(), Commands: []*command.Command{search, fetch}},
		{Manifest: memory.Manifest(), Commands: remember},
		{Manifest: knowledge.Manifest(), Commands: []*command.Command{semantic}},
		{Manifest: email.Module{}.Manifest(), Commands: mailTools},
		{Manifest: calendar.Module{}.Manifest(), Commands: calendarTools},
		{Manifest: contacts.Module{}.Manifest(), Commands: contactsTools},
	}, programs...)...), nil
}

// filesDeps are the dependencies of the files module, shared by its tools and
// the preview of the interface. A file under the user's Downloads folder, or
// carrying the system's download marker, is external content. files.read
// reads the PDF, Office and image files through the router of document
// analysis, like attachments (E42-46); the preview stays text only.
func filesDeps(settings func() ports.Settings, dirs appdirs.Dirs, documents ports.TextExtractor) files.Deps {
	var downloads []string
	if home, err := os.UserHomeDir(); err == nil {
		downloads = append(downloads, filepath.Join(home, "Downloads"))
	}
	return files.Deps{
		Settings:   settings,
		Protected:  dirs.Protected(),
		Downloaded: files.DownloadDetector(downloads...),
		Extractor:  documents,
		Writers:    []string{artifact.CreateName, artifact.UpdateName},
	}
}

// registerFiles wraps the tools of the files module.
func registerFiles(core *command.Core, tools *registry.Registry, deps files.Deps) error {
	return registerTools(core, tools, files.Handlers(deps))
}

// registerTools wraps the tools of a module and registers them.
func registerTools(core *command.Core, tools *registry.Registry, handlers []command.Handler) error {
	cmds, err := wrapAll(core, handlers)
	if err != nil {
		return err
	}
	if err := tools.Register(cmds...); err != nil {
		return fmt.Errorf("tools: %w", err)
	}
	return nil
}

// wrapAll wraps handlers by the security core.
func wrapAll(core *command.Core, handlers []command.Handler) ([]*command.Command, error) {
	cmds := make([]*command.Command, 0, len(handlers))
	for _, h := range handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", h.Spec().Name, err)
		}
		cmds = append(cmds, cmd)
	}
	return cmds, nil
}

// agentCatalogs are the standard agents Kleia ships, every one listed in
// Settings › Sub-agents, and the catalog the delegate starts them from:
// the standard agents then the user's valid ones, read from users at each
// call (E39-3), once the user's switches apply, read from the settings at
// each call (E39-2).
func agentCatalogs(current func() ports.Settings, users subagent.UserAgents) (*subagent.Profiles, subagent.Catalog, error) {
	standard, err := subagent.Standard()
	if err != nil {
		return nil, nil, fmt.Errorf("agents: %w", err)
	}
	return standard, subagent.Switched(subagent.WithUserAgents(standard, users),
		func() map[string]bool { return current().SubAgents.Agents }), nil
}

// corePolicy is the user's policy plus the defaults of the core tools, unless
// a rule of the user says otherwise: asking the user a question (ask_user)
// or for a permission (permissions.request, whose dialog is its content,
// ADR 0079) needs no validation of its own, nor do saving and searching a memory (in a
// tainted conversation, a memory save still asks, ADR 0005); in the allowed
// folders, reading, creating and moving run on their own while deleting asks
// the user (files.Defaults); a Python run computes on its own
// (coderun.Defaults: no disk, no network, ADR 0087); a new artifact never
// replaces a file and a change only rewrites a file Kleia wrote, so both are
// written on their own (artifact.Defaults, ADR 0088); every task, note and scratchpad tool runs on its
// own (todo.Defaults, notes.Defaults, scratchpad.Defaults), and so do reading the user guide
// (help.Defaults), the knowledge search
// (knowledge.Defaults: read-only, its result still taints the conversation),
// loading a skill (skills.Defaults), delegating to a sub-agent
// (subagent.Defaults: each of its calls has its own level) and reading mail
// (email.DefaultRules), the calendar (calendar.DefaultRules) or the
// contacts (contacts.DefaultRules).
// The contamination settings say which sources mark a conversation and
// whether it offers "yes, always, even in contaminated conversations"; the
// dedicated grants of the user's defaults are the tools trusted even there
// (ADR 0048, ADR 0079).
func corePolicy(rules []ports.PermissionRule, contamination ports.ContaminationSettings, grants []ports.Grant) (*policy.Policy, error) {
	p, err := policy.WithDefaults(rules, defaultRules()...)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	if p, err = p.WithContamination(contamination); err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	return p.WithGrants(grants), nil
}

// defaultRules are the levels of the built-in tools no rule of the user
// matches. They apply to built-in tools only: an MCP server's tool never
// takes one by its name (ADR 0099).
func defaultRules() []ports.PermissionRule {
	defaults := append([]ports.PermissionRule{
		{Pattern: askuser.Name, Level: ports.LevelAuto},
		{Pattern: command.PermissionRequestName, Level: ports.LevelAuto},
		{Pattern: memory.SaveName, Level: ports.LevelAuto},
		{Pattern: memory.SearchName, Level: ports.LevelAuto},
	}, files.Defaults()...)
	defaults = append(defaults, coderun.Defaults()...)
	defaults = append(defaults, artifact.Defaults()...)
	defaults = append(defaults, todo.Defaults()...)
	defaults = append(defaults, notes.Defaults()...)
	defaults = append(defaults, scratchpad.Defaults()...)
	defaults = append(defaults, help.Defaults()...)
	defaults = append(defaults, knowledge.Defaults()...)
	defaults = append(defaults, skills.Defaults()...)
	defaults = append(defaults, subagent.Defaults()...)
	defaults = append(defaults, email.DefaultRules...)
	defaults = append(defaults, calendar.DefaultRules...)
	defaults = append(defaults, contacts.DefaultRules...)
	return append(defaults, cliDefaults(cliProfiles())...)
}

// catalogue lists the built-in modules for the settings, with the
// connection test and the connect step of their accounts.
type catalogue struct {
	*builtin.Catalog
	testers    map[string]module.AccountTester
	connectors map[string]module.AccountConnector
	checkers   map[string]module.AccountChecker
	available  map[string]func(kind string) bool
	programs   ports.BinaryLocator
}

// ProgramInstalled tells the settings whether a module's program is
// installed (ADR 0099).
func (c catalogue) ProgramInstalled(name string) bool {
	if c.programs == nil {
		return false
	}
	_, err := c.programs.Locate(name)
	return err == nil
}

func (c catalogue) Tester(moduleID string) module.AccountTester {
	return c.testers[moduleID]
}

func (c catalogue) Connector(moduleID string) module.AccountConnector {
	return c.connectors[moduleID]
}

// Checker checks a module's accounts when the settings save them.
func (c catalogue) Checker(moduleID string) module.AccountChecker {
	if checker, ok := c.checkers[moduleID]; ok {
		return checker
	}
	return nil
}

// KindAvailable is whether a kind of the module can be used on this
// computer (ADR 0029); it never reaches an app.
func (c catalogue) KindAvailable(moduleID string) func(kind string) bool {
	return c.available[moduleID]
}

// mailDeps are the email module's openers, by account kind: the IMAP
// adapter reads, the SMTP adapter sends; the Gmail and the Outlook adapters
// do both, their access tokens in the cache, their refresh token in the
// keychain, signed in in the browser open opens (ADR 0027).
func mailDeps(settings func() ports.Settings, secrets *keyring.Store, tokens *oauth.Cache, open func(string) error, outgoing string) email.Deps {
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
		Connect:   map[string]email.ConnectFunc{},
		Available: map[string]func() bool{},
	}
	google := googleProvider()
	d.Open[email.KindGmail] = func(acc email.Account) (email.Mailbox, error) {
		src, err := mailTokens(tokens, google, acc, secrets)
		if err != nil {
			return nil, fmt.Errorf("gmail: %w", err)
		}
		return gmail.New(acc, src) //nolint:wrapcheck // the port's errors
	}
	d.OpenSender[email.KindGmail] = func(acc email.Account) (email.Sender, error) {
		src, err := mailTokens(tokens, google, acc, secrets)
		if err != nil {
			return nil, fmt.Errorf("gmail: %w", err)
		}
		return gmail.NewSender(acc, src) //nolint:wrapcheck // the port's errors
	}
	d.Check[email.KindGmail] = func(ctx context.Context, side string, acc email.Account, typed ports.Secrets) error {
		return checkGmail(ctx, side, acc, tokens, oauth.ReadOnly(typed))
	}
	d.Connect[email.KindGmail] = gmail.Connect(google, open)
	// A build without Kleia's Google client does not offer Gmail (ADR 0042).
	d.Available[email.KindGmail] = func() bool { return google.Default.ID != "" }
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
	d.Connect[email.KindOutlook] = outlook.Connect(outlookProvider, open)
	withMailApps(&d, map[string]mailapp.Bridge{
		email.KindAppleMail:      mailapp.OSAScript{},
		email.KindOutlookClassic: mailapp.PowerShell{},
	}, mailapp.Detect, outgoing)
	return d
}

// withMailApps adds the kinds of the mail apps installed on the machine,
// each reached through its bridge (ADR 0029): Apple Mail through
// osascript, classic Outlook through PowerShell. A kind is available where
// detect finds its app; detecting never asks the app anything. The
// senders stage the attachments in outgoing (ADR 0085).
func withMailApps(d *email.Deps, bridges map[string]mailapp.Bridge, detect func() map[string]bool, outgoing string) {
	if d.Available == nil {
		d.Available = map[string]func() bool{}
	}
	for kind, bridge := range bridges {
		withMailApp(d, kind, bridge, detect, outgoing)
	}
}

// withMailApp adds one kind of mail app, reached through bridge.
func withMailApp(d *email.Deps, kind string, bridge mailapp.Bridge, detect func() map[string]bool, outgoing string) {
	d.Open[kind] = func(acc email.Account) (email.Mailbox, error) {
		return mailapp.New(acc, bridge, kind) //nolint:wrapcheck // the port's errors
	}
	d.OpenSender[kind] = func(acc email.Account) (email.Sender, error) {
		return mailapp.NewSender(acc, bridge, kind, mailapp.WithStaging(outgoing)) //nolint:wrapcheck // the port's errors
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

// outlookProvider is the Microsoft identity platform of a tenant, asking
// for the mail scopes.
func outlookProvider(tenant string) oauth.Provider { return oauth.Microsoft(tenant, outlook.Scopes...) }

// mailTokens is the token source of an OAuth email account on p, its
// failures carrying the email sentinels.
func mailTokens(tokens *oauth.Cache, p oauth.Provider, acc email.Account, store oauth.Store) (*oauth.Source, error) {
	if acc.OAuth == nil {
		return nil, fmt.Errorf("%w: not an OAuth account", email.ErrInvalidAccount)
	}
	src, err := tokens.Source(p, oauth.Account{ClientID: acc.OAuth.ClientID, RefreshToken: acc.OAuth.RefreshToken}, store)
	if err != nil {
		return nil, email.FromOAuth(err) //nolint:wrapcheck // the email sentinels, wrapping oauth's
	}
	return src, nil
}

// outlookTokens is the token source of an outlook account, on the
// Microsoft identity platform of its tenant.
func outlookTokens(acc email.Account, tokens *oauth.Cache, store oauth.Store) (*oauth.Source, error) {
	if acc.OAuth == nil {
		return nil, fmt.Errorf("outlook: %w: not an OAuth account", email.ErrInvalidAccount)
	}
	src, err := mailTokens(tokens, outlookProvider(acc.OAuth.Tenant), acc, store)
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

// Kleia's own Google OAuth client, a "Desktop app" one (ADR 0041): the
// client of every Gmail account (ADR 0042). Set at build time from
// GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET (.env locally, the CI's secrets
// for a release) with -ldflags -X; empty in a build without them, which
// does not offer Gmail (ADR 0042). An installed app cannot
// keep a secret: Google's sign-in rests on PKCE and the loopback redirect.
var googleClientID, googleClientSecret string

// Kleia's own GitHub OAuth app (ADR 0049), the client of the github MCP
// preset: GitHub's MCP server lets no client register itself. Set at build
// time from KLEIA_GITHUB_CLIENT_ID and KLEIA_GITHUB_CLIENT_SECRET (.env
// locally, the CI's secrets for a release) with -ldflags -X; empty in a
// build without them, which does not offer the preset.
var githubClientID, githubClientSecret string

// mcpKleiaClients are Kleia's own OAuth clients linked into the build, by
// the URL of the MCP server they sign in to.
func mcpKleiaClients() mcpclient.KleiaClients {
	if githubClientID == "" {
		return nil
	}
	return mcpclient.KleiaClients{mcpcatalog.GitHubURL: {ID: githubClientID, Secret: githubClientSecret}}
}

// googleProvider is Google's authorization server, with Kleia's own client
// as the default one.
func googleProvider() oauth.Provider {
	return oauth.Google(oauth.Client{ID: googleClientID, Secret: googleClientSecret}, gmail.Scopes...)
}

// checkGmail is the connection test of a gmail account: its profile on the
// reading side, the sending scope on the sending side. A refresh token
// replaced during the test is not written back.
func checkGmail(ctx context.Context, side string, acc email.Account, tokens *oauth.Cache, store oauth.Store) error {
	src, err := mailTokens(tokens, googleProvider(), acc, store)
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
