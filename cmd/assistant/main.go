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
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
)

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
	desktop.Bind(wails.Services{
		Preferences:   wails.NewPreferencesService(config),
		Conversations: wails.NewConversationService(store, desktop.Emit),
	})
	if err := desktop.Run(); err != nil {
		return fmt.Errorf("run: %w", err)
	}
	return nil
}
