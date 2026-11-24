package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/websearch"
)

// SearXNG provider steps (E9-6): the web search module of the E9-2 world,
// with the provider and the instance's address saved in its settings. The
// SearXNG adapter replays its cassettes through the same transport as
// Tavily's, so the provider-independent steps apply to both.

// searxngTestdata holds the recorded SearXNG responses.
const searxngTestdata = "../modules/websearch/searxng/testdata"

func initWebSearchSearXNG(sc *godog.ScenarioContext) {
	var refused error // the last save the settings refused

	step(sc, `^the SearXNG instance replays the response "([^"]+)"$`, func(file string) {
		webSearch.transport.cassette = filepath.Join(searxngTestdata, file)
	})
	step(sc, `^the user enabled the web search module in the settings with SearXNG at "([^"]+)"$`,
		func(ctx context.Context, base string) error {
			return enableWebSearch(ctx, searxngConfig(base))
		})
	step(sc, `^the user enabled the web search module in the settings with SearXNG and no address$`,
		func(ctx context.Context) error {
			return enableWebSearch(ctx, `{"provider":"searxng"}`)
		})
	step(sc, `^the user switches the web search provider to SearXNG at "([^"]+)"$`,
		func(ctx context.Context, base string) error {
			return enableWebSearch(ctx, searxngConfig(base))
		})
	step(sc, `^the user saves the web search module with SearXNG at "([^"]*)"$`,
		func(ctx context.Context, base string) error {
			refused = enableWebSearch(ctx, searxngConfig(base))
			if refused == nil {
				return errors.New("the settings saved it")
			}
			return nil
		})

	step(sc, `^the SearXNG instance at "([^"]+)" received the query "([^"]*)" in JSON format, with no API key$`,
		func(host, text string) error {
			r, err := webSearch.lastRequest()
			if err != nil {
				return err
			}
			if r.method != http.MethodGet || r.host != host || r.path != "/search" {
				return fmt.Errorf("request %s %s%s, want GET %s/search", r.method, r.host, r.path, host)
			}
			if r.query.Get("q") != text || r.query.Get("format") != "json" {
				return fmt.Errorf("query %v, want q=%q and format=json", r.query, text)
			}
			if auth := r.header.Get("Authorization"); auth != "" {
				return fmt.Errorf("an Authorization header was sent: %q", auth)
			}
			return nil
		})
	step(sc, `^the settings hold the web search provider "([^"]+)" at "([^"]+)"$`, func(name, base string) error {
		w, err := moduleWorld()
		if err != nil {
			return err
		}
		cfg := websearch.ParseConfig(w.store.Current().Modules[webSearchModuleID].Config)
		if cfg.Provider != name || cfg.SearXNGURL != base {
			return fmt.Errorf("settings hold %+v, want %s at %s", cfg, name, base)
		}
		return nil
	})
	step(sc, `^the settings refuse the field "([^"]+)"$`, func(field string) error {
		c, ok := errcode.As(refused)
		if !ok || c.Code != errcode.SettingsInvalidConfig {
			return fmt.Errorf("refusal %w, want %s", refused, errcode.SettingsInvalidConfig)
		}
		for _, f := range c.Fields {
			if f.InstancePath == "/"+field {
				return nil
			}
		}
		return fmt.Errorf("refused fields %+v, want /%s", c.Fields, field)
	})
}

func searxngConfig(base string) string {
	b, _ := json.Marshal(map[string]string{"provider": websearch.ProviderSearXNG, "searxng_url": base})
	return string(b)
}
