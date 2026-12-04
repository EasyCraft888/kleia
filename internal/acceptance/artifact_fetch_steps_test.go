package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/netguard"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the brokered request of a page (F7-5, ADR 0088, "A page reads
// data through a brokered request"), in the world of the web page artifact:
// the viewer's bound methods of wails.ArtifactService, artifact.fetch
// wrapped by the real security core, the user's permission rules in the
// real YAML settings store, whose saves the core follows as the composition
// root's does (F7-12). The network is the test's: netguard's client checks every address
// as in production, and only the name lookup and the wire under the check
// are the scenario's, so a site "on the internet" is an httptest server and
// nothing leaves the machine.

// artifactFetchTool is the Command of a page's request (artifact.FetchName).
const artifactFetchTool = "artifact.fetch"

// siteAddress is the public address the scenario's site names resolve to:
// TEST-NET-3 (RFC 5737), public for the check, routed to the site by dial.
var siteAddress = netip.MustParseAddr("203.0.113.10")

// siteAnswer is what the site answers on a path.
type siteAnswer struct {
	body        string
	contentType string
	redirect    string
	slow        bool
}

// siteRequest is what the site received of a request.
type siteRequest struct {
	method, path, authorization, cookie string
}

// brokeredWorld is the network and the viewer of a scenario.
type brokeredWorld struct {
	mu       sync.Mutex
	answers  map[string]siteAnswer
	received []siteRequest
	cookie   string
	site     *httptest.Server
	// machine is a service on the machine: no request may reach it.
	machine *httptest.Server
	reached atomic.Bool
	// names are the scenario's name resolution, beyond the site's names.
	names map[string]netip.Addr
	// config holds the user's settings, their permission rules included
	// (created on first use, see settings); timeout shortens a request's
	// time for the test (0: artifact.FetchTimeout).
	config  *ruleSettings
	timeout time.Duration
	core    *command.Core
	service *wails.ArtifactService
	// session is the viewer's current opening, result the page's last
	// answer, approveErr the outcome of the user's last approval, saveErr
	// that of the user's last save in Settings › Permissions.
	session    wails.ArtifactSession
	result     wails.ArtifactFetchResult
	approveErr error
	saveErr    error
}

func newBrokeredWorld() *brokeredWorld {
	world := &brokeredWorld{answers: map[string]siteAnswer{}, names: map[string]netip.Addr{}}
	world.site = httptest.NewServer(http.HandlerFunc(world.serveSite))
	world.machine = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		world.reached.Store(true)
		_, _ = writer.Write([]byte("internal"))
	}))
	return world
}

func (world *brokeredWorld) close() {
	world.site.Close()
	world.machine.Close()
}

func (world *brokeredWorld) serveSite(writer http.ResponseWriter, request *http.Request) {
	world.mu.Lock()
	world.received = append(world.received, siteRequest{
		method: request.Method, path: request.URL.Path,
		authorization: request.Header.Get("Authorization"), cookie: request.Header.Get("Cookie"),
	})
	answer, ok := world.answers[request.URL.Path]
	cookie := world.cookie
	world.mu.Unlock()
	if cookie != "" {
		writer.Header().Set("Set-Cookie", cookie+"; Path=/")
	}
	switch {
	case !ok:
		http.NotFound(writer, request)
	case answer.redirect != "":
		http.Redirect(writer, request, answer.redirect, http.StatusFound)
	case answer.slow:
		select {
		case <-request.Context().Done():
		case <-time.After(5 * time.Second):
		}
	default:
		writer.Header().Set("Content-Type", answer.contentType)
		_, _ = writer.Write([]byte(answer.body))
	}
}

func (world *brokeredWorld) answer(path string, answer siteAnswer) {
	world.mu.Lock()
	defer world.mu.Unlock()
	world.answers[path] = answer
}

func (world *brokeredWorld) requests() []siteRequest {
	world.mu.Lock()
	defer world.mu.Unlock()
	return slices.Clone(world.received)
}

// lookup is the scenario's name resolution: the site's names are public,
// the names a scenario gives resolve where it says; any other is unknown.
func (world *brokeredWorld) lookup(_ context.Context, host string) ([]netip.Addr, error) {
	if address, ok := world.names[host]; ok {
		return []netip.Addr{address}, nil
	}
	if strings.HasSuffix(host, ".example.com") || strings.HasSuffix(host, ".github.io") {
		return []netip.Addr{siteAddress}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

// dial is the wire under netguard's check: the site's address reaches the
// site, any other the service on the machine, which marks it reached.
func (world *brokeredWorld) dial(ctx context.Context, network, address string) (net.Conn, error) {
	target := world.machine.Listener.Addr().String()
	if host, _, err := net.SplitHostPort(address); err == nil && host == siteAddress.String() {
		target = world.site.Listener.Addr().String()
	}
	var dialer net.Dialer
	return dialer.DialContext(ctx, network, target)
}

// open builds the viewer's service once, as the composition root does,
// then opens a viewing session of the page.
func (world *brokeredWorld) open(ctx context.Context, pages *artifactWorld, name string) error {
	if world.service == nil {
		service, err := world.newService(pages)
		if err != nil {
			return err
		}
		world.service = service
	}
	session, err := world.service.OpenSession(ctx, filepath.Join(pages.artifacts, name))
	if err != nil {
		return fmt.Errorf("opening %s: %w", name, err)
	}
	world.session = session
	return nil
}

func (world *brokeredWorld) newService(pages *artifactWorld) (*wails.ArtifactService, error) {
	config := world.settings(pages)
	rules, err := policy.WithDefaults(config.Current().Permissions, artifact.Defaults()...)
	if err != nil {
		return nil, err
	}
	core, err := command.NewCore(command.Deps{
		Policy: rules, Approver: pages.approver, Journal: pages.journal,
		Permissions: pages.permissions, Grants: pages.grants,
	})
	if err != nil {
		return nil, err
	}
	world.core = core
	client := netguard.NewClient(netguard.Config{Lookup: world.lookup, Dial: world.dial})
	fetch, err := core.Wrap(artifact.NewFetch(artifact.FetchDeps{Client: client, Timeout: world.timeout}))
	if err != nil {
		return nil, err
	}
	return wails.NewArtifactService(wails.ArtifactDeps{
		Settings:      config.Current,
		SettingsStore: config,
		Policy:        core.PolicyFor,
		Protected:     pages.app.Protected(),
		Records:       pages.store,
		Fetch:         fetch,
	}), nil
}

// settings are the user's settings the viewer reads and saves its rules
// to: the page world's settings, with the permission rules of a real YAML
// settings store, the store Settings › Permissions saves to. A save is
// applied to the core, as the composition root applies it.
func (world *brokeredWorld) settings(pages *artifactWorld) *ruleSettings {
	if world.config == nil {
		world.config = &ruleSettings{
			store: yamlconfig.New(filepath.Join(pages.root, "config.yaml")),
			pages: pages,
			applied: func(settings ports.Settings) error {
				if world.core == nil {
					return nil
				}
				rules, err := policy.WithDefaults(settings.Permissions, artifact.Defaults()...)
				if err != nil {
					return err
				}
				world.core.SetPolicy(rules)
				return nil
			},
		}
	}
	return world.config
}

// saveRule adds a rule to the user's permission rules, as a save in
// Settings › Permissions does.
func (world *brokeredWorld) saveRule(pages *artifactWorld, rule ports.PermissionRule) error {
	config := world.settings(pages)
	current := config.Current()
	current.Permissions = append(current.Permissions, rule)
	return config.Save(current)
}

// ruleSettings is wails.SettingsStore and wails.SettingsUpdater over the
// scenario's settings: the permission rules live in the YAML store,
// everything else in the page world's settings. Its saves hold one lock,
// as the settings service's do.
type ruleSettings struct {
	store   *yamlconfig.Store
	pages   *artifactWorld
	applied func(ports.Settings) error
	mu      sync.Mutex
}

// Update implements wails.SettingsUpdater.
func (config *ruleSettings) Update(change func(*ports.Settings) error) error {
	config.mu.Lock()
	defer config.mu.Unlock()
	settings := config.Current()
	if err := change(&settings); err != nil {
		return err
	}
	return config.save(settings)
}

func (config *ruleSettings) Current() ports.Settings {
	current := config.pages.settings.Clone()
	current.Permissions = config.store.Current().Permissions
	return current
}

func (config *ruleSettings) Save(settings ports.Settings) error {
	config.mu.Lock()
	defer config.mu.Unlock()
	return config.save(settings)
}

func (config *ruleSettings) save(settings ports.Settings) error {
	stored := config.store.Current()
	stored.Permissions = ports.ClonePermissions(settings.Permissions)
	if err := config.store.Save(stored); err != nil {
		return err
	}
	return config.applied(stored)
}

// saved are the user's permission rules as config.yaml holds them, read
// back from the file.
func (config *ruleSettings) saved(ctx context.Context) ([]ports.PermissionRule, error) {
	settings, err := yamlconfig.New(config.store.Path()).Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading config.yaml back: %w", err)
	}
	return settings.Permissions, nil
}

func (world *brokeredWorld) read(ctx context.Context, address string) wails.ArtifactFetchResult {
	world.result = world.service.Fetch(ctx, world.session.ID, address)
	return world.result
}

func fetchSucceeded(result wails.ArtifactFetchResult) error {
	if !result.OK {
		return fmt.Errorf("the page was refused: %+v", result)
	}
	return nil
}

func fetchRefused(result wails.ArtifactFetchResult, code, ask string) error {
	if result.OK || result.Error != code || result.Ask != ask {
		return fmt.Errorf("the page received %+v, want the error %q asking about %q", result, code, ask)
	}
	return nil
}

func initBrokeredRequest(sc *godog.ScenarioContext, current func() *artifactWorld) {
	var world *brokeredWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		world = newBrokeredWorld()
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if world != nil {
			world.close()
		}
		return ctx, nil
	})
	initApprovedDomains(sc, current, func() *brokeredWorld { return world })

	// The network.
	step(sc, `^the site "[^"]+" answers "([^"]+)" with `+artifactQuoted+` as "([^"]+)"$`, func(path, double, single, contentType string) {
		world.answer(path, siteAnswer{body: artifactText(double, single), contentType: contentType})
	})
	step(sc, `^the site "[^"]+" sets the cookie "([^"]+)"$`, func(cookie string) {
		world.mu.Lock()
		defer world.mu.Unlock()
		world.cookie = cookie
	})
	step(sc, `^the site "[^"]+" answers "([^"]+)" with 5 MiB and one byte$`, func(path string) error {
		if artifact.FetchMaxBytes != 5<<20 {
			return fmt.Errorf("a response is capped at %d bytes, want 5 MiB", artifact.FetchMaxBytes)
		}
		world.answer(path, siteAnswer{body: strings.Repeat("a", artifact.FetchMaxBytes+1), contentType: "text/csv"})
		return nil
	})
	step(sc, `^the site "[^"]+" answers "([^"]+)" only after the 20 seconds a request is allowed$`, func(path string) error {
		if artifact.FetchTimeout != 20*time.Second {
			return fmt.Errorf("a request is allowed %s, want 20s", artifact.FetchTimeout)
		}
		// The site never answers in time; the test does not wait 20 s.
		world.timeout = 200 * time.Millisecond
		world.answer(path, siteAnswer{slow: true})
		return nil
	})
	step(sc, `^a service on the machine answers "[^"]+"$`, func() {
		// Every address but the site's reaches it: see dial.
	})
	step(sc, `^"([^"]+)" on "[^"]+" redirects to "([^"]+)"$`, func(path, location string) {
		world.answer(path, siteAnswer{redirect: location})
	})
	step(sc, `^the name "([^"]+)" resolves to "([^"]+)"$`, func(name, address string) error {
		parsed, err := netip.ParseAddr(address)
		if err != nil {
			return err
		}
		world.names[name] = parsed
		return nil
	})

	// The pages and the user's rules.
	step(sc, `^the user's rule for "([^"]+)" is (forbidden|confirm)$`, func(pattern, level string) error {
		return world.saveRule(current(), ports.PermissionRule{Pattern: pattern, Level: ports.PermissionLevel(level)})
	})
	step(sc, `^the page "([^"]+)" (made in a contaminated conversation|edited outside Kleia since it was made|Kleia keeps no record of)$`,
		func(ctx context.Context, name, origin string) error {
			pages := current()
			switch origin {
			case "made in a contaminated conversation":
				pages.conversation = "chat-2"
				pages.contaminated = true
			case "Kleia keeps no record of":
				return writeFile(filepath.Join(pages.artifacts, name), "<p>Feed</p>")
			}
			if err := pages.createPage(ctx, name, "<p>Feed</p>"); err != nil {
				return err
			}
			if _, err := pages.succeeded(); err != nil {
				return err
			}
			if origin == "edited outside Kleia since it was made" {
				return writeFile(filepath.Join(pages.artifacts, name), "<p>Feed, edited</p>")
			}
			return nil
		})
	step(sc, `^the model since rewrote the page "([^"]+)" with "([^"]*)"$`, func(ctx context.Context, name, content string) error {
		pages := current()
		if err := pages.change(ctx, name, map[string]any{"content": content}); err != nil {
			return err
		}
		_, err := pages.succeeded()
		return err
	})

	// The viewer and the user's answers.
	step(sc, `^the user opened "([^"]+)" in the viewer(?: again)?$`, func(ctx context.Context, name string) error {
		return world.open(ctx, current(), name)
	})
	step(sc, `^the user allowed "([^"]+)" this time$`, func(ctx context.Context, host string) error {
		return world.service.ApproveDomain(ctx, world.session.ID, host, wails.ApprovalOnce)
	})

	// The page's requests.
	step(sc, `^the page read "([^"]+)"(?: (\d+) times)?$`, func(ctx context.Context, address, times string) error {
		count := 1
		if times != "" {
			var err error
			if count, err = strconv.Atoi(times); err != nil {
				return err
			}
		}
		for range count {
			if err := fetchSucceeded(world.read(ctx, address)); err != nil {
				return err
			}
		}
		return nil
	})
	step(sc, `^the page reads "([^"]+)"$`, func(ctx context.Context, address string) {
		world.read(ctx, address)
	})

	// What the page received.
	step(sc, `^the page receives (\d+) "([^"]+)" with `+artifactQuoted+`$`, func(status int, contentType, double, single string) error {
		result := world.result
		if err := fetchSucceeded(result); err != nil {
			return err
		}
		if result.Status != status || result.ContentType != contentType || result.Body != artifactText(double, single) || result.Encoding != "" {
			return fmt.Errorf("the page received %+v", result)
		}
		return nil
	})
	step(sc, `^the page is refused with "([^"]+)"(?:, the viewer asking the user about "([^"]+)")?$`, func(code, host string) error {
		return fetchRefused(world.result, code, host)
	})

	// What the network saw.
	step(sc, `^the site received (\d+) GETs? of "([^"]+)", with no Authorization nor Cookie header$`, func(count int, path string) error {
		received := world.requests()
		if len(received) != count {
			return fmt.Errorf("the site received %d requests, want %d: %+v", len(received), count, received)
		}
		for _, request := range received {
			if request.method != http.MethodGet || request.path != path || request.authorization != "" || request.cookie != "" {
				return fmt.Errorf("the site received %+v", request)
			}
		}
		return nil
	})
	step(sc, `^the site received nothing$`, func() error {
		if received := world.requests(); len(received) > 0 {
			return fmt.Errorf("the site received %+v", received)
		}
		return nil
	})
	step(sc, `^the service on the machine was never reached$`, func() error {
		if world.reached.Load() {
			return errors.New("a request reached the service on the machine")
		}
		return nil
	})

	// The core.
	step(sc, `^the journal keeps for "([^"]+)", in the conversation "([^"]+)", the host "([^"]+)", the status (\d+) and the size (\d+)$`,
		func(tool, conversation, host, status, size string) error {
			var kept []ports.JournalEntry
			for _, entry := range current().journal.Entries() {
				if entry.Tool == tool {
					kept = append(kept, entry)
				}
			}
			if len(kept) != 1 {
				return fmt.Errorf("the journal keeps %d calls of %s: %+v", len(kept), tool, kept)
			}
			entry := kept[0]
			if string(entry.Conversation) != conversation {
				return fmt.Errorf("the call is journaled in %q, want %q", entry.Conversation, conversation)
			}
			for key, value := range map[string]string{"host": host, "status": status, "size": size} {
				if entry.Facts[key] != value {
					return fmt.Errorf("fact %s = %q, want %q (facts %v)", key, entry.Facts[key], value, entry.Facts)
				}
			}
			return nil
		})
	step(sc, `^the thread asked the user nothing about the request$`, func() error {
		for _, request := range current().approver.Requests() {
			if request.Tool == artifactFetchTool {
				return fmt.Errorf("the thread asked the user to confirm %s: %+v", request.Tool, request)
			}
		}
		return nil
	})

	// The origin.
	step(sc, `^the viewer was told the page is of (\w+) origin$`, func(kind string) error {
		if world.session.Origin != kind {
			return fmt.Errorf("the viewer was told the origin %q, want %q (approval: %w)", world.session.Origin, kind, world.approveErr)
		}
		return nil
	})
}
