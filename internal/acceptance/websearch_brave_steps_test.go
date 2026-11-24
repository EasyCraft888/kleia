package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"
)

// Brave Search provider steps (E9-8): the web search module of the E9-2
// world with Brave Search chosen in its settings. The Brave adapter reads
// its key from the world's vault and replays its cassettes through the
// same transport as the other providers.

// braveTestdata holds the recorded Brave Search responses.
const braveTestdata = "../modules/websearch/brave/testdata"

func initWebSearchBrave(sc *godog.ScenarioContext) {
	step(sc, `^the Brave Search API replays the response "([^"]+)"$`, func(file string) {
		webSearch.transport.cassette = filepath.Join(braveTestdata, file)
	})
	step(sc, `^the user enabled the web search module in the settings with Brave Search and the API key "([^"]+)"$`,
		func(ctx context.Context, key string) error {
			return enableWebSearch(ctx, `{"provider":"brave","brave_api_key":`+quote(key)+`}`)
		})
	step(sc, `^the user enabled the web search module in the settings with Brave Search and no API key$`,
		func(ctx context.Context) error {
			return enableWebSearch(ctx, `{"provider":"brave"}`)
		})

	step(sc, `^the settings page of the web search module offers the provider "([^"]+)"$`,
		func(ctx context.Context, name string) error {
			w, err := moduleWorld()
			if err != nil {
				return err
			}
			for _, m := range w.settings.Modules(ctx) {
				if m.ID != webSearchModuleID {
					continue
				}
				var cfg struct {
					Provider string `json:"provider"`
				}
				if err := json.Unmarshal(m.Config, &cfg); err != nil {
					return fmt.Errorf("module config %s: %w", m.Config, err)
				}
				if cfg.Provider != name {
					return fmt.Errorf("the page offers the provider %q, want %q", cfg.Provider, name)
				}
				return nil
			}
			return fmt.Errorf("no settings page for the module %s", webSearchModuleID)
		})
	step(sc, `^Brave Search received the query "([^"]*)" for (\d+) results, with the key "([^"]+)" in a header and not in the address$`,
		func(text string, n int, key string) error {
			r, err := webSearch.lastRequest()
			if err != nil {
				return err
			}
			if r.method != http.MethodGet || r.host != "api.search.brave.com" || r.path != "/res/v1/web/search" {
				return fmt.Errorf("request %s %s%s, want GET api.search.brave.com/res/v1/web/search", r.method, r.host, r.path)
			}
			if r.query.Get("q") != text || r.query.Get("count") != fmt.Sprint(n) {
				return fmt.Errorf("query %v, want q=%q and count=%d", r.query, text, n)
			}
			if got := r.header.Get("X-Subscription-Token"); got != key {
				return fmt.Errorf("X-Subscription-Token %q, want the key", got)
			}
			if strings.Contains(r.query.Encode(), key) {
				return fmt.Errorf("the key is in the address: %v", r.query)
			}
			return nil
		})
}
