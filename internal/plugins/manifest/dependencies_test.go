package manifest_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/manifest"
)

var modules = manifest.Host{Capabilities: []string{"modules"}}

func depDoc(caps, extra string) string {
	return plugin("capabilities: " + caps + "\nconfig_schema: {type: object}\n" + extra)
}

func openDoc(t *testing.T, doc string) (manifest.Manifest, error) {
	t.Helper()
	return openEntries(t, modules, entry{name: "plugin.yaml", body: doc}, entry{name: "bin/plugin.wasm", body: "wasm"})
}

func TestOpenReadsDependenciesAndExports(t *testing.T) {
	got, err := openDoc(t, depDoc(`["modules"]`, `dependencies:
  - id: contacts
    version: "^1.0.0"
exports:
  lookup: plugins
  geo.find: both
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []manifest.Dependency{{ID: "contacts", Version: "^1.0.0"}}
	if !slices.Equal(got.Dependencies, want) {
		t.Errorf("dependencies %v, want %v", got.Dependencies, want)
	}
	if got.Exports["lookup"] != manifest.ExportPlugins || got.Exports["geo.find"] != manifest.ExportBoth || len(got.Exports) != 2 {
		t.Errorf("exports %v", got.Exports)
	}
}

func TestOpenRefusesDependenciesAndExports(t *testing.T) {
	cases := map[string]string{
		"dependencies without modules": depDoc(`[]`, "dependencies: [{id: contacts, version: \"1.0.0\"}]\n"),
		"bad dependency id":            depDoc(`["modules"]`, "dependencies: [{id: Contacts, version: \"1.0.0\"}]\n"),
		"itself":                       depDoc(`["modules"]`, "dependencies: [{id: weather, version: \"1.0.0\"}]\n"),
		"twice": depDoc(`["modules"]`,
			"dependencies: [{id: contacts, version: \"1.0.0\"}, {id: contacts, version: \"^1.0.0\"}]\n"),
		"part over the cap":  depDoc(`["modules"]`, "dependencies: [{id: contacts, version: \"^1000000001.0.0\"}]\n"),
		"overflowing part":   depDoc(`["modules"]`, "dependencies: [{id: contacts, version: \"~1.9223372036854775807.0\"}]\n"),
		"bad range":          depDoc(`["modules"]`, "dependencies: [{id: contacts, version: \">=1\"}]\n"),
		"empty range":        depDoc(`["modules"]`, "dependencies: [{id: contacts}]\n"),
		"unknown visibility": depDoc(`[]`, "exports: {lookup: agent}\n"),
		"bad export key":     depDoc(`[]`, "exports: {\"Look-up\": plugins}\n"),
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := openDoc(t, doc)
			assertCode(t, err, errcode.PluginInvalidArchive, "", "")
		})
	}
}

func TestOpenRefusesAVersionThatIsNotSemver(t *testing.T) {
	for _, version := range []string{"", "1.0", "v1.0.0", "1.0.0-beta", "01.0.0", "1.0.1000000001"} {
		t.Run(version, func(t *testing.T) {
			_, err := openDoc(t, mustDoc(t, "weather", version, "Forecasts", "kleia", "wasm"))
			assertCode(t, err, errcode.PluginInvalidArchive, "", "")
		})
	}
	if _, err := openDoc(t, mustDoc(t, "weather", "1000000000.0.0", "Forecasts", "kleia", "wasm")); err != nil {
		t.Fatalf("version at the cap refused: %v", err)
	}
}

func TestSatisfies(t *testing.T) {
	cases := []struct {
		rng, version string
		want         bool
	}{
		{"1.4.0", "1.4.0", true},
		{"1.4.0", "1.4.1", false},
		{"^1.2.0", "1.2.0", true},
		{"^1.2.0", "1.9.3", true},
		{"^1.2.0", "1.1.9", false},
		{"^1.2.0", "2.0.0", false},
		{"^2.0.0", "1.4.0", false},
		{"^0.2.1", "0.2.5", true},
		{"^0.2.1", "0.3.0", false},
		{"^0.0.3", "0.0.3", true},
		{"^0.0.3", "0.0.4", false},
		{"~1.2.3", "1.2.9", true},
		{"~1.2.3", "1.3.0", false},
		{"~1.2.3", "1.2.2", false},
		{"^1.0.0", "1.0", false},
		{"^1.0.0", "1.0.0-beta", false},
		{"^1.0.0", "01.0.0", false},
		{"^1.0.0", "+1.0.0", false},
		{">=1.0.0", "1.0.0", false},
		{"", "1.0.0", false},
		{"^1000000000.0.0", "1000000000.5.0", true},
		{"^1.0.0", "1.1000000001.0", false},
	}
	for _, c := range cases {
		if got := manifest.Satisfies(c.rng, c.version); got != c.want {
			t.Errorf("Satisfies(%q, %q) = %v, want %v", c.rng, c.version, got, c.want)
		}
	}
}

func TestDependencyToolsListsOnlyTheDependenciesExports(t *testing.T) {
	planner := manifest.Manifest{ID: "planner", Dependencies: []manifest.Dependency{{ID: "contacts"}, {ID: "absent"}}}
	installed := []manifest.Manifest{
		{ID: "contacts", Exports: map[string]string{"lookup": "plugins", "share": "both", "odd": "agent"}},
		{ID: "weather", Exports: map[string]string{"forecast": "plugins"}},
	}
	got := manifest.DependencyTools(planner, installed)
	want := []string{"local.contacts.lookup", "local.contacts.share"}
	if !slices.Equal(got, want) {
		t.Errorf("dependency tools %v, want %v", got, want)
	}
	if got := manifest.DependencyTools(manifest.Manifest{ID: "alone"}, installed); len(got) != 0 {
		t.Errorf("no dependency, tools %v", got)
	}
}
