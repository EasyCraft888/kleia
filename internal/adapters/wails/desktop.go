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
	Costs         *CostService
	Email         *EmailService
	Memory        *MemoryService
	WebSearch     *WebSearchService
	Files         *FilesService
	Tasks         *TasksService
	Notes         *NotesService
	MCP           *MCPService
	Knowledge     *KnowledgeService
	// Documents is the routing of document analysis (E38-9).
	Documents *DocumentsService
	Skills    *SkillsService
	Incognito *IncognitoService
	Plugins   *PluginService
	// Dictation transcribes what the composer recorded (E17-14).
	Dictation *DictationService
	// Transcription is the transcription provider of the settings (E38-3).
	Transcription *TranscriptionService
	// Toolkit is the Kleia toolkit endpoint of the settings (E38-21).
	Toolkit *ToolkitService
	// Setup tells whether the setup wizard of the first launch opens (E38-15).
	Setup *SetupService
	// ConversationSettings are the settings of one conversation (E26-3).
	ConversationSettings *ConversationSettingsService
	// Calendar is Settings › Calendar (E29-2).
	Calendar *CalendarService
	// Contacts is Settings › Contacts (E28-2).
	Contacts *ContactsService
	// Projects are the projects and their conversations (E30-2).
	Projects *ProjectService
	// ProjectItems are the notes, tasks and memories of the projects
	// (E30-7).
	ProjectItems *ProjectItemsService
}

// Bind binds the services to the frontend. It is called once, before Run.
func (d *Desktop) Bind(s Services) {
	for _, service := range s.Bound() {
		d.app.RegisterService(service)
	}
}

// Bound is the services Bind registers, the nil ones left out, each with
// the error marshaller of the boundary (bindable).
func (s Services) Bound() []application.Service {
	var list []application.Service
	list = appendBound(list, s.Preferences)
	list = appendBound(list, s.Conversations)
	list = appendBound(list, s.Chat)
	list = appendBound(list, s.Models)
	list = appendBound(list, s.Approvals)
	list = appendBound(list, s.Notifications)
	list = appendBound(list, s.Settings)
	list = appendBound(list, s.Questions)
	list = appendBound(list, s.Costs)
	list = appendBound(list, s.Memory)
	list = appendBound(list, s.WebSearch)
	list = appendBound(list, s.Files)
	list = appendBound(list, s.Tasks)
	list = appendBound(list, s.Notes)
	list = appendBound(list, s.MCP)
	list = appendBound(list, s.Knowledge)
	list = appendBound(list, s.Documents)
	list = appendBound(list, s.Incognito)
	list = appendBound(list, s.Skills)
	list = appendBound(list, s.Email)
	list = appendBound(list, s.Plugins)
	list = appendBound(list, s.Dictation)
	list = appendBound(list, s.Transcription)
	list = appendBound(list, s.Toolkit)
	list = appendBound(list, s.Setup)
	list = appendBound(list, s.ConversationSettings)
	list = appendBound(list, s.Calendar)
	list = appendBound(list, s.Contacts)
	list = appendBound(list, s.Projects)
	list = appendBound(list, s.ProjectItems)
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
func (d *Desktop) OpenURL(url string) error {
	if err := d.app.Browser.OpenURL(url); err != nil {
		return fmt.Errorf("open the browser: %w", err)
	}
	return nil
}

// PickSkillSource asks the user for a skill to import with the native
// picker: a folder, or a zip archive (.zip, .skill). It returns "" when the
// user cancels.
func (d *Desktop) PickSkillSource() (string, error) {
	path, err := d.app.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(true).
		AddFilter("Skill", "*.zip;*.skill").
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("picker: %w", err)
	}
	return path, nil
}

// ChooseZip asks for one zip archive. An empty path means the dialog was
// dismissed. The filter name is a file type.
func (d *Desktop) ChooseZip() (string, error) {
	path, err := d.app.Dialog.OpenFile().
		AddFilter("zip", "*.zip").
		CanChooseFiles(true).
		AttachToWindow(d.window).
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("desktop: choose archive: %w", err)
	}
	return path, nil
}

// Emit sends an event without data to the frontend.
func (d *Desktop) Emit(name string) {
	d.app.Event.Emit(name)
}

// EmitData sends an event with data to the frontend.
func (d *Desktop) EmitData(name string, data any) {
	if data == nil {
		d.app.Event.Emit(name)
		return
	}
	d.app.Event.Emit(name, data)
}

// DesktopOptions are the hooks of the application.
type DesktopOptions struct {
	// Attachments serves AttachmentRoute next to the frontend assets
	// (AttachmentHandler); nil: not served.
	Attachments http.Handler
	// OnShutdown runs when the application is about to quit.
	OnShutdown func()
	// Logger receives the Wails system messages; nil: the Wails default.
	Logger *slog.Logger
}

// NewDesktop creates the application, the main window and the tray
// icon. frontend must contain the frontend build (index.html at the root).
// The services are bound afterwards with Bind.
// opts.Logger receives the Wails system messages: the composition root passes the
// application logger, which honours the logs switch of incognito (E15-4).
func NewDesktop(frontend fs.FS, opts DesktopOptions) (*Desktop, error) {
	dist, err := fs.Sub(frontend, "frontend/dist")
	if err != nil {
		return nil, fmt.Errorf("frontend resources: %w", err)
	}

	app := application.New(application.Options{
		Name:        AppName,
		Description: "Assistant de bureau",
		Logger:      opts.Logger,
		// A failed call carries an error code, never Go error text (E7-12).
		// Wails applies each service's own marshaller to its methods: see
		// bindable (E7-15).
		MarshalError: MarshalError,
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(dist),
			Middleware: AssetMiddleware(opts.Attachments),
		},
		OnShutdown: opts.OnShutdown,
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
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		e.Cancel()
	})

	d := &Desktop{app: app, window: window}
	d.tray = d.newTray()
	return d, nil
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

func (d *Desktop) newTray() *application.SystemTray {
	tray := d.app.SystemTray.New()
	tray.SetTooltip(AppName)
	tray.SetTemplateIcon(icons.SystrayMacTemplate)
	tray.SetIcon(icons.SystrayLight)
	tray.SetDarkModeIcon(icons.SystrayDark)

	menu := d.app.NewMenu()
	menu.Add("Afficher / masquer " + AppName).OnClick(func(*application.Context) { d.ToggleWindow() })
	menu.AddSeparator()
	menu.Add("Quitter").OnClick(func(*application.Context) { d.app.Quit() })
	tray.SetMenu(menu)

	tray.OnClick(d.ToggleWindow)
	return tray
}

// ToggleWindow shows the main window if it is hidden, and hides it otherwise.
func (d *Desktop) ToggleWindow() {
	if d.window.IsVisible() {
		d.window.Hide()
		return
	}
	d.window.Show().Focus()
}

// Run starts the event loop and blocks until the application is closed.
func (d *Desktop) Run() error {
	if err := d.app.Run(); err != nil {
		return fmt.Errorf("running the application: %w", err)
	}
	return nil
}

// FilePicker returns the native dialog where the user picks files to
// attach, over the main window.
func (d *Desktop) FilePicker() FilePicker { return dialogPicker{d} }

type dialogPicker struct{ d *Desktop }

func (p dialogPicker) PickFiles(context.Context) ([]string, error) {
	paths, err := p.d.app.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(false).
		ResolvesAliases(true).
		AttachToWindow(p.d.window).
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
func (d *Desktop) FileDrops() FileDrops { return windowDrops{d.window} }

type windowDrops struct{ window *application.WebviewWindow }

func (w windowDrops) OnFilesDropped(listen func(FileDrop)) {
	w.window.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		ctx := e.Context()
		drop := FileDrop{Paths: ctx.DroppedFiles()}
		if target := ctx.DropTargetDetails(); target != nil {
			drop.Target = target.Attributes[DropTargetAttribute]
		}
		listen(drop)
	})
}

// FileOpener returns the system's default application, through Wails
// (open on macOS, xdg-open on Linux, the shell on Windows).
func (d *Desktop) FileOpener() FileOpener { return d.app.Browser }

// SaveDialog returns the native dialog where the user chooses where to save
// an attachment, over the main window.
func (d *Desktop) SaveDialog() SaveDialog { return dialogSaver{d} }

type dialogSaver struct{ d *Desktop }

func (s dialogSaver) SaveFile(_ context.Context, name string) (string, error) {
	path, err := s.d.app.Dialog.SaveFile().
		SetFilename(name).
		CanCreateDirectories(true).
		AttachToWindow(s.d.window).
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("save dialog: %w", err)
	}
	return path, nil
}

// PickFolder opens the native picker of one folder: a folder constraint
// of a permission rule (ADR 0079). It returns "" when the user cancels.
func (d *Desktop) PickFolder() (string, error) {
	path, err := d.app.Dialog.OpenFile().
		CanChooseFiles(false).CanChooseDirectories(true).CanCreateDirectories(true).
		AttachToWindow(d.window).
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("folder picker: %w", err)
	}
	return path, nil
}

// PickFilesAndFolders opens the native picker of files and folders, several
// at once; nothing when the user cancels.
func (d *Desktop) PickFilesAndFolders() ([]string, error) {
	paths, err := d.app.Dialog.OpenFile().
		CanChooseFiles(true).CanChooseDirectories(true).
		AttachToWindow(d.window).
		PromptForMultipleSelection()
	if err != nil {
		return nil, fmt.Errorf("picker: %w", err)
	}
	return paths, nil
}
