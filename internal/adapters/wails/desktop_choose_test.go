package wails

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestChooseZipBeforeRunReturnsNoPath(t *testing.T) {
	app := application.New(application.Options{Name: AppName})
	desktop := &Desktop{app: app, window: app.Window.New()}
	path, err := desktop.ChooseZip()
	if err != nil || path != "" {
		t.Fatalf("path %q err %v", path, err)
	}
}

func TestBindRegistersThePluginService(t *testing.T) {
	t.Parallel()
	app := application.New(application.Options{Name: AppName})
	desktop := &Desktop{app: app, window: app.Window.New()}
	desktop.Bind(Services{Plugins: NewPluginService(nil, nil, func() (string, error) { return "", nil }, nil)})
}
