package wails

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestChooseZipBeforeRunReturnsNoPath(t *testing.T) {
	app := application.New(application.Options{Name: AppName})
	desk := &Desktop{app: app, window: app.Window.New()}
	path, err := desk.ChooseZip()
	if err != nil || path != "" {
		t.Fatalf("path %q err %v", path, err)
	}
}

func TestBindRegistersThePluginService(t *testing.T) {
	t.Parallel()
	app := application.New(application.Options{Name: AppName})
	desk := &Desktop{app: app, window: app.Window.New()}
	desk.Bind(Services{Plugins: NewPluginService(nil, nil, func() (string, error) { return "", nil }, nil)})
}
