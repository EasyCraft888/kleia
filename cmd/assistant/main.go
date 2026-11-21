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
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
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
	tracker, err := cost.NewTracker(store, config.Current)
	if err != nil {
		return fmt.Errorf("costs: %w", err)
	}
	models := catalog.New(config.Current, keyring.New())
	sessions, err := session.New(session.Deps{
		Store:  store,
		Models: models,
		Usage:  tracker,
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
		Chat:          wails.NewChatService(sessions, store),
		Models:        wails.NewModelService(sessions, models, tracker, config.Current),
	})
	if err := desktop.Run(); err != nil {
		return fmt.Errorf("run: %w", err)
	}
	return nil
}
