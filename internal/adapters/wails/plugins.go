package wails

import (
	"context"
	"sort"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/installer"
	"github.com/easycraft/kleia/internal/plugins/manifest"
	"github.com/easycraft/kleia/internal/ports"
)

// InstalledPlugin is one plugin stored in the settings.
type InstalledPlugin struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

// PluginPreview is what the install dialog shows before the user decides.
type PluginPreview struct {
	ID          string   `json:"id"`
	Class       string   `json:"class"`
	Accepted    bool     `json:"accepted"`
	Tools       []string `json:"tools"`
	ModuleTools []string `json:"moduleTools"`
	// Dependencies are the plugins this one depends on (ADR 0074).
	Dependencies []PluginDependency `json:"dependencies"`
	// DependencyTools are the dependencies' tools the plugin may call.
	DependencyTools []string `json:"dependencyTools"`
}

// PluginDependency is one plugin a plugin depends on: its id and the
// version range it needs.
type PluginDependency struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// PluginService is the install screen: preview, accept, cancel, and the
// list of plugins kept in the settings. It does not start every enabled
// plugin when the application opens.
type PluginService struct {
	store   SettingsStore
	install *installer.Service
	choose  func() (string, error)
	applied func(ports.Settings)
}

// NewPluginService creates the service. choose asks for one archive path;
// an empty path means the user dismissed the dialog. applied is called
// with the settings saved by Accept.
func NewPluginService(store SettingsStore, install *installer.Service, choose func() (string, error), applied func(ports.Settings)) *PluginService {
	if applied == nil {
		applied = func(ports.Settings) {}
	}
	return &PluginService{store: store, install: install, choose: choose, applied: applied}
}

// List returns the installed plugins, ordered by id.
func (s *PluginService) List() []InstalledPlugin {
	cur := s.store.Current()
	ids := make([]string, 0, len(cur.Plugins))
	for id := range cur.Plugins {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]InstalledPlugin, 0, len(ids))
	for _, id := range ids {
		out = append(out, InstalledPlugin{ID: id, Enabled: cur.Plugins[id].Enabled})
	}
	return out
}

// Preview asks for a zip and returns the installer's preview. A dismissed
// dialog returns an empty id and does not read a file.
func (s *PluginService) Preview(ctx context.Context) (PluginPreview, error) {
	path, err := s.choose()
	if err != nil {
		return PluginPreview{}, fail(err)
	}
	if path == "" {
		return PluginPreview{}, nil
	}
	got, err := s.install.Preview(ctx, path, s.store.Current())
	if err != nil {
		return PluginPreview{}, fail(err)
	}
	return PluginPreview{
		ID:              got.ID,
		Class:           got.Class,
		Accepted:        got.Accepted,
		Tools:           copyStrings(got.Tools),
		ModuleTools:     copyStrings(got.ModuleTools),
		Dependencies:    dependenciesOf(got.Dependencies),
		DependencyTools: copyStrings(got.DependencyTools),
	}, nil
}

// Accept installs the previewed archive and saves the settings.
func (s *PluginService) Accept(ctx context.Context) error {
	next, err := s.install.Accept(ctx, s.store.Current())
	if err != nil {
		return fail(err)
	}
	if err := s.store.Save(next); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	s.applied(next)
	return nil
}

// Cancel drops the preview and registers nothing.
func (s *PluginService) Cancel() error {
	if err := s.install.Cancel(); err != nil {
		return fail(err)
	}
	return nil
}

func dependenciesOf(in []manifest.Dependency) []PluginDependency {
	out := make([]PluginDependency, len(in))
	for i, dep := range in {
		out[i] = PluginDependency{ID: dep.ID, Version: dep.Version}
	}
	return out
}

func copyStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	return append([]string(nil), in...)
}
