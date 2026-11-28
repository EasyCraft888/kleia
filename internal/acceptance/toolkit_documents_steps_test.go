package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/ports"
)

// Kleia toolkit document steps (E38-5, E45-3): the module "kleia_toolkit",
// reached through its seam (toolkit_documents_seam_test.go), asked for the
// text of a document through the router of the settings, on the document
// analysis world. The module reaches the scenario's toolkit gateway, the
// real one on an in-memory listener at the toolkit's address, whose
// docling-serve is the fake of the docling steps and whose pandoc-server
// is the fake of the EPUB steps. No network.

// toolkitWorld is the toolkit part of the document analysis world.
type toolkitWorld struct {
	fake   *doclingFake
	pandoc *fakeBookToolkit
	jobs   *gatewayJobs
	// gw is the gateway at the toolkit's address, started when the router
	// is built; nil before, or when nothing answers there.
	gw *fakeGateway
	// endpoint is the toolkit of the settings.
	endpoint ports.ToolkitSettings
	// consented: the user consented to the module "kleia_toolkit".
	consented bool
	// down: no gateway of the scenario's is started at the toolkit's
	// address (nothing answers there, or an old gateway does).
	down bool
	// old is the old gateway at the toolkit's address (E45-6); nil: none.
	old *oldToolkit
	// key is the key the gateway requires; "" for none (E45-2).
	key string
	// secrets is Kleia's keychain.
	secrets *mutableSecrets
	// options bound Kleia's job flow.
	options toolkitgrpc.JobOptions
	client  *toolkitgrpc.Client
	// background are the reads still running, cancelled after the scenario.
	background []context.CancelFunc
}

// newToolkitWorld is a toolkit on this machine: its gateway's docling-serve
// and pandoc-server, Kleia's client retrying within milliseconds.
func newToolkitWorld() (*toolkitWorld, error) {
	jobs, err := newGatewayJobs()
	if err != nil {
		return nil, err
	}
	t := &toolkitWorld{fake: newDoclingFake(), pandoc: newFakePandoc(), jobs: jobs, secrets: &mutableSecrets{values: map[ports.SecretRef]string{}},
		options: toolkitgrpc.JobOptions{Silence: 10 * time.Second, Backoff: 5 * time.Millisecond, MaxBackoff: 50 * time.Millisecond}}
	jobs.docling, jobs.pandoc = t.fake.srv.URL, t.pandoc.server.URL
	return t, nil
}

// gateway starts, once, the gateway at the toolkit's address, unless
// nothing answers there.
func (t *toolkitWorld) gateway() error {
	if t.gw != nil || t.down {
		return nil
	}
	u, err := url.Parse(t.endpoint.BaseURL())
	if err != nil {
		return fmt.Errorf("toolkit address: %w", err)
	}
	addr := u.Host
	if u.Port() == "" {
		port := "80"
		if u.Scheme == "https" {
			port = "443"
		}
		addr = net.JoinHostPort(u.Hostname(), port)
	}
	t.gw, err = startJobsGateway(addr, t.jobs, t.key)
	return err
}

// close stops what the toolkit runs.
func (t *toolkitWorld) close() {
	for _, cancel := range t.background {
		cancel()
	}
	if t.old != nil {
		t.old.stop()
	}
	if t.gw != nil {
		t.gw.Close()
	} else {
		t.jobs.close()
	}
	t.fake.srv.Close()
	t.pandoc.close()
}

// calls are the calls the gateway received, by their short names
// ("Uploads/Begin"); none when it never started.
func (t *toolkitWorld) calls() []gatewayCall {
	if t.gw == nil {
		return nil
	}
	return t.gw.received()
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
	if err := w.toolkit.gateway(); err != nil {
		return nil, err
	}
	if w.toolkit.client == nil {
		w.toolkit.client = toolkitgrpc.New(toolkitgrpc.Options{Dialer: gatewayDialer, Jobs: w.toolkit.options, Secrets: w.toolkit.secrets})
	}
	return toolkitRouter(s, w.toolkit.client, modules)
}

// toolkitDocumentSteps are the steps of the toolkit's document module, on
// the document analysis world.
func toolkitDocumentSteps(sc *godog.ScenarioContext, world func() *docWorld) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w := world(); w != nil && w.toolkit != nil {
			w.toolkit.close()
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
	step(sc, `^the Kleia toolkit runs on this machine$`, func() error {
		t, err := newToolkitWorld()
		if err != nil {
			return err
		}
		world().toolkit = t
		return nil
	})
	step(sc, `^the toolkit waits at most (\d+) seconds? for docling-serve's answer$`, func(seconds int) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		t.jobs.doclingTimeout = time.Duration(seconds) * time.Second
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
		t.down = true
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
	step(sc, `^the toolkit's docling-serve received (\d+) requests? at "([^"]+)", through the gateway at "([^"]+)", without credential$`, func(n int, path, host string) error {
		t, err := toolkit()
		if err != nil {
			return err
		}
		got := t.fake.received()
		if len(got) != n {
			return fmt.Errorf("docling-serve received %d requests, want %d", len(got), n)
		}
		for i, r := range got {
			if r.method != http.MethodPost || r.path != path {
				return fmt.Errorf("request %d: %s %s, want POST %s", i+1, r.method, r.path, path)
			}
			if r.apiKey != "" {
				return fmt.Errorf("request %d carried the API key %q, want none", i+1, r.apiKey)
			}
		}
		if t.gw == nil || t.gw.addr != host {
			return fmt.Errorf("no gateway was reached at %s", host)
		}
		calls := t.calls()
		if len(calls) == 0 {
			return fmt.Errorf("the gateway at %s received no call", host)
		}
		return withoutCredential(calls)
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
			return fmt.Errorf("docling-serve received %d requests", len(got))
		}
		if calls := t.calls(); len(calls) > 0 {
			return fmt.Errorf("the gateway received %d calls", len(calls))
		}
		return nil
	})

	toolkitJobSteps(sc, world, toolkit)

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
