package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
)

// listingPaths are the requests that list a server's models: Ollama's tags,
// LM Studio's models and the OpenAI-compatible list. Nothing else may be
// asked by a connection test.
var listingPaths = []string{"GET /api/tags", "GET /api/v0/models", "GET /v1/models"}

// testResultInFile matches what a connection test would write to the
// configuration file.
var testResultInFile = regexp.MustCompile(`(?i)tested|last_?test`)

// initConnectionTest drives the connection test of a model provider (F1-4)
// through the settings service, on the real catalog and configuration file,
// against fake servers on this computer.
func initConnectionTest(sc *godog.ScenarioContext, world func() *providerModelsWorld) {
	step(sc, `^an OpenAI-compatible server offering "([^"]+)" to the key "([^"]+)" only$`, func(model, key string) {
		w := world()
		list := fmt.Sprintf(`{"data":[{"id":%q},{"id":"text-embedding-3-small"}]}`, model)
		w.compatible = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			w.asked.add("compatible", r)
			if r.Header.Get("Authorization") != "Bearer "+key {
				rw.WriteHeader(http.StatusUnauthorized)
				_, _ = rw.Write([]byte(`{"error":{"message":"Incorrect API key provided.","type":"invalid_request_error","code":"invalid_api_key"}}`))
				return
			}
			if r.URL.Path != "/v1/models" {
				http.NotFound(rw, r)
				return
			}
			_, _ = rw.Write([]byte(list))
		}))
	})
	step(sc, `^"([^"]+)" answers at that server with (?:the key "([^"]+)"|no key)$`, func(id, key string) error {
		w := world()
		if err := w.service.SaveProviderURL(id, w.compatible.URL+"/v1"); err != nil {
			return err
		}
		if key != "" {
			// The key is scenery: saving it through the service would test it.
			w.secrets[providerKeyRef(id)] = key
		}
		return nil
	})
	step(sc, `^"([^"]+)" has the ticked models "([^"]+)"$`, func(id, models string) error {
		return world().service.SaveProviderModels(id, strings.Split(models, ", "))
	})
	step(sc, `^the connection to "([^"]+)" was tested$`, func(id string) error {
		w := world()
		if _, err := w.service.TestProvider(context.Background(), id); err != nil {
			return err
		}
		w.askedBefore = len(w.asked.of("ollama"))
		// The scenery holds only if the settings show that test.
		_, err := lastTest(w, id)
		return err
	})
	step(sc, `^the key of "([^"]+)" was removed$`, func(id string) error {
		w := world()
		if err := w.service.RemoveProviderKey(context.Background(), id); err != nil {
			return err
		}
		if _, ok := w.secrets[providerKeyRef(id)]; ok {
			return fmt.Errorf("the keychain still holds the key of %s", id)
		}
		return nil
	})

	step(sc, `^the user tests the connection to "([^"]+)"$`, func(id string) {
		w := world()
		w.testStart = time.Now()
		w.test, w.failure = w.service.TestProvider(context.Background(), id)
		w.testEnd = time.Now()
	})
	step(sc, `^the user saves the key "([^"]+)" for the provider "([^"]+)"$`, func(key, id string) {
		w := world()
		w.test, w.failure = w.service.SaveProviderKey(context.Background(), id, key)
	})
	step(sc, `^the user moves "([^"]+)" to the address of the OpenAI-compatible server$`, func(id string) error {
		w := world()
		return w.service.SaveProviderURL(id, w.compatible.URL+"/v1")
	})
	step(sc, `^the user removes the key of "([^"]+)"$`, func(id string) {
		w := world()
		w.failure = w.service.RemoveProviderKey(context.Background(), id)
	})
	step(sc, `^the application starts again on the same configuration file$`, func() error {
		w := world()
		w.store = yamlconfig.New(w.store.Path())
		if _, err := w.store.Load(context.Background()); err != nil {
			return err
		}
		w.models = catalog.New(w.store.Current, w.secrets)
		w.service = wails.WithModelLister(wails.NewSettingsService(w.store, w.secrets, nil, nil), w.models)
		return nil
	})

	step(sc, `^the test passes with the models "([^"]+)"$`, func(models string) error {
		w := world()
		return passing(w.test, w.failure, models)
	})
	step(sc, `^the save returns a passing test with the models "([^"]+)"$`, func(models string) error {
		w := world()
		return passing(w.test, w.failure, models)
	})
	step(sc, `^the test fails with "([^"]+)"$`, func(want string) error {
		w := world()
		return failing(w.test, w.failure, want)
	})
	step(sc, `^the save returns a failed test with "([^"]+)"$`, func(want string) error {
		w := world()
		return failing(w.test, w.failure, want)
	})
	step(sc, `^the test lists the models "([^"]*)"$`, func(models string) error {
		w := world()
		if !slices.Equal(w.test.Models, splitModels(models)) {
			return fmt.Errorf("the test lists %q, expected %q", w.test.Models, splitModels(models))
		}
		return nil
	})
	step(sc, `^the Ollama server was only asked for its models$`, func() error {
		asked := world().asked.of("ollama")
		if len(asked) == 0 {
			return errors.New("the Ollama server was asked nothing")
		}
		for _, request := range asked {
			if !slices.Contains(listingPaths, request) {
				return fmt.Errorf("the Ollama server was asked %q, beyond its models: %q", request, asked)
			}
		}
		return nil
	})
	step(sc, `^the Ollama server was not asked again$`, func() error {
		w := world()
		if asked := w.asked.of("ollama"); len(asked) != w.askedBefore {
			return fmt.Errorf("the Ollama server received %d requests after the test: %q", len(asked)-w.askedBefore, asked[w.askedBefore:])
		}
		return nil
	})
	step(sc, `^the OpenAI-compatible server was not asked$`, func() error {
		if asked := world().asked.of("compatible"); len(asked) != 0 {
			return fmt.Errorf("the server was asked %q", asked)
		}
		return nil
	})
	step(sc, `^the settings show a passing last test of "([^"]+)" with the models "([^"]+)"(, run during the test)?$`, func(id, models, during string) error {
		w := world()
		last, err := lastTest(w, id)
		if err != nil {
			return err
		}
		if err := passing(*last, nil, models); err != nil {
			return err
		}
		testedAt, err := time.Parse(time.RFC3339, last.TestedAt)
		if err != nil {
			return fmt.Errorf("the time of the last test %q is not RFC 3339: %w", last.TestedAt, err)
		}
		if during != "" && (testedAt.Before(w.testStart.Truncate(time.Second)) || testedAt.After(w.testEnd)) {
			return fmt.Errorf("the last test ran at %s, outside the test [%s, %s]", testedAt, w.testStart, w.testEnd)
		}
		return nil
	})
	step(sc, `^the settings show a failed last test of "([^"]+)" with "([^"]+)"$`, func(id, want string) error {
		last, err := lastTest(world(), id)
		if err != nil {
			return err
		}
		return failing(*last, nil, want)
	})
	step(sc, `^the settings show no last test of "([^"]+)"$`, func(id string) error {
		view, err := providerView(world(), id)
		if err != nil {
			return err
		}
		if view.LastTest != nil {
			return fmt.Errorf("the settings show the last test %+v", *view.LastTest)
		}
		return nil
	})
	step(sc, `^the keychain holds "([^"]+)" for "([^"]+)"$`, func(key, id string) error {
		if got := world().secrets[providerKeyRef(id)]; got != key {
			return fmt.Errorf("the keychain holds %q for %s", got, id)
		}
		return nil
	})
	step(sc, `^the keychain holds no key for "([^"]+)"$`, func(id string) error {
		w := world()
		if w.failure != nil {
			return fmt.Errorf("the removal failed: %w", w.failure)
		}
		if got, ok := w.secrets[providerKeyRef(id)]; ok {
			return fmt.Errorf("the keychain still holds %q for %s", got, id)
		}
		return nil
	})
	step(sc, `^the settings show no key for "([^"]+)"$`, func(id string) error {
		view, err := providerView(world(), id)
		if err != nil {
			return err
		}
		if view.KeyMasked != "" {
			return fmt.Errorf("the settings show the key %q", view.KeyMasked)
		}
		return nil
	})
	step(sc, `^the settings keep the ticked models "([^"]+)" for "([^"]+)"$`, func(models, id string) error {
		view, err := providerView(world(), id)
		if err != nil {
			return err
		}
		if !slices.Equal(view.Models, splitModels(models)) {
			return fmt.Errorf("the settings tick %q", view.Models)
		}
		return nil
	})
	step(sc, `^the removal succeeds$`, func() error {
		if err := world().failure; err != nil {
			coded := wails.Classify(err)
			return fmt.Errorf("the removal failed with %s", failureText(string(coded.Code), coded.Params))
		}
		return nil
	})
	step(sc, `^the configuration file holds no test result$`, func() error {
		data, err := os.ReadFile(world().store.Path())
		if err != nil {
			return err
		}
		if testResultInFile.Match(data) {
			return fmt.Errorf("the configuration file holds a test result:\n%s", data)
		}
		return nil
	})
}

// providerKeyRef is the keychain reference of a known provider's key.
func providerKeyRef(id string) ports.SecretRef {
	return ports.SecretRef("provider/" + id)
}

// splitModels reads "a, b" as a list; "" is no model.
func splitModels(models string) []string {
	if models == "" {
		return nil
	}
	return strings.Split(models, ", ")
}

// passing checks a passing test listing exactly the given models.
func passing(test wails.ProviderTestView, err error, models string) error {
	if err != nil {
		return fmt.Errorf("the test returned the error %w", err)
	}
	if !test.OK || test.Error != nil {
		return fmt.Errorf("the test failed: %+v %+v", test, test.Error)
	}
	if !slices.Equal(test.Models, splitModels(models)) {
		return fmt.Errorf("the test lists %q, expected %q", test.Models, models)
	}
	return nil
}

// failing checks a failed test whose cause reaches the interface as want
// ("model.unauthorized provider=openai"): a result, never a returned error.
func failing(test wails.ProviderTestView, err error, want string) error {
	if err != nil {
		coded := wails.Classify(err)
		return fmt.Errorf("the test returned the error %s instead of a result", failureText(string(coded.Code), coded.Params))
	}
	if test.OK {
		return fmt.Errorf("the test passed: %+v", test)
	}
	if test.Error == nil {
		return fmt.Errorf("the test failed without a cause: %+v", test)
	}
	if got := failureText(string(test.Error.Code), test.Error.Params); got != want {
		return fmt.Errorf("the test fails with %q, expected %q", got, want)
	}
	if _, err := time.Parse(time.RFC3339, test.TestedAt); err != nil {
		return fmt.Errorf("the time of the test %q is not RFC 3339: %w", test.TestedAt, err)
	}
	return nil
}

// providerView is the card of a provider in the settings.
func providerView(w *providerModelsWorld, id string) (wails.ProviderView, error) {
	for _, view := range w.service.Get(context.Background()).Providers {
		if view.ID == id {
			return view, nil
		}
	}
	return wails.ProviderView{}, fmt.Errorf("no provider %q in the settings", id)
}

// lastTest is the last connection test the settings show for a provider.
func lastTest(w *providerModelsWorld, id string) (*wails.ProviderTestView, error) {
	view, err := providerView(w, id)
	if err != nil {
		return nil, err
	}
	if view.LastTest == nil {
		return nil, fmt.Errorf("the settings show no last test of %q", id)
	}
	return view.LastTest, nil
}
