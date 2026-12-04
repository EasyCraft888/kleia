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
// changes them (F7-12): its "don't ask again" changes them through the
// settings service once it exists (wails.UpdateSettings), read and saved
// under the settings' own lock, the policy applied at once.
type pageRules struct {
	config *yamlconfig.Store
	mu     sync.Mutex
	update func(func(*ports.Settings) error) error
}

// updateWith sets what changes the settings, known once the settings
// service is built.
func (rules *pageRules) updateWith(update func(func(*ports.Settings) error) error) {
	rules.mu.Lock()
	defer rules.mu.Unlock()
	rules.update = update
}

// Current implements wails.SettingsUpdater.
func (rules *pageRules) Current() ports.Settings { return rules.config.Current() }

// Update implements wails.SettingsUpdater.
func (rules *pageRules) Update(change func(*ports.Settings) error) error {
	rules.mu.Lock()
	update := rules.update
	rules.mu.Unlock()
	if update == nil {
		return errors.New("settings: not ready")
	}
	return update(change)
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
