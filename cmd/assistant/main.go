// Command assistant est la racine de composition : elle assemble les ports,
// les adaptateurs et les modules. C'est le seul package autorisé à le faire.
package main

import (
	"context"
	"errors"
	"log"

	"github.com/easycraft/kleia"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
)

func main() {
	ctx := context.Background()
	dirs, err := appdirs.Default()
	if err != nil {
		log.Fatal(err)
	}
	config := yamlconfig.New(dirs.ConfigFile())
	// An invalid file starts the application in safe mode: the settings show
	// the problems, nothing is fatal.
	var invalid *yamlconfig.InvalidError
	if _, err := config.Load(ctx); err != nil && !errors.As(err, &invalid) {
		log.Fatal(err)
	}

	desktop, err := wails.NewDesktop(kleia.Frontend, wails.Services{
		Preferences: wails.NewPreferencesService(config),
	})
	if err != nil {
		log.Fatal(err)
	}
	if err := desktop.Run(); err != nil {
		log.Fatal(err)
	}
}
