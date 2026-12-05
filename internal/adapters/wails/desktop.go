package wails

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/icons"
)

// AppName is the display name of the application.
const AppName = "Kleia"

// Desktop groups the Wails application, its main window and its icon
// in the system tray.
type Desktop struct {
	app    *application.App
	window *application.WebviewWindow
	tray   *application.SystemTray
}

// Services are the services bound to the frontend. A nil service is not
// bound.
type Services struct {
	Preferences   *PreferencesService
	Conversations *ConversationService
	Chat          *ChatService
	Models        *ModelService
	Approvals     *ApprovalService
	Notifications *NotificationCenter
	Settings      *SettingsService
	Questions     *QuestionService
	// CodeRuns hands the runs of code.run to the engine of the frontend
	// and takes their results back (ADR 0087).
	CodeRuns  *CodeRunService
	Costs     *CostService
	Email     *EmailService
	Memory    *MemoryService
	WebSearch *WebSearchService
	Files     *FilesService
	Tasks     *TasksService
	Notes     *NotesService
	MCP       *MCPService
	Knowledge *KnowledgeService
	// Documents is who reads documents: the Kleia toolkit, or no one
	// (E38-9, ADR 0086).
	Documents *DocumentsService
	Skills    *SkillsService
	Incognito *IncognitoService
	// Dictation transcribes what the composer recorded (E17-14).
	Dictation *DictationService
	// Transcription is the transcription provider of the settings (E38-3).
	Transcription *TranscriptionService
	// Toolkit is the Kleia toolkit endpoint of the settings (E38-21).
	Toolkit *ToolkitService
	// LightModel is the light model of the micro-features (ADR 0098).
	LightModel *LightModelService
	// Setup tells whether the setup wizard of the first launch opens (E38-15).
	Setup *SetupService
	// ConversationSettings are the settings of one conversation (E26-3).
	ConversationSettings *ConversationSettingsService
	// Calendar is Settings › Calendar (E29-2).
	Calendar *CalendarService
	// Contacts is Settings › Contacts (E28-2).
	Contacts *ContactsService
	// Artifacts are the cards of the files the assistant makes (ADR 0088).
	Artifacts *ArtifactService
}

// Bind binds the services to the frontend. It is called once, before Run.
func (desktop *Desktop) Bind(services Services) {
	for _, service := range services.Bound() {
		desktop.app.RegisterService(service)
	}
}

// Bound is the services Bind registers, the nil ones left out, each with
// the error marshaller of the boundary (bindable).
func (services Services) Bound() []application.Service {
	var list []application.Service
	list = appendBound(list, services.Preferences)
	list = appendBound(list, services.Conversations)
	list = appendBound(list, services.Chat)
	list = appendBound(list, services.Models)
	list = appendBound(list, services.Approvals)
	list = appendBound(list, services.Notifications)
	list = appendBound(list, services.Settings)
	list = appendBound(list, services.Questions)
	list = appendBound(list, services.CodeRuns)
	list = appendBound(list, services.Costs)
	list = appendBound(list, services.Memory)
	list = appendBound(list, services.WebSearch)
	list = appendBound(list, services.Files)
	list = appendBound(list, services.Tasks)
	list = appendBound(list, services.Notes)
	list = appendBound(list, services.MCP)
	list = appendBound(list, services.Knowledge)
	list = appendBound(list, services.Documents)
	list = appendBound(list, services.Incognito)
	list = appendBound(list, services.Skills)
	list = appendBound(list, services.Email)
	list = appendBound(list, services.Dictation)
	list = appendBound(list, services.Transcription)
	list = appendBound(list, services.Toolkit)
	list = appendBound(list, services.LightModel)
	list = appendBound(list, services.Setup)
	list = appendBound(list, services.ConversationSettings)
	list = appendBound(list, services.Calendar)
	list = appendBound(list, services.Contacts)
	list = appendBound(list, services.Artifacts)
	return list
}

// appendBound appends instance to list, bound with bindable, unless nil.
func appendBound[T any](list []application.Service, instance *T) []application.Service {
	if instance == nil {
		return list
	}
	return append(list, bindable(instance))
}

// bindable is how every service is bound to the frontend: a failed call of
// one of its methods is rejected with the ErrorPayload of MarshalError
// (E7-15). Wails v3 marshals a method's error with its service's
// ServiceOptions.MarshalError only, never with Options.MarshalError: a
// service bound with application.NewService rejects with Wails' default
// shape, which the frontend reads as internal.
func bindable[T any](instance *T) application.Service {
	return application.NewServiceWithOptions(instance, application.ServiceOptions{MarshalError: MarshalError})
}

// OpenURL opens url in the system browser: the consent page of an OAuth
// sign-in (ADR 0027).
func (desktop *Desktop) OpenURL(url string) error {
	if err := desktop.app.Browser.OpenURL(url); err != nil {
		return fmt.Errorf("open the browser: %w", err)
	}
	return nil
}

// PickSkillSource asks the user for a skill to import with the native
// picker: a folder, or a zip archive (.zip, .skill). It returns "" when the
// user cancels.
func (desktop *Desktop) PickSkillSource() (string, error) {
	path, err := desktop.app.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(true).
		AddFilter("Skill", "*.zip;*.skill").
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("picker: %w", err)
	}
	return path, nil
}

// Emit sends an event without data to the frontend.
func (desktop *Desktop) Emit(name string) {
	desktop.app.Event.Emit(name)
}

// EmitData sends an event with data to the frontend.
func (desktop *Desktop) EmitData(name string, data any) {
	if data == nil {
		desktop.app.Event.Emit(name)
		return
	}
	desktop.app.Event.Emit(name, data)
}

// DesktopOptions are the hooks of the application.
type DesktopOptions struct {
	// Attachments serves AttachmentRoute next to the frontend assets
	// (AttachmentHandler); nil: not served.
	Attachments http.Handler
	// Artifacts serves ArtifactViewRoute, the pages of the viewer
	// (ArtifactViewHandler); nil: not served.
	Artifacts http.Handler
	// FileViews serves FileViewRoute, the images and PDFs of the side panel
	// (FileViewHandler); nil: not served.
	FileViews http.Handler
	// OnShutdown runs when the application is about to quit.
	OnShutdown func()
	// Logger receives the Wails system messages; nil: the Wails default.
	Logger *slog.Logger
}

// NewDesktop creates the application, the main window and the tray
// icon. frontend must contain the frontend build (index.html at the root).
// The services are bound afterwards with Bind.
// options.Logger receives the Wails system messages: the composition root passes the
// application logger, which honours the logs switch of incognito (E15-4).
func NewDesktop(frontend fs.FS, options DesktopOptions) (*Desktop, error) {
	assets, err := fs.Sub(frontend, "frontend/dist")
	if err != nil {
		return nil, fmt.Errorf("frontend resources: %w", err)
	}

	app := application.New(application.Options{
		Name:        AppName,
		Description: "Assistant de bureau",
		Logger:      options.Logger,
		// A failed call carries an error code, never Go error text (E7-12).
		// Wails applies each service's own marshaller to its methods: see
		// bindable (E7-15).
		MarshalError: MarshalError,
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: AssetMiddleware(options.Attachments, options.Artifacts, options.FileViews),
		},
		OnShutdown: options.OnShutdown,
		Mac: application.MacOptions{
			// The application stays active in the system tray when the window is hidden.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            AppName,
		Width:            1200,
		Height:           780,
		MinWidth:         720,
		MinHeight:        480,
		BackgroundColour: application.NewRGB(250, 250, 249),
		URL:              "/",
		// Files dropped from the file manager reach Kleia with their real
		// paths (E17-5), only over an element marked DropTargetAttribute.
		EnableFileDrop: true,
		// What the web content may ask for, on every platform (ADR 0039).
		Permissions: MainWindowPermissions(),
	})

	// Closing the window hides it: the application stays in the system tray.
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		window.Hide()
		event.Cancel()
	})

	desktop := &Desktop{app: app, window: window}
	desktop.tray = desktop.newTray()
	return desktop, nil
}

// MainWindowPermissions is the explicit policy of the main window's web
// content (ADR 0039): the microphone, for the dictation (E17-14), is allowed
// (the operating system still asks the user on macOS and Windows); the
// camera, the location, web notifications and reading the clipboard are
// denied, never prompted for.
func MainWindowPermissions() map[application.PermissionType]application.Permission {
	return map[application.PermissionType]application.Permission{
		application.PermissionMicrophone:    application.PermissionAllow,
		application.PermissionCamera:        application.PermissionDeny,
		application.PermissionGeolocation:   application.PermissionDeny,
		application.PermissionNotifications: application.PermissionDeny,
		application.PermissionClipboardRead: application.PermissionDeny,
	}
}

func (desktop *Desktop) newTray() *application.SystemTray {
	tray := desktop.app.SystemTray.New()
	tray.SetTooltip(AppName)
	tray.SetTemplateIcon(icons.SystrayMacTemplate)
	tray.SetIcon(icons.SystrayLight)
	tray.SetDarkModeIcon(icons.SystrayDark)

	menu := desktop.app.NewMenu()
	menu.Add("Afficher / masquer " + AppName).OnClick(func(*application.Context) { desktop.ToggleWindow() })
	menu.AddSeparator()
	menu.Add("Quitter").OnClick(func(*application.Context) { desktop.app.Quit() })
	tray.SetMenu(menu)

	tray.OnClick(desktop.ToggleWindow)
	return tray
}

// ToggleWindow shows the main window if it is hidden, and hides it otherwise.
func (desktop *Desktop) ToggleWindow() {
	if desktop.window.IsVisible() {
		desktop.window.Hide()
		return
	}
	desktop.window.Show().Focus()
}

// Run starts the event loop and blocks until the application is closed.
func (desktop *Desktop) Run() error {
	if err := desktop.app.Run(); err != nil {
		return fmt.Errorf("running the application: %w", err)
	}
	return nil
}

// FilePicker returns the native dialog where the user picks files to
// attach, over the main window.
func (desktop *Desktop) FilePicker() FilePicker { return dialogPicker{desktop} }

type dialogPicker struct{ desktop *Desktop }

func (picker dialogPicker) PickFiles(context.Context) ([]string, error) {
	paths, err := picker.desktop.app.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(false).
		ResolvesAliases(true).
		AttachToWindow(picker.desktop.window).
		PromptForMultipleSelection()
	if err != nil {
		return nil, fmt.Errorf("file dialog: %w", err)
	}
	return paths, nil
}

// FileDrops returns the files the user drops on the main window, with the
// drop target under the pointer (Wails' native file drop: the platform
// gives the paths to the page's runtime, which reports them with the
// target's attributes).
func (desktop *Desktop) FileDrops() FileDrops { return windowDrops{desktop.window} }

type windowDrops struct{ window *application.WebviewWindow }

func (window windowDrops) OnFilesDropped(listen func(FileDrop)) {
	window.window.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		ctx := event.Context()
		drop := FileDrop{Paths: ctx.DroppedFiles()}
		if target := ctx.DropTargetDetails(); target != nil {
			drop.Target = target.Attributes[DropTargetAttribute]
		}
		listen(drop)
	})
}

// FileOpener returns the system's default application, through Wails
// (open on macOS, xdg-open on Linux, the shell on Windows).
func (desktop *Desktop) FileOpener() FileOpener { return desktop.app.Browser }

// FileManager returns the system's file manager, through Wails (Finder,
// Explorer, the desktop's file manager).
func (desktop *Desktop) FileManager() FileManager { return desktop.app.Env }

// SaveDialog returns the native dialog where the user chooses where to save
// an attachment or an exported conversation, over the main window.
func (desktop *Desktop) SaveDialog() SaveDialog { return dialogSaver{desktop} }

type dialogSaver struct{ desktop *Desktop }

func (saver dialogSaver) SaveFile(_ context.Context, directory, name string) (string, error) {
	dialog := saver.desktop.app.Dialog.SaveFile().
		SetFilename(name).
		CanCreateDirectories(true).
		AttachToWindow(saver.desktop.window)
	if directory != "" {
		dialog = dialog.SetDirectory(directory)
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("save dialog: %w", err)
	}
	return path, nil
}

// PickFolder opens the native picker of one folder: a folder constraint
// of a permission rule (ADR 0079). It returns "" when the user cancels.
func (desktop *Desktop) PickFolder() (string, error) {
	path, err := desktop.app.Dialog.OpenFile().
		CanChooseFiles(false).CanChooseDirectories(true).CanCreateDirectories(true).
		AttachToWindow(desktop.window).
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("folder picker: %w", err)
	}
	return path, nil
}

// presentationTemplateFilter keeps the file dialog of the default
// presentation template to PowerPoint presentations and templates (F7-10).
var presentationTemplateFilter = application.FileFilter{DisplayName: "PowerPoint (*.pptx, *.potx)", Pattern: "*.pptx;*.potx"}

// PickPresentationTemplate opens the native dialog of one file, filtered to
// .pptx and .potx: the default presentation template (F7-10). It returns ""
// when the user cancels.
func (desktop *Desktop) PickPresentationTemplate() (string, error) {
	path, err := desktop.app.Dialog.OpenFile().
		CanChooseFiles(true).CanChooseDirectories(false).
		AddFilter(presentationTemplateFilter.DisplayName, presentationTemplateFilter.Pattern).
		AttachToWindow(desktop.window).
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("template picker: %w", err)
	}
	return path, nil
}

// PickFilesAndFolders opens the native picker of files and folders, several
// at once; nothing when the user cancels.
func (desktop *Desktop) PickFilesAndFolders() ([]string, error) {
	paths, err := desktop.app.Dialog.OpenFile().
		CanChooseFiles(true).CanChooseDirectories(true).
		AttachToWindow(desktop.window).
		PromptForMultipleSelection()
	if err != nil {
		return nil, fmt.Errorf("picker: %w", err)
	}
	return paths, nil
}
