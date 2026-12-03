package main

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/ports"
)

func TestPageRulesWaitForTheSettings(t *testing.T) {
	rules := &pageRules{config: yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))}
	if err := rules.Save(ports.Settings{}); err == nil {
		t.Fatal("saved before the settings exist")
	}
	var saved []ports.Settings
	rules.saveWith(func(settings ports.Settings) error { saved = append(saved, settings); return nil })
	if err := rules.Save(ports.Settings{Language: "fr"}); err != nil || len(saved) != 1 {
		t.Fatalf("%v %+v", err, saved)
	}
	if rules.Current().Language != "" {
		t.Errorf("current %+v", rules.Current())
	}
}

func TestSettingsSeeTheKindsOfArtifactFetch(t *testing.T) {
	fetch := &pageFetch{}
	kinds := withPageFetchKinds(func() map[string][]string { return nil }, fetch)
	if got := kinds(); got != nil {
		t.Errorf("before the core: %v", got)
	}
	env := commandtest.NewEnv(t, command.Deps{})
	wrapped, err := env.Core.Wrap(artifact.NewFetch(artifact.FetchDeps{}))
	if err != nil {
		t.Fatal(err)
	}
	fetch.command = wrapped
	got := kinds()
	if !slices.Equal(got[artifact.FetchName], []string{"domains"}) {
		t.Errorf("kinds %v", got)
	}
}
