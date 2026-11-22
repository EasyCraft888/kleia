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
	"github.com/easycraft/kleia/internal/plugins/manifest"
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
	modulePath   string
	moduleBody   []byte
	extra        map[string][]byte
	omitYAML     bool
	host         manifest.Host
	got          manifest.Manifest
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
	w.got, w.openErr = manifest.Open(r, n, w.host)
	return nil
}

func initPlugins(sc *godog.ScenarioContext) {
	var w *pluginWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &pluginWorld{}
		return ctx, nil
	})

	sc.Step(`^a wasm plugin archive "([^"]*)" with empty capabilities, empty domains, a supported configuration schema and the module "([^"]*)"$`, func(id, module string) {
		w.baseline()
		w.id = id
		w.capabilities = []string{}
		w.domains = []string{}
		w.modulePath = module
	})
	sc.Step(`^the archive is labelled "([^"]*)" in "([^"]*)"$`, func(label, locale string) {
		if w.labels == nil {
			w.labels = map[string]string{}
		}
		w.labels[locale] = label
	})
	sc.Step(`^the host offers no capability$`, func() {
		w.host.Capabilities = nil
	})
	sc.Step(`^a plugin archive missing "([^"]*)"$`, func(name string) {
		w.baseline()
		if name == "plugin.yaml" {
			w.omitYAML = true
		}
		if name == w.modulePath {
			w.modulePath = ""
		}
	})
	sc.Step(`^a plugin archive of type "([^"]*)"$`, func(typ string) {
		w.baseline()
		w.typ = typ
	})
	sc.Step(`^a plugin archive containing "([^"]*)"$`, func(name string) {
		w.baseline()
		w.extra[name] = []byte("x")
	})
	sc.Step(`^a plugin archive declaring the domain "([^"]*)"$`, func(domain string) {
		w.baseline()
		w.domains = []string{domain}
	})
	sc.Step(`^a plugin archive requiring the capability "([^"]*)"$`, func(capability string) {
		w.baseline()
		w.capabilities = []string{capability}
	})
	sc.Step(`^the host offers the capability "([^"]*)"$`, func(capability string) {
		w.host.Capabilities = append(w.host.Capabilities, capability)
	})
	sc.Step(`^a plugin archive whose configuration schema uses "([^"]*)"$`, func(keyword string) {
		w.baseline()
		w.schema = `{"type":"object","` + keyword + `":[]}`
	})
	sc.Step(`^the archive is opened$`, func() error {
		return w.open()
	})
	sc.Step(`^the archive is accepted$`, func() error {
		if w.openErr != nil {
			return fmt.Errorf("archive refused: %w", w.openErr)
		}
		return nil
	})
	sc.Step(`^the archive keeps the "([^"]*)" label "([^"]*)"$`, func(locale, label string) error {
		if w.got.Labels[locale] != label {
			return fmt.Errorf("label %s=%q, want %q", locale, w.got.Labels[locale], label)
		}
		return nil
	})
	sc.Step(`^the archive is refused with "([^"]*)"$`, func(code string) error {
		coded, ok := errcode.As(w.openErr)
		if !ok || string(coded.Code) != code {
			return fmt.Errorf("archive error %w, want %s", w.openErr, code)
		}
		return nil
	})
	sc.Step(`^the archive parameter "([^"]*)" is "([^"]*)"$`, func(key, value string) error {
		coded, ok := errcode.As(w.openErr)
		if !ok || coded.Params[key] != value {
			return fmt.Errorf("archive error %w, want %s=%s", w.openErr, key, value)
		}
		return nil
	})
}
