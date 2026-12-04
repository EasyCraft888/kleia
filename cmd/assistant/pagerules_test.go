package main

import (
	"context"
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
	french := func(settings *ports.Settings) error { settings.Language = "fr"; return nil }
	if err := rules.Update(french); err == nil {
		t.Fatal("saved before the settings exist")
	}
	var saved []ports.Settings
	rules.updateWith(func(change func(*ports.Settings) error) error {
		settings := ports.Settings{}
		if err := change(&settings); err != nil {
			return err
		}
		saved = append(saved, settings)
		return nil
	})
	if err := rules.Update(french); err != nil || len(saved) != 1 || saved[0].Language != "fr" {
		t.Fatalf("%v %+v", err, saved)
	}
	if rules.Current().Language != "" {
		t.Errorf("current %+v", rules.Current())
	}
}

func TestPagesDecideOnTheCoresPolicy(t *testing.T) {
	fetch := &pageFetch{}
	if _, err := fetch.Policy(context.Background(), "c1"); err == nil {
		t.Error("a policy before the core")
	}
	env := commandtest.NewEnv(t, command.Deps{})
	fetch.core = env.Core
	got, err := fetch.Policy(context.Background(), "")
	if err != nil || got != env.Core.Policy() {
		t.Errorf("policy %v, %v", got, err)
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
