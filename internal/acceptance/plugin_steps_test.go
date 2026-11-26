package acceptance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/errcode"
	pluginmanifest "github.com/easycraft/kleia/internal/plugins/manifest"
	"github.com/easycraft/kleia/internal/ports"
)

// pluginWorld builds a plugin archive in memory and opens it. The bytes stored
// as bin/plugin.wasm are not a module: the format check does not compile it.
type pluginWorld struct {
	id           string
	version      string
	description  string
	author       string
	typ          string
	capabilities []string
	domains      []string
	moduleTools  []string
	schema       string
	labels       map[string]string
	dependencies []pluginDependency
	exports      map[string]string
	modulePath   string
	moduleBody   []byte
	extra        map[string][]byte
	omitYAML     bool
	host         pluginmanifest.Host
	got          pluginmanifest.Manifest
	openErr      error
}

func (w *pluginWorld) baseline() {
	*w = pluginWorld{
		id:          "weather",
		version:     "0.1.0",
		description: "A weather plugin",
		author:      "kleia",
		typ:         "wasm",
		schema:      `{"type":"object"}`,
		modulePath:  "bin/plugin.wasm",
		moduleBody:  []byte("wasm"),
		extra:       map[string][]byte{},
	}
}

func (w *pluginWorld) pluginYAML() string {
	var b strings.Builder
	fmt.Fprintf(&b, "id: %s\n", strconv.Quote(w.id))
	fmt.Fprintf(&b, "version: %s\n", strconv.Quote(w.version))
	fmt.Fprintf(&b, "description: %s\n", strconv.Quote(w.description))
	fmt.Fprintf(&b, "author: %s\n", strconv.Quote(w.author))
	fmt.Fprintf(&b, "type: %s\n", strconv.Quote(w.typ))
	fmt.Fprintf(&b, "capabilities: %s\n", flowList(w.capabilities))
	fmt.Fprintf(&b, "domains: %s\n", flowList(w.domains))
	fmt.Fprintf(&b, "module_tools: %s\n", flowList(w.moduleTools))
	fmt.Fprintf(&b, "config_schema: %s\n", w.schema)
	if len(w.dependencies) > 0 {
		b.WriteString("dependencies:\n")
		for _, d := range w.dependencies {
			fmt.Fprintf(&b, "  - id: %s\n    version: %s\n", strconv.Quote(d.id), strconv.Quote(d.version))
		}
	}
	if len(w.exports) > 0 {
		b.WriteString("exports:\n")
		keys := make([]string, 0, len(w.exports))
		for k := range w.exports {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "  %s: %s\n", k, strconv.Quote(w.exports[k]))
		}
	}
	if len(w.labels) > 0 {
		b.WriteString("labels:\n")
		keys := make([]string, 0, len(w.labels))
		for k := range w.labels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "  %s: %s\n", k, strconv.Quote(w.labels[k]))
		}
	}
	return b.String()
}

// pluginDependency is one entry of the manifest's dependencies (E13-25): a
// plugin id and the version range the plugin needs.
type pluginDependency struct {
	id      string
	version string
}

func flowList(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = strconv.Quote(item)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func (w *pluginWorld) reader() (*bytes.Reader, int64, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if !w.omitYAML {
		if err := writeZip(zw, "plugin.yaml", []byte(w.pluginYAML())); err != nil {
			return nil, 0, err
		}
	}
	if w.modulePath != "" {
		if err := writeZip(zw, w.modulePath, w.moduleBody); err != nil {
			return nil, 0, err
		}
	}
	for name, body := range w.extra {
		if err := writeZip(zw, name, body); err != nil {
			return nil, 0, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, 0, err
	}
	return bytes.NewReader(buf.Bytes()), int64(buf.Len()), nil
}

func writeZip(zw *zip.Writer, name string, body []byte) error {
	out, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = out.Write(body)
	return err
}

func (w *pluginWorld) open() error {
	r, n, err := w.reader()
	if err != nil {
		return err
	}
	w.got, w.openErr = pluginmanifest.Open(r, n, w.host)
	return nil
}

func initPlugins(sc *godog.ScenarioContext) {
	var w *pluginWorld
	var hw *hostWorld
	var sw *signatureWorld
	var lw *lifeWorld
	var iw *installWorld
	var ew *exampleWorld
	var xw *exportWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &pluginWorld{}
		hw = &hostWorld{}
		sw = &signatureWorld{}
		lw = &lifeWorld{}
		iw = &installWorld{}
		ew = &exampleWorld{}
		xw = &exportWorld{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if hw != nil && hw.plugin != nil {
			_ = hw.plugin.Close(context.Background())
		}
		if lw != nil && lw.sup != nil {
			_ = lw.sup.Shutdown(context.Background())
		}
		if xw != nil {
			xw.close()
		}
		return ctx, nil
	})

	step(sc, `^a wasm plugin archive "([^"]*)" with empty capabilities, empty domains, a supported configuration schema and the module "([^"]*)"$`, func(id, module string) {
		w.baseline()
		w.id = id
		w.capabilities = []string{}
		w.domains = []string{}
		w.modulePath = module
	})
	step(sc, `^the archive is labelled "([^"]*)" in "([^"]*)"$`, func(label, locale string) {
		if w.labels == nil {
			w.labels = map[string]string{}
		}
		w.labels[locale] = label
	})
	step(sc, `^the host offers no capability$`, func() {
		w.host.Capabilities = nil
	})
	step(sc, `^a plugin archive missing "([^"]*)"$`, func(name string) {
		w.baseline()
		if name == "plugin.yaml" {
			w.omitYAML = true
		}
		if name == w.modulePath {
			w.modulePath = ""
		}
	})
	step(sc, `^a plugin archive of type "([^"]*)"$`, func(typ string) {
		w.baseline()
		w.typ = typ
	})
	step(sc, `^a plugin archive containing "([^"]*)"$`, func(name string) {
		w.baseline()
		w.extra[name] = []byte("x")
	})
	step(sc, `^a plugin archive declaring the domain "([^"]*)"$`, func(domain string) {
		w.baseline()
		w.domains = []string{domain}
	})
	step(sc, `^a plugin archive requiring the capability "([^"]*)"$`, func(capability string) {
		w.baseline()
		w.capabilities = []string{capability}
	})
	step(sc, `^the host offers the capability "([^"]*)"$`, func(capability string) {
		w.host.Capabilities = append(w.host.Capabilities, capability)
	})
	step(sc, `^a plugin archive whose configuration schema uses "([^"]*)"$`, func(keyword string) {
		w.baseline()
		w.schema = `{"type":"object","` + keyword + `":[]}`
	})
	step(sc, `^the archive is opened$`, func() error {
		return w.open()
	})
	step(sc, `^the archive is accepted$`, func() error {
		if w.openErr != nil {
			return fmt.Errorf("archive refused: %w", w.openErr)
		}
		return nil
	})
	step(sc, `^the archive keeps the "([^"]*)" label "([^"]*)"$`, func(locale, label string) error {
		if w.got.Labels[locale] != label {
			return fmt.Errorf("label %s=%q, want %q", locale, w.got.Labels[locale], label)
		}
		return nil
	})
	step(sc, `^the archive is refused with "([^"]*)"$`, func(code string) error {
		coded, ok := errcode.As(w.openErr)
		if !ok || string(coded.Code) != code {
			return fmt.Errorf("archive error %w, want %s", w.openErr, code)
		}
		return nil
	})
	step(sc, `^the archive parameter "([^"]*)" is "([^"]*)"$`, func(key, value string) error {
		coded, ok := errcode.As(w.openErr)
		if !ok || coded.Params[key] != value {
			return fmt.Errorf("archive error %w, want %s=%s", w.openErr, key, value)
		}
		return nil
	})

	step(sc, `^a wasm plugin "([^"]*)" exporting the tool "([^"]*)"$`, func(id, tool string) error {
		return hw.setGuest(id, "forecast", tool, nil, nil)
	})
	step(sc, `^a wasm plugin "([^"]*)" that calls the module tool "([^"]*)"$`, func(id, tool string) error {
		return hw.setGuest(id, "call", tool, []string{"modules"}, []string{tool})
	})
	step(sc, `^a wasm plugin "([^"]*)" that calls the module tool "([^"]*)" and may call "([^"]*)"$`, func(id, called, accepted string) error {
		return hw.setGuest(id, "call", called, []string{"modules"}, []string{accepted})
	})
	step(sc, `^a wasm plugin "([^"]*)" that imports kleia\.mcp without the capability "([^"]*)"$`, func(id, _ string) error {
		return hw.setGuest(id, "import", "forecast", nil, nil)
	})
	step(sc, `^the tool "([^"]*)" is forbidden$`, func(tool string) {
		hw.allow(tool, ports.LevelForbidden)
	})
	step(sc, `^the tool "([^"]*)" is allowed$`, func(tool string) {
		hw.allow(tool, ports.LevelAuto)
	})
	step(sc, `^a module tool "([^"]*)" is registered$`, func(name string) error {
		return hw.register(name)
	})
	step(sc, `^the model calls "([^"]*)"$`, func(name string) error {
		return hw.call(name, "")
	})
	step(sc, `^the model calls "([^"]*)" as the agent "([^"]*)"$`, func(name, agent string) error {
		return hw.call(name, agent)
	})
	step(sc, `^the plugin is started$`, func() error {
		_ = hw.start()
		return nil
	})
	step(sc, `^the journal records "([^"]*)" as "([^"]*)" and "([^"]*)"$`, func(tool, decision, outcome string) error {
		return hw.journalEntry(tool, decision, outcome)
	})
	step(sc, `^the guest was not entered$`, func() error {
		if hw.exchanges != hw.before {
			return fmt.Errorf("guest was entered %d times", hw.exchanges-hw.before)
		}
		return nil
	})
	step(sc, `^the plugin returns "([^"]*)"$`, func(text string) error {
		if hw.callErr != nil {
			return hw.callErr
		}
		if hw.result.Text() != text {
			return fmt.Errorf("model received %q", hw.result.Text())
		}
		return nil
	})
	step(sc, `^the command "([^"]*)" ran$`, func(name string) error {
		h := hw.handlers[name]
		if h == nil || len(h.Calls()) == 0 {
			return fmt.Errorf("command %s did not run", name)
		}
		return nil
	})
	step(sc, `^the command "([^"]*)" did not run$`, func(name string) error {
		if h := hw.handlers[name]; h != nil && len(h.Calls()) != 0 {
			return fmt.Errorf("command %s ran", name)
		}
		for _, e := range hw.journal.Entries() {
			if e.Tool == name {
				return fmt.Errorf("journal recorded %s", name)
			}
		}
		return nil
	})
	step(sc, `^the call chain of "([^"]*)" ends with the plugin "([^"]*)"$`, func(tool, id string) error {
		chain, err := hw.chain(tool)
		if err != nil {
			return err
		}
		if len(chain) == 0 || chain[len(chain)-1].Kind != ports.CallerPlugin || chain[len(chain)-1].ID != id {
			return fmt.Errorf("chain ends with %+v", chain)
		}
		return nil
	})
	step(sc, `^the call chain of "([^"]*)" keeps the agent "([^"]*)"$`, func(tool, id string) error {
		chain, err := hw.chain(tool)
		if err != nil {
			return err
		}
		for _, caller := range chain[:len(chain)-1] {
			if caller.Kind == ports.CallerAgent && caller.ID == id {
				return nil
			}
		}
		return fmt.Errorf("chain %+v has no agent %s before the plugin", chain, id)
	})
	step(sc, `^the call chain of "([^"]*)" does not name "([^"]*)"$`, func(tool, id string) error {
		chain, err := hw.chain(tool)
		if err != nil {
			return err
		}
		for _, caller := range chain {
			if caller.ID == id {
				return fmt.Errorf("chain names %s: %+v", id, chain)
			}
		}
		return nil
	})
	step(sc, `^the plugin fails to instantiate with an unresolved import$`, func() error {
		return unresolved(hw.startErr)
	})
	registerLifecycle(sc, func() *lifeWorld { return lw })
	registerSignature(sc, func() *signatureWorld { return sw })
	registerInstall(sc, func() *installWorld { return iw })
	registerExample(sc, func() *exampleWorld { return ew })
	registerDependencyInstall(sc, func() *installWorld { return iw })
	registerExports(sc, func() *exportWorld { return xw })
}
