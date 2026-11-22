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

// AppName est le nom affiché de l'application.
const AppName = "Kleia"

// Desktop regroupe l'application Wails, sa fenêtre principale et son icône
// dans la barre système.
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
	Skills        *SkillsService
	Incognito     *IncognitoService
	Plugins       *PluginService
	// Speech offers the speech model of the local transcription (E17-13).
	Speech *SpeechModelService
	// Dictation transcribes what the composer recorded (E17-14).
	Dictation *DictationService
}

// Bind binds the services to the frontend. It is called once, before Run.
func (d *Desktop) Bind(s Services) {
	if s.Preferences != nil {
		d.app.RegisterService(application.NewService(s.Preferences))
	}
	if s.Conversations != nil {
		d.app.RegisterService(application.NewService(s.Conversations))
	}
	if s.Chat != nil {
		d.app.RegisterService(application.NewService(s.Chat))
	}
	if s.Models != nil {
		d.app.RegisterService(application.NewService(s.Models))
	}
	if s.Approvals != nil {
		d.app.RegisterService(application.NewService(s.Approvals))
	}
	if s.Notifications != nil {
		d.app.RegisterService(application.NewService(s.Notifications))
	}
	if s.Settings != nil {
		d.app.RegisterService(application.NewService(s.Settings))
	}
	if s.Questions != nil {
		d.app.RegisterService(application.NewService(s.Questions))
	}
	if s.Costs != nil {
		d.app.RegisterService(application.NewService(s.Costs))
	}
	if s.Memory != nil {
		d.app.RegisterService(application.NewService(s.Memory))
	}
	if s.WebSearch != nil {
		d.app.RegisterService(application.NewService(s.WebSearch))
	}
	if s.Files != nil {
		d.app.RegisterService(application.NewService(s.Files))
	}
	if s.Tasks != nil {
		d.app.RegisterService(application.NewService(s.Tasks))
	}
	if s.Notes != nil {
		d.app.RegisterService(application.NewService(s.Notes))
	}
	if s.MCP != nil {
		d.app.RegisterService(application.NewService(s.MCP))
	}
	if s.Knowledge != nil {
		d.app.RegisterService(application.NewService(s.Knowledge))
	}
	if s.Incognito != nil {
		d.app.RegisterService(application.NewService(s.Incognito))
	}
	if s.Skills != nil {
		d.app.RegisterService(application.NewService(s.Skills))
	}
	if s.Email != nil {
		d.app.RegisterService(application.NewService(s.Email))
	}
	if s.Plugins != nil {
		d.app.RegisterService(application.NewService(s.Plugins))
	}
	if s.Speech != nil {
		d.app.RegisterService(application.NewService(s.Speech))
	}
	if s.Dictation != nil {
		d.app.RegisterService(application.NewService(s.Dictation))
	}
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

// NewDesktop crée l'application, la fenêtre principale et l'icône de la barre
// système. frontend doit contenir le build du frontend (index.html à la racine).
// The services are bound afterwards with Bind.
// opts.Logger receives the Wails system messages: the composition root passes the
// application logger, which honours the logs switch of incognito (E15-4).
func NewDesktop(frontend fs.FS, opts DesktopOptions) (*Desktop, error) {
	dist, err := fs.Sub(frontend, "frontend/dist")
	if err != nil {
		return nil, fmt.Errorf("ressources du frontend : %w", err)
	}

	app := application.New(application.Options{
		Name:        AppName,
		Description: "Assistant de bureau",
		Logger:      opts.Logger,
		// A failed call carries an error code, never Go error text (E7-12).
		MarshalError: MarshalError,
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(dist),
			Middleware: AssetMiddleware(opts.Attachments),
		},
		OnShutdown: opts.OnShutdown,
		Mac: application.MacOptions{
			// L'application reste active dans la barre système quand la fenêtre est masquée.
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

	// Fermer la fenêtre la masque : l'application reste dans la barre système.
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

// ToggleWindow affiche la fenêtre principale si elle est masquée, et la masque sinon.
func (d *Desktop) ToggleWindow() {
	if d.window.IsVisible() {
		d.window.Hide()
		return
	}
	d.window.Show().Focus()
}

// Run lance la boucle d'événements et bloque jusqu'à la fermeture de l'application.
func (d *Desktop) Run() error {
	if err := d.app.Run(); err != nil {
		return fmt.Errorf("exécution de l'application : %w", err)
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
