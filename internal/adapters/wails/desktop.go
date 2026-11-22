package wails

import (
	"fmt"
	"io/fs"
	"log/slog"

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

// NewDesktop crée l'application, la fenêtre principale et l'icône de la barre
// système. frontend doit contenir le build du frontend (index.html à la racine).
// The services are bound afterwards with Bind.
// logger receives the Wails system messages: the composition root passes the
// application logger, which honours the logs switch of incognito (E15-4).
func NewDesktop(frontend fs.FS, logger *slog.Logger) (*Desktop, error) {
	dist, err := fs.Sub(frontend, "frontend/dist")
	if err != nil {
		return nil, fmt.Errorf("ressources du frontend : %w", err)
	}

	app := application.New(application.Options{
		Name:        AppName,
		Description: "Assistant de bureau",
		Logger:      logger,
		// A failed call carries an error code, never Go error text (E7-12).
		MarshalError: MarshalError,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(dist),
		},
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
