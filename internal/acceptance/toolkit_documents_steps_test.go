package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/ports"
)

// Kleia toolkit document steps (E38-5): the module "kleia_toolkit",
// reached through its seam (toolkit_documents_seam_test.go), asked for the
// text of a document through the router of the settings, on the document
// analysis world. The toolkit is the fake docling-serve of the docling
// steps; the scenarios' network delivers every request to it, whatever the
// host of the toolkit URL. No network.

// toolkitWorld is the toolkit part of the document analysis world.
type toolkitWorld struct {
	fake *doclingFake
	// endpoint is the toolkit of the settings.
	endpoint ports.ToolkitSettings
	// consented: the user consented to the module "kleia_toolkit".
	consented bool
	// target is the address every request is delivered to.
	target  string
	timeout time.Duration
}

// client is the HTTP client of the toolkit module: every request goes to
// the target, whatever its host.
func (t *toolkitWorld) client() *http.Client {
	target := t.target
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", target)
		},
	}}
}

// toolkitDocumentRouter is the router of the scenario when it holds the
// module "kleia_toolkit": the real module, the other modules fakes.
func (w *docWorld) toolkitDocumentRouter() (ports.TextExtractor, error) {
	modules := make([]sceneModule, 0, len(w.order))
	for _, id := range w.order {
		if id == ports.KleiaToolkit {
			continue
		}
		modules = append(modules, w.modules[id])
	}
	var s ports.Settings
	s.Toolkit = w.toolkit.endpoint
	s.Documents.Routes = map[ports.DocumentType][]string{}
	for t, ids := range w.table {
		s.Documents.Routes[ports.DocumentType(t)] = ids
	}
	if w.toolkit.consented {
		s.Documents.ConsentedAt = map[string]time.Time{ports.KleiaToolkit: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)}
	}
	return toolkitRouter(s, toolkitRig{client: w.toolkit.client(), timeout: w.toolkit.timeout}, modules)
}

// toolkitDocumentSteps are the steps of the toolkit's document module, on
// the document analysis world.
func toolkitDocumentSteps(sc *godog.ScenarioContext, world func() *docWorld) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w := world(); w != nil && w.toolkit != nil {
			w.toolkit.fake.srv.Close()
		}
		return ctx, nil
	})
	toolkit := func() (*toolkitWorld, error) {
		w := world()
		if w.toolkit == nil {
			return nil, errors.New("no Kleia toolkit in the scenario")
		}
		return w.toolkit, nil
	}

	// The endpoint.
	step(sc, `^the Kleia toolkit runs on this machine$`, func() {
		fake := newDoclingFake()
		world().toolkit = &toolkitWorld{fake: fake, target: fake.srv.Listener.Addr().String()}
	})
	step(sc, `^the toolkit waits at most (\d+) seconds? for an answer$`, func(seconds int) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.timeout = time.Duration(seconds) * time.Second
		return nil
	})
	step(sc, `^the toolkit endpoint is at "([^"]+)", (trusted|not trusted)$`, func(url, trust string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.endpoint = ports.ToolkitSettings{URL: url, Trusted: trust == "trusted"}
		return nil
	})
	step(sc, `^the user (consented|did not consent) to the module "kleia_toolkit"$`, func(consent string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.consented = consent == "consented"
		return nil
	})
	step(sc, `^nothing answers at the toolkit's address$`, func() error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		addr, err := closedAddress()
		if err != nil {
			return err
		}
		t.target = addr
		return nil
	})
	step(sc, `^the toolkit answers "([^"]+)"$`, func(answer string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		if answer != doclingSilence {
			if _, err := os.Stat(filepath.Join(doclingCassettes, answer+".cassette")); err != nil {
				return fmt.Errorf("no cassette %q: %w", answer, err)
			}
		}
		t.fake.answers = append(t.fake.answers, answer)
		return nil
	})

	// What the toolkit received.
	step(sc, `^the toolkit received (\d+) requests? at "([^"]+)" on "([^"]+)", with no API key$`, func(n int, path, host string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		got := t.fake.received()
		if len(got) != n {
			return fmt.Errorf("the toolkit received %d requests, want %d", len(got), n)
		}
		for i, r := range got {
			if r.method != http.MethodPost || r.path != path || r.host != host {
				return fmt.Errorf("request %d: %s %s on %s, want POST %s on %s", i+1, r.method, r.path, r.host, path, host)
			}
			if r.apiKey != "" {
				return fmt.Errorf("request %d carried the API key %q, want none", i+1, r.apiKey)
			}
		}
		return nil
	})
	only := func() (doclingRequest, error) {
		t, err := toolkit()
		if err != nil {
			return doclingRequest{}, err
		}
		got := t.fake.received()
		if len(got) != 1 {
			return doclingRequest{}, fmt.Errorf("the toolkit received %d requests, want 1", len(got))
		}
		return got[0], nil
	}
	step(sc, `^the request to the toolkit carried the bytes of "([^"]+)" as they are, as a "([^"]+)" file, asking for Markdown with OCR$`, func(name, ext string) error {
		r, err := only()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(testDocuments, name))
		if err != nil {
			return err
		}
		return conversionRequest(r, data, name, ext)
	})
	step(sc, `^the request to the toolkit carried a "([^"]+)" file, asking for Markdown with OCR$`, func(ext string) error {
		r, err := only()
		if err != nil {
			return err
		}
		return conversionRequest(r, nil, "the document", ext)
	})
	step(sc, `^nothing reached the toolkit$`, func() error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		if !world().read {
			return errors.New("no document was read")
		}
		if got := t.fake.received(); len(got) > 0 {
			return fmt.Errorf("the toolkit received %d requests", len(got))
		}
		return nil
	})

	// The consent rule.
	step(sc, `^the module "kleia_toolkit" is (remote|not remote)$`, func(where string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		if want, got := where == "remote", toolkitRemote(t.endpoint); got != want {
			return fmt.Errorf("the module kleia_toolkit is remote: %t, want %t", got, want)
		}
		return nil
	})
}
