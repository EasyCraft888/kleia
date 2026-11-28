package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The Kleia toolkit's API key steps (E45-2, ADR 0084), on the world of the
// toolkit settings (toolkitSettingsWorld): the section's service writes the
// key to an in-memory keychain (mutableSecrets), the desktop's gateway
// client reads it there, and the fake gateways require a key or none
// (startKeyedGateway).

// toolkitKeys are the keychain entries under the toolkit's prefix
// (ports.ToolkitKeyRefPrefix): one per host a key is saved for.
func toolkitKeys(v *mutableSecrets) map[ports.SecretRef]string {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := map[ports.SecretRef]string{}
	for ref, value := range v.values {
		if strings.HasPrefix(string(ref), ports.ToolkitKeyRefPrefix) {
			out[ref] = value
		}
	}
	return out
}

// dialLog records the addresses the toolkit client dialled, then reaches
// the fake gateway there.
type dialLog struct {
	mu    sync.Mutex
	addrs []string
}

func (d *dialLog) dial(ctx context.Context, addr string) (net.Conn, error) {
	d.mu.Lock()
	d.addrs = append(d.addrs, addr)
	d.mu.Unlock()
	return gatewayDialer(ctx, addr)
}

func (d *dialLog) all() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.addrs)
}

func initToolkitKey(sc *godog.ScenarioContext) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if tsx != nil && tsx.second != nil {
			tsx.second.Close()
			tsx.second = nil
		}
		return ctx, nil
	})
	world := func() (*toolkitSettingsWorld, error) {
		if tsx == nil {
			return nil, errors.New("no toolkit settings: the Background declares them")
		}
		return tsx, nil
	}
	edit := func(change func(*ports.Settings)) error {
		w, err := world()
		if err != nil {
			return err
		}
		s := w.store.Current()
		change(&s)
		return w.store.Save(s)
	}

	step(sc, `^a fake Kleia gateway requiring (?:the key "([^"]+)"|no key) is the toolkit address, serving vectors of (\d+) values$`, func(key string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.fake, err = startKeyedGateway(fakeUpstream(dims), key); err != nil {
			return err
		}
		return edit(func(s *ports.Settings) { s.Toolkit = ports.ToolkitSettings{URL: w.fake.url} })
	})
	step(sc, `^a second fake Kleia gateway, requiring no key, serves vectors of (\d+) values$`, func(dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.second, err = startGateway(fakeUpstream(dims))
		return err
	})
	step(sc, `^the semantic search embeds with the toolkit, with (\d+) dimensions$`, func(dims int) error {
		return edit(func(s *ports.Settings) {
			s.Knowledge.Embedder = ports.KnowledgeEmbedder{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, Dimensions: dims}
		})
	})

	step(sc, `^the user saves the toolkit key "([^"]+)" for the toolkit address$`, func(key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		t := w.store.Current().Toolkit
		w.err = w.toolkit.Set(wails.ToolkitChoiceView{URL: t.URL, Trusted: t.Trusted, APIKey: key})
		return w.err
	})
	step(sc, `^the user clears the toolkit key$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		t := w.store.Current().Toolkit
		return w.toolkit.Set(wails.ToolkitChoiceView{URL: t.URL, Trusted: t.Trusted, ClearKey: true})
	})
	step(sc, `^the user saves the address of the second gateway, not trusted, without consenting$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.toolkit.Set(wails.ToolkitChoiceView{URL: w.second.url})
	})
	step(sc, `^the user saves the toolkit address "([^"]+)", (trusted|not trusted), with the key "([^"]+)"$`, func(url, trust, key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.err = w.toolkit.Set(wails.ToolkitChoiceView{URL: url, Trusted: trust == "trusted", APIKey: key})
		return nil
	})

	step(sc, `^the configuration file is edited by hand to bind the toolkit key "([^"]+)" to "([^"]+)"$`, func(key, url string) error {
		w, err := world()
		if err != nil {
			return err
		}
		ref := ports.ToolkitKeyRef(url)
		w.secrets.set(ref, key)
		return edit(func(s *ports.Settings) { s.Toolkit.APIKey, s.Toolkit.APIKeyFor = ref, url })
	})
	step(sc, `^the configuration file is edited by hand to move the toolkit to "([^"]+)", trusted, with the key "([^"]+)" bound to it$`, func(url, key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		ref := ports.ToolkitKeyRef(url)
		w.secrets.set(ref, key)
		return edit(func(s *ports.Settings) {
			s.Toolkit = ports.ToolkitSettings{URL: url, Trusted: true, APIKey: ref, APIKeyFor: url}
		})
	})

	// The reference named is the toolkit's prefix: the file holds the
	// reference of the bound host under it (ports.ToolkitKeyRef).
	step(sc, `^the configuration file holds the toolkit key "([^"]+)", bound to (?:"([^"]+)"|the gateway's address)$`, func(ctx context.Context, prefix, url string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if url == "" {
			url = w.fake.url
		}
		s, err := toolkitReload(ctx)
		if err != nil {
			return err
		}
		ref := s.Toolkit.APIKey
		if !strings.HasPrefix(string(ref), prefix+"/") || ref != ports.ToolkitKeyRef(url) || s.Toolkit.APIKeyFor != url {
			return fmt.Errorf("the file holds %+v (save: %s)", s.Toolkit, described(w.err))
		}
		return nil
	})
	step(sc, `^the configuration file holds no toolkit key$`, func(ctx context.Context) error {
		s, err := toolkitReload(ctx)
		if err != nil {
			return err
		}
		if s.Toolkit.APIKey != "" || s.Toolkit.APIKeyFor != "" {
			return fmt.Errorf("the file holds %+v", s.Toolkit)
		}
		return nil
	})
	step(sc, `^the keychain holds "([^"]+)" for the toolkit$`, func(ctx context.Context, key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		ref := ports.ToolkitKeyRef(w.store.Current().Toolkit.BaseURL())
		if got, err := w.secrets.Get(ctx, ref); err != nil || got != key {
			return fmt.Errorf("the keychain holds %q: %w", got, err)
		}
		return nil
	})
	step(sc, `^the keychain holds no toolkit key$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if keys := toolkitKeys(w.secrets); len(keys) != 0 {
			return fmt.Errorf("the keychain still holds toolkit keys under %v", slices.Collect(maps.Keys(keys)))
		}
		return nil
	})
	step(sc, `^the toolkit section shows (a|no) saved key$`, func(which string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if got := w.toolkit.View().HasKey; got != (which == "a") {
			return fmt.Errorf("the section shows a key: %v", got)
		}
		return nil
	})

	step(sc, `^Kleia embeds a text through the embedder of the settings$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		e, err := embedder.Select(w.store.Current(), nil, nil, w.client.Embedder)
		if err != nil {
			return err
		}
		_, w.embedded = e.Embed(ctx, ports.EmbedDocument, []string{"Quarterly budget review"})
		return nil
	})
	step(sc, `^the embedding succeeds$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.embedded != nil {
			return fmt.Errorf("the embedding failed: %s", described(w.embedded))
		}
		return nil
	})
	step(sc, `^the embedding fails with the code "([^"]+)" for "([^"]+)"$`, func(code, id string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if c, ok := errcode.As(w.embedded); !ok || string(c.Code) != code || c.Params["id"] != id {
			return fmt.Errorf("the embedding answered %s, want %s {id: %s}", described(w.embedded), code, id)
		}
		return nil
	})
	step(sc, `^every Embed call the gateway received carried "([^"]+)"$`, func(auth string) error {
		w, err := world()
		if err != nil {
			return err
		}
		calls := w.fake.embedCalls()
		if len(calls) == 0 {
			return errors.New("the gateway received no Embed call")
		}
		for _, c := range calls {
			if got := c.md.Get("authorization"); !slices.Equal(got, []string{auth}) {
				return fmt.Errorf("an Embed call carried %v", got)
			}
		}
		return nil
	})
	step(sc, `^the (second )?gateway received Embed calls, without credential$`, func(second string) error {
		w, err := world()
		if err != nil {
			return err
		}
		g := w.fake
		if second != "" {
			g = w.second
		}
		calls := g.embedCalls()
		if len(calls) == 0 {
			return errors.New("the gateway received no Embed call")
		}
		return withoutCredential(calls)
	})
	step(sc, `^the gateway's embeddings upstream received nothing$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.fake.upstream.mu.Lock()
		defer w.fake.upstream.mu.Unlock()
		if n := len(w.fake.upstream.requests); n != 0 {
			return fmt.Errorf("the upstream received %d requests", n)
		}
		return nil
	})
	step(sc, `^the toolkit client dialled nothing$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if dialled := w.dialled.all(); len(dialled) != 0 {
			return fmt.Errorf("the client dialled %v", dialled)
		}
		return nil
	})
	step(sc, `^the toolkit state is "(unreachable|unauthorized|ready)"$`, func(state string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.health.State != state {
			return fmt.Errorf("the state is %q", w.health.State)
		}
		return nil
	})
}
