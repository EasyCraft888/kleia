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

	"github.com/easycraft/kleia/internal/ports"
)

// AppName is the display name of the application.
const AppName = "Kleia"

// Desktop groups the Wails application, its main window and its icon
// in the system tray.
type Desktop struct {
	app    *application.App
	window *application.WebviewWindow
	tray   *application.SystemTray
	// gate is closed while Kleia is locked: no event reaches the window,
	// no dropped file is taken (ADR 0042).
	gate Gate
}

// open tells whether the window may receive something now.
func (d *Desktop) open() bool { return d.gate == nil || d.gate() == nil }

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
	// Schedules is the schedules screen (E22-2).
	Schedules *SchedulesService
	Notes     *NotesService
	MCP       *MCPService
	Knowledge *KnowledgeService
	Skills    *SkillsService
	Incognito *IncognitoService
	Plugins   *PluginService
	// Speech offers the speech model of the local transcription (E17-13).
	Speech *SpeechModelService
	// Dictation transcribes what the composer recorded (E17-14).
	Dictation *DictationService
	// Lock is the local lock (ADR 0042): the only service that answers
	// while Kleia is locked, and the gate of every other one.
	Lock *LockService
}

// Bind binds the services to the frontend. It is called once, before Run.
func (d *Desktop) Bind(s Services) {
	for _, service := range s.Bound() {
		d.app.RegisterService(service)
	}
}

// Bound is the services Bind registers, the nil ones left out, each with
// the error marshaller of the boundary (bindable). Every service but the
// lock service is gated by the lock (ADR 0042).
func (s Services) Bound() []application.Service {
	gate := s.Lock.gate()
	var list []application.Service
	list = appendGated(list, s.Preferences, gate)
	list = appendGated(list, s.Conversations, gate)
	list = appendGated(list, s.Chat, gate)
	list = appendGated(list, s.Models, gate)
	list = appendGated(list, s.Approvals, gate)
	list = appendGated(list, s.Notifications, gate)
	list = appendGated(list, s.Settings, gate)
	list = appendGated(list, s.Questions, gate)
	list = appendGated(list, s.Costs, gate)
	list = appendGated(list, s.Memory, gate)
	list = appendGated(list, s.WebSearch, gate)
	list = appendGated(list, s.Files, gate)
	list = appendGated(list, s.Tasks, gate)
	list = appendGated(list, s.Schedules, gate)
	list = appendGated(list, s.Notes, gate)
	list = appendGated(list, s.MCP, gate)
	list = appendGated(list, s.Knowledge, gate)
	list = appendGated(list, s.Incognito, gate)
	list = appendGated(list, s.Skills, gate)
	list = appendGated(list, s.Email, gate)
	list = appendGated(list, s.Plugins, gate)
	list = appendGated(list, s.Speech, gate)
	list = appendGated(list, s.Dictation, gate)
	if s.Lock != nil {
		list = append(list, bindable(s.Lock))
	}
	return list
}

// appendGated appends instance to list, gated and bound with bindable,
// unless nil.
func appendGated[T any, P gatedService[T]](list []application.Service, instance P, gate Gate) []application.Service {
	if instance == nil {
		return list
	}
	instance.setGate(gate)
	return append(list, bindable[T](instance))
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

// Emit sends an event without data to the frontend; nothing while locked.
func (d *Desktop) Emit(name string) {
	if !d.open() {
		return
	}
	d.app.Event.Emit(name)
}

// EmitData sends an event with data to the frontend; nothing while locked.
func (d *Desktop) EmitData(name string, data any) {
	if !d.open() {
		return
	}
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
	// Lock closes the window while Kleia is locked: events dropped, the
	// attachment route not found, dropped files ignored (ADR 0042); nil:
	// never closed.
	Lock ports.Lock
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
	gate := LockGate(opts.Lock)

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
			Middleware: AssetMiddleware(opts.Attachments, gate),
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

	d := &Desktop{app: app, window: window, gate: gate}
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

// WindowHandle is the native handle of the main window (the HWND on
// Windows, the NSWindow on macOS); 0 before the window exists.
func (d *Desktop) WindowHandle() uintptr {
	return uintptr(d.window.NativeWindow())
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
// Files dropped while Kleia is locked are ignored.
func (d *Desktop) FileDrops() FileDrops { return windowDrops{d.window, d.gate} }

type windowDrops struct {
	window *application.WebviewWindow
	gate   Gate
}

func (w windowDrops) OnFilesDropped(listen func(FileDrop)) {
	deliver := gatedDrops(w.gate, listen)
	w.window.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		ctx := e.Context()
		drop := FileDrop{Paths: ctx.DroppedFiles()}
		if target := ctx.DropTargetDetails(); target != nil {
			drop.Target = target.Attributes[DropTargetAttribute]
		}
		deliver(drop)
	})
}

// gatedDrops hands a drop to listen only while gate is open (ADR 0042): a
// file dropped while Kleia is locked is ignored. A nil gate is always open.
func gatedDrops(gate Gate, listen func(FileDrop)) func(FileDrop) {
	return func(drop FileDrop) {
		if gate != nil && gate() != nil {
			return
		}
		listen(drop)
	}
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
