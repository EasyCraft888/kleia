package mcpcatalog_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/mcpcatalog"
	"github.com/easycraft/kleia/internal/ports"
)

// pinned matches a package pinned to an exact version: name@1.2.3 (npm) or
// name==1.2.3 (PyPI).
var pinned = regexp.MustCompile(`^(@[a-z0-9-]+/)?[a-z0-9.-]+(@|==)\d+(\.\d+)+$`)

func TestEveryPresetIsAValidServer(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range mcpcatalog.All() {
		t.Run(p.ID(), func(t *testing.T) {
			if seen[p.ID()] {
				t.Fatal("duplicate id")
			}
			seen[p.ID()] = true
			c := p.Server.Clone()
			c.Enabled = true
			for _, in := range p.Inputs {
				v := ports.MCPVariable{Name: in.Name, Secret: in.Secret}
				switch in.Kind {
				case ports.MCPEnvKind:
					c.Env = append(c.Env, v)
				case ports.MCPHeaderKind:
					c.Headers = append(c.Headers, v)
				case mcpcatalog.InputOAuthClient:
					if in.Name == mcpcatalog.ClientID {
						c.OAuthClientID = "user-app"
					}
				default:
					t.Fatalf("input %s: kind %q", in.Name, in.Kind)
				}
			}
			if field := c.Invalid(); field != "" {
				t.Fatalf("invalid %s: %+v", field, c)
			}
			if c.Name == "" {
				t.Error("a preset has a brand name")
			}
			if c.Remote() != (p.Runtime == "") {
				t.Errorf("runtime %q for transport %s", p.Runtime, c.Transport)
			}
			if p.OAuth() {
				if !strings.HasPrefix(c.URL, "https://") || len(c.Headers) > 0 {
					t.Errorf("an OAuth preset is https without header: %+v", c)
				}
				for _, in := range p.Inputs {
					if in.Kind != mcpcatalog.InputOAuthClient {
						t.Errorf("an OAuth preset asks for %s", in.Name)
					}
				}
			}
			if c.Transport == ports.MCPStdio {
				if c.Command != p.Runtime {
					t.Errorf("command %q, runtime %q", c.Command, p.Runtime)
				}
				pkg := c.Args[len(c.Args)-1]
				if !pinned.MatchString(pkg) || strings.Contains(pkg, "latest") {
					t.Errorf("package %q is not pinned to a version", pkg)
				}
			}
		})
	}
}

func TestFindReturnsACopy(t *testing.T) {
	p, ok := mcpcatalog.Find("notion_local")
	if !ok {
		t.Fatal("notion is in the catalog")
	}
	p.Server.Args[0] = "changed"
	p.Inputs[0].Name = "changed"
	again, _ := mcpcatalog.Find("notion_local")
	if again.Server.Args[0] == "changed" || again.Inputs[0].Name == "changed" {
		t.Error("the catalog was changed through a copy")
	}
	if _, ok := mcpcatalog.Find("nope"); ok {
		t.Error("an unknown preset is not found")
	}
}

// Every preset has its description and the label of each input in every
// locale of the frontend: the catalog holds no human text.
func TestEveryPresetIsTranslated(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "frontend", "src", "shared", "i18n", "locales")
	for _, locale := range []string{"en", "fr"} {
		data, err := os.ReadFile(filepath.Join(dir, locale+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var tree struct {
			Settings struct {
				MCP struct {
					Catalog struct {
						Presets map[string]struct {
							Description string            `json:"description"`
							Input       map[string]string `json:"input"`
						} `json:"presets"`
					} `json:"catalog"`
				} `json:"mcp"`
			} `json:"settings"`
		}
		if err := json.Unmarshal(data, &tree); err != nil {
			t.Fatalf("%s.json: %v", locale, err)
		}
		texts := tree.Settings.MCP.Catalog.Presets
		for _, p := range mcpcatalog.All() {
			text, ok := texts[p.ID()]
			if !ok || text.Description == "" {
				t.Errorf("%s.json: no settings.mcp.catalog.presets.%s.description", locale, p.ID())
			}
			for _, in := range p.Inputs {
				if text.Input[in.Name] == "" {
					t.Errorf("%s.json: no settings.mcp.catalog.presets.%s.input.%s", locale, p.ID(), in.Name)
				}
			}
		}
	}
}
