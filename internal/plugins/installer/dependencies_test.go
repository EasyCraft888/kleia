package installer

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/manifest"
	"github.com/easycraft/kleia/internal/ports"
)

// pluginZip is an archive of id at version, with the extra plugin.yaml
// lines (dependencies, exports) and the modules capability when it depends
// on anything.
func pluginZip(t *testing.T, id, version, extra string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	body := fmt.Sprintf("id: %q\nversion: %q\ndescription: \"A plugin\"\nauthor: \"kleia\"\ntype: \"wasm\"\n"+
		"capabilities: [\"modules\"]\ndomains: []\nmodule_tools: []\nconfig_schema: {\"type\": \"object\"}\n%s", id, version, extra)
	for name, payload := range map[string][]byte{"plugin.yaml": []byte(body), "bin/plugin.wasm": []byte("wasm")} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// installAt leaves the archive where an earlier install put it.
func installAt(t *testing.T, root, id, version, extra string) {
	t.Helper()
	place(t, filepath.Join(root, "plugins", id), pluginZip(t, id, version, extra), nil)
}

func pick(t *testing.T, root, id, version, extra string) string {
	t.Helper()
	return place(t, filepath.Join(root, "picked-"+id+"-"+version), pluginZip(t, id, version, extra), nil)
}

func modulesSettings(ids ...string) ports.Settings {
	s := ports.Settings{Plugins: map[string]ports.PluginConfig{}}
	for _, id := range ids {
		s.Plugins[id] = ports.PluginConfig{Enabled: true, Capabilities: []string{"modules"}}
	}
	return s
}

func TestPreviewListsDependenciesAndTheirExportedTools(t *testing.T) {
	svc, _, root := testService(t, "plan")
	installAt(t, root, "contacts", "1.2.0", "exports: {lookup: plugins, share: both}\n")
	path := pick(t, root, "planner", "1.0.0", "dependencies: [{id: contacts, version: \"^1.0.0\"}]\n")
	got, err := svc.Preview(context.Background(), path, modulesSettings("contacts"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []manifest.Dependency{{ID: "contacts", Version: "^1.0.0"}}; !slices.Equal(got.Dependencies, want) {
		t.Errorf("dependencies %v, want %v", got.Dependencies, want)
	}
	if want := []string{"local.contacts.lookup", "local.contacts.share"}; !slices.Equal(got.DependencyTools, want) {
		t.Errorf("dependency tools %v, want %v", got.DependencyTools, want)
	}
	if !slices.Equal(svc.pending.dependencyTools, got.DependencyTools) {
		t.Errorf("pending dependency tools %v", svc.pending.dependencyTools)
	}
	if err := svc.Cancel(); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewRefusesAnExportTheGuestDoesNotList(t *testing.T) {
	svc, _, root := testService(t, "plan")
	path := pick(t, root, "planner", "1.0.0", "exports: {ghost: plugins}\n")
	_, err := svc.Preview(context.Background(), path, ports.Settings{})
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.PluginInvalidArchive {
		t.Fatalf("preview error %v, want plugin.invalid_archive", err)
	}
}

func TestPreviewWalksACycleAmongOtherPluginsOnce(t *testing.T) {
	svc, _, root := testService(t, "plan")
	installAt(t, root, "alpha", "1.0.0", "dependencies: [{id: beta, version: \"1.0.0\"}, {id: gone, version: \"1.0.0\"}]\n")
	installAt(t, root, "beta", "1.0.0", "dependencies: [{id: alpha, version: \"1.0.0\"}]\n")
	path := pick(t, root, "planner", "1.0.0",
		"dependencies: [{id: alpha, version: \"^1.0.0\"}, {id: beta, version: \"~1.0.0\"}]\n")
	if _, err := svc.Preview(context.Background(), path, modulesSettings("alpha", "beta")); err != nil {
		t.Fatalf("preview error %v, want no cycle through planner", err)
	}
}

func TestUpdateAsksAgainWhenDependenciesOrExportsGrow(t *testing.T) {
	const base = "dependencies: [{id: contacts, version: \"^1.0.0\"}]\nexports: {plan: plugins}\n"
	cases := []struct {
		name  string
		extra string
		want  bool
	}{
		{"same sets", base, false},
		{"fewer exports", "dependencies: [{id: contacts, version: \"^1.0.0\"}]\n", false},
		{"range changed", "dependencies: [{id: contacts, version: \"^1.2.0\"}]\nexports: {plan: plugins}\n", false},
		{"new dependency", "dependencies: [{id: contacts, version: \"^1.0.0\"}, {id: weather, version: \"1.0.0\"}]\nexports: {plan: plugins}\n", true},
		{"also to the model", "dependencies: [{id: contacts, version: \"^1.0.0\"}]\nexports: {plan: both}\n", false},
		{"new export", base, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, _, root := testService(t, "plan")
			installAt(t, root, "contacts", "1.4.0", "")
			installAt(t, root, "weather", "1.0.0", "")
			installed := base
			if c.name == "new export" {
				installed = "dependencies: [{id: contacts, version: \"^1.0.0\"}]\n"
			}
			installAt(t, root, "planner", "1.0.0", installed)
			path := pick(t, root, "planner", "1.1.0", c.extra)
			got, err := svc.Preview(context.Background(), path, modulesSettings("contacts", "weather", "planner"))
			if err != nil {
				t.Fatal(err)
			}
			if got.Agreement != c.want {
				t.Fatalf("agreement %v, want %v", got.Agreement, c.want)
			}
		})
	}
}
