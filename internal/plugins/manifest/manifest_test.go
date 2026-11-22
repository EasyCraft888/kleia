package manifest_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/manifest"
)

type entry struct {
	name string
	body string
}

func openEntries(t *testing.T, host manifest.Host, entries ...entry) (manifest.Manifest, error) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatalf("create %s: %v", e.name, err)
		}
		if _, err := io.WriteString(w, e.body); err != nil {
			t.Fatalf("write %s: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return manifest.Open(bytes.NewReader(buf.Bytes()), int64(buf.Len()), host)
}

func validDoc() string {
	return `id: weather
version: "1.0.0"
description: Forecasts
author: kleia
type: wasm
capabilities: []
domains: []
module_tools: []
config_schema:
  type: object
`
}

func valid() []entry {
	return []entry{{name: "plugin.yaml", body: validDoc()}, {name: "bin/plugin.wasm", body: "wasm"}}
}

func assertCode(t *testing.T, err error, code errcode.Code, key, value string) {
	t.Helper()
	got, ok := errcode.As(err)
	if !ok {
		t.Fatalf("error %v, want %s", err, code)
	}
	if got.Code != code {
		t.Fatalf("code %s, want %s (%v)", got.Code, code, err)
	}
	if key != "" && got.Params[key] != value {
		t.Fatalf("param %s=%q, want %q", key, got.Params[key], value)
	}
}

func TestOpenAcceptsManifest(t *testing.T) {
	const doc = `id: a_b1
version: "1.2.3"
description: Forecasts
author: kleia
type: wasm
capabilities: ["fs"]
module_tools: ["files.read"]
domains: []
config_schema:
  type: object
  properties:
    city:
      type: string
ui_schema:
  city:
    widget: text
labels:
  en: Weather
  fr: Meteo
description_i18n:
  fr: Previsions
`
	got, err := openEntries(t, manifest.Host{Capabilities: []string{"fs"}},
		entry{name: "plugin.yaml", body: doc},
		entry{name: "foo/../bin/plugin.wasm", body: "wasm"},
	)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got.ID != "a_b1" || got.Version != "1.2.3" || got.Description != "Forecasts" || got.Author != "kleia" || got.Type != "wasm" {
		t.Fatalf("identity %+v", got)
	}
	if len(got.Capabilities) != 1 || got.Capabilities[0] != "fs" {
		t.Fatalf("capabilities %v", got.Capabilities)
	}
	if len(got.ModuleTools) != 1 || got.ModuleTools[0] != "files.read" {
		t.Fatalf("tools %v", got.ModuleTools)
	}
	if len(got.Domains) != 0 {
		t.Fatalf("domains %v", got.Domains)
	}
	if got.Labels["en"] != "Weather" || got.Labels["fr"] != "Meteo" || got.DescriptionI18n["fr"] != "Previsions" {
		t.Fatalf("locales %+v %+v", got.Labels, got.DescriptionI18n)
	}
	var schema map[string]any
	if err := json.Unmarshal(got.ConfigSchema, &schema); err != nil || schema["type"] != "object" {
		t.Fatalf("schema %s: %v", got.ConfigSchema, err)
	}
	var ui map[string]any
	if err := json.Unmarshal(got.UISchema, &ui); err != nil {
		t.Fatalf("ui schema %s: %v", got.UISchema, err)
	}
}

func TestOpenAcceptsAbsentOptionalFields(t *testing.T) {
	const doc = `id: weather
version: "1.0.0"
description: Forecasts
author: kleia
type: wasm
config_schema: {type: object}
`
	got, err := openEntries(t, manifest.Host{},
		entry{name: "./plugin.yaml", body: doc},
		entry{name: "bin/plugin.wasm", body: "x"},
	)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got.ID != "weather" || got.UISchema != nil || got.Labels != nil {
		t.Fatalf("manifest %+v", got)
	}
}

func TestOpenRefuses(t *testing.T) {
	cases := []struct {
		name  string
		files []entry
		host  manifest.Host
		code  errcode.Code
		key   string
		value string
	}{
		{
			name:  "missing plugin.yaml",
			files: []entry{{name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "missing module",
			files: []entry{{name: "plugin.yaml", body: validDoc()}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "empty module",
			files: []entry{{name: "plugin.yaml", body: validDoc()}, {name: "bin/plugin.wasm", body: ""}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "bad id",
			files: []entry{{name: "plugin.yaml", body: mustDoc(t, "Weather", "1.0.0", "Forecasts", "kleia", "wasm")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "empty version",
			files: []entry{{name: "plugin.yaml", body: mustDoc(t, "weather", "", "Forecasts", "kleia", "wasm")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "empty description",
			files: []entry{{name: "plugin.yaml", body: mustDoc(t, "weather", "1.0.0", "", "kleia", "wasm")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "empty author",
			files: []entry{{name: "plugin.yaml", body: mustDoc(t, "weather", "1.0.0", "Forecasts", "", "wasm")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "remote type",
			files: []entry{{name: "plugin.yaml", body: mustDoc(t, "weather", "1.0.0", "Forecasts", "kleia", "remote")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginUnsupportedType,
			key:   "type",
			value: "remote",
		},
		{
			name:  "bad module tool",
			files: []entry{{name: "plugin.yaml", body: plugin("module_tools: [\"Files.read\"]\nconfig_schema: {type: object}\n")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "capability outside the host set",
			files: []entry{{name: "plugin.yaml", body: plugin("capabilities: [\"net\"]\nconfig_schema: {type: object}\n")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginCapabilityUnavailable,
			key:   "capability",
			value: "net",
		},
		{
			name:  "domain",
			files: []entry{{name: "plugin.yaml", body: plugin("domains: [\"example.com\"]\nconfig_schema: {type: object}\n")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginNetworkUnavailable,
		},
		{
			name:  "schema outside the subset",
			files: []entry{{name: "plugin.yaml", body: plugin("config_schema: {type: object, oneOf: []}\n")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.FormUnsupportedSchema,
		},
		{
			name:  "absent schema",
			files: []entry{{name: "plugin.yaml", body: plugin("")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "ui schema is not an object",
			files: []entry{{name: "plugin.yaml", body: plugin("config_schema: {type: object}\nui_schema: []\n")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "unknown label locale",
			files: []entry{{name: "plugin.yaml", body: plugin("config_schema: {type: object}\nlabels: {de: Wetter}\n")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "unknown description locale",
			files: []entry{{name: "plugin.yaml", body: plugin("config_schema: {type: object}\ndescription_i18n: {es: Tiempo}\n")}, {name: "bin/plugin.wasm", body: "wasm"}},
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "ui file",
			files: append(valid(), entry{name: "ui/panel.html", body: "<p>"}),
			code:  errcode.PluginUIUnsupported,
		},
		{
			name:  "path leaves the root",
			files: append(valid(), entry{name: "foo/../../etc/passwd", body: "x"}),
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "absolute path",
			files: append(valid(), entry{name: "/etc/passwd", body: "x"}),
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "backslash",
			files: append(valid(), entry{name: `a\b`, body: "x"}),
			code:  errcode.PluginInvalidArchive,
		},
		{
			name:  "colon",
			files: append(valid(), entry{name: "foo:bar", body: "x"}),
			code:  errcode.PluginInvalidArchive,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := openEntries(t, tc.host, tc.files...)
			assertCode(t, err, tc.code, tc.key, tc.value)
		})
	}

	_, err := manifest.Open(bytes.NewReader([]byte("not a zip")), 9, manifest.Host{})
	assertCode(t, err, errcode.PluginInvalidArchive, "", "")
}

func TestOpenReportsTheMissingCapability(t *testing.T) {
	doc := plugin("capabilities: [\"fs\", \"net\"]\nconfig_schema: {type: object}\n")
	_, err := openEntries(t, manifest.Host{Capabilities: []string{"fs"}},
		entry{name: "plugin.yaml", body: doc},
		entry{name: "bin/plugin.wasm", body: "wasm"},
	)
	assertCode(t, err, errcode.PluginCapabilityUnavailable, "capability", "net")
}

func plugin(extra string) string {
	return "id: weather\nversion: \"1.0.0\"\ndescription: Forecasts\nauthor: kleia\ntype: wasm\n" + extra
}

func mustDoc(t *testing.T, id, version, description, author, typ string) string {
	t.Helper()
	return "id: " + quote(id) + "\nversion: " + quote(version) + "\ndescription: " + quote(description) +
		"\nauthor: " + quote(author) + "\ntype: " + typ + "\nconfig_schema: {type: object}\n"
}

func quote(s string) string { return strconv.Quote(s) }
