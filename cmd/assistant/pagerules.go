package main

import (
	"errors"
	"sync"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/ports"
)

// pageRules are the user's settings as the viewer of a page reads and
// changes them (F7-12): its "don't ask again" saves a rule through the
// settings service once it exists (wails.SaveSettings), under the settings'
// own lock, the policy applied at once.
type pageRules struct {
	config *yamlconfig.Store
	mu     sync.Mutex
	save   func(ports.Settings) error
}

// saveWith sets what saves the settings, known once the settings service
// is built.
func (rules *pageRules) saveWith(save func(ports.Settings) error) {
	rules.mu.Lock()
	defer rules.mu.Unlock()
	rules.save = save
}

// Current implements wails.SettingsStore.
func (rules *pageRules) Current() ports.Settings { return rules.config.Current() }

// Save implements wails.SettingsStore.
func (rules *pageRules) Save(settings ports.Settings) error {
	rules.mu.Lock()
	save := rules.save
	rules.mu.Unlock()
	if save == nil {
		return errors.New("settings: not ready")
	}
	return save(settings)
}

// withPageFetchKinds adds to the kinds of the registered tools those of
// artifact.fetch, never registered (ADR 0088): Settings › Permissions
// shows and checks its domains like any kind of constraint (F7-12).
func withPageFetchKinds(kinds func() map[string][]string, fetch *pageFetch) wails.ToolKinds {
	return func() map[string][]string {
		out := kinds()
		if fetch.command == nil {
			return out
		}
		if out == nil {
			out = map[string][]string{}
		}
		declared := []string{}
		for _, kind := range fetch.command.TargetKinds() {
			declared = append(declared, string(kind))
		}
		out[artifact.FetchName] = declared
		return out
	}
}
