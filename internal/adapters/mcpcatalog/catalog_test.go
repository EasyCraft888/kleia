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
	for _, preset := range mcpcatalog.All() {
		t.Run(preset.ID(), func(t *testing.T) {
			if seen[preset.ID()] {
				t.Fatal("duplicate id")
			}
			seen[preset.ID()] = true
			config := preset.Server.Clone()
			config.Enabled = true
			typed := 0
			for _, input := range preset.Inputs {
				variable := ports.MCPVariable{Name: input.Name, Secret: input.Secret}
				switch input.Kind {
				case ports.MCPEnvKind:
					config.Env = append(config.Env, variable)
				case ports.MCPHeaderKind:
					config.Headers = append(config.Headers, variable)
				case mcpcatalog.InputURL:
					typed++
					if !strings.HasPrefix(input.Suffix, "/") || input.Secret {
						t.Errorf("address input %+v", input)
					}
					config.URL = "https://acme.example" + input.Suffix
				case mcpcatalog.InputOAuthClient:
					if input.Name == mcpcatalog.ClientID {
						config.OAuthClientID = "user-app"
					}
				default:
					t.Fatalf("input %s: kind %q", input.Name, input.Kind)
				}
			}
			if config.Remote() && (preset.Server.URL == "") != (typed == 1) {
				t.Errorf("a remote preset has a fixed address or one typed address: %+v", preset)
			}
			if field := config.Invalid(); field != "" {
				t.Fatalf("invalid %s: %+v", field, config)
			}
			if config.Name == "" {
				t.Error("a preset has a brand name")
			}
			if config.Remote() != (preset.Runtime == "") {
				t.Errorf("runtime %q for transport %s", preset.Runtime, config.Transport)
			}
			if preset.OAuth() {
				if (preset.Server.URL != "" && !strings.HasPrefix(preset.Server.URL, "https://")) || len(config.Headers) > 0 {
					t.Errorf("an OAuth preset is https, or typed, without header: %+v", config)
				}
				for _, input := range preset.Inputs {
					if input.Kind != mcpcatalog.InputOAuthClient && input.Kind != mcpcatalog.InputURL {
						t.Errorf("an OAuth preset asks for %s", input.Name)
					}
				}
			}
			if config.Transport == ports.MCPStdio {
				if config.Command != preset.Runtime {
					t.Errorf("command %q, runtime %q", config.Command, preset.Runtime)
				}
				npmPackage := config.Args[len(config.Args)-1]
				if !pinned.MatchString(npmPackage) || strings.Contains(npmPackage, "latest") {
					t.Errorf("package %q is not pinned to a version", npmPackage)
				}
			}
		})
	}
}

func TestFindReturnsACopy(t *testing.T) {
	preset, ok := mcpcatalog.Find("notion_local")
	if !ok {
		t.Fatal("notion is in the catalog")
	}
	preset.Server.Args[0] = "changed"
	preset.Inputs[0].Name = "changed"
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
	directory := filepath.Join("..", "..", "..", "frontend", "src", "shared", "i18n", "locales")
	for _, locale := range []string{"en", "fr"} {
		data, err := os.ReadFile(filepath.Join(directory, locale+".json"))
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
		for _, preset := range mcpcatalog.All() {
			text, ok := texts[preset.ID()]
			if !ok || text.Description == "" {
				t.Errorf("%s.json: no settings.mcp.catalog.presets.%s.description", locale, preset.ID())
			}
			for _, input := range preset.Inputs {
				if text.Input[input.Name] == "" {
					t.Errorf("%s.json: no settings.mcp.catalog.presets.%s.input.%s", locale, preset.ID(), input.Name)
				}
			}
		}
	}
}
