// Package manifest reads a plugin archive and checks its format before install.
// The archive is a zip: plugin.yaml at the root and a non-empty bin/plugin.wasm.
// The WebAssembly module is not compiled here (ADR 0033).
package manifest

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/schemaform"
)

const (
	pluginYAMLName = "plugin.yaml"
	wasmName       = "bin/plugin.wasm"
	typeWasm       = "wasm"
)

var (
	idPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	toolPattern = regexp.MustCompile(`^[a-z0-9_]+\.[a-z0-9_]+$`)
	// suffixPattern is the tool name a guest lists, as an exports key.
	suffixPattern = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)*$`)
)

// Host is the capability set the caller offers a plugin.
type Host struct {
	// Capabilities are the names the host can grant. An empty list grants none.
	Capabilities []string
}

// Manifest is a plugin archive that passed the format check (ADR 0033).
type Manifest struct {
	// ID is the plugin identifier. It becomes the tool-name segment, so it
	// has no dots.
	ID string
	// Version is MAJOR.MINOR.PATCH (ADR 0074).
	Version string
	// Description is the untranslated description, kept as the locale fallback.
	Description string
	// Author is the non-empty author string.
	Author string
	// Type is wasm.
	Type string
	// Capabilities are the capabilities the plugin declares.
	Capabilities []string
	// ModuleTools are declared module tool names. They are not resolved
	// against the registry.
	ModuleTools []string
	// Domains is empty. This epic has no network host function.
	Domains []string
	// ConfigSchema is the configuration JSON Schema, inside the ADR 0009 subset.
	ConfigSchema json.RawMessage
	// UISchema is an optional JSON object of presentation hints.
	UISchema json.RawMessage
	// Labels are optional locale strings. Only en and fr are accepted.
	Labels map[string]string
	// DescriptionI18n holds optional translations of Description. Only en and
	// fr are accepted.
	DescriptionI18n map[string]string
	// Dependencies are the plugins this one calls through kleia.mcp, each
	// with the version range it needs (ADR 0074). Non-empty requires the
	// modules capability. They are resolved at install, not here.
	Dependencies []Dependency
	// Exports maps a tool suffix to the callers it is offered to: "plugins"
	// or "both". An unlisted tool is for the model only (ADR 0074). The keys
	// are checked against tools/list when the plugin starts, not here.
	Exports map[string]string
}

// Dependency is one plugin a plugin depends on.
type Dependency struct {
	// ID is the plugin id of the dependency.
	ID string `yaml:"id"`
	// Version is the range the dependency's version must satisfy: an exact
	// version, ^X.Y.Z or ~X.Y.Z (Satisfies).
	Version string `yaml:"version"`
}

// Export visibilities, as written in plugin.yaml.
const (
	ExportPlugins = "plugins"
	ExportBoth    = "both"
)

// capabilityModules links kleia.mcp: a plugin that calls another one needs it.
const capabilityModules = "modules"

type document struct {
	ID              string            `yaml:"id"`
	Version         string            `yaml:"version"`
	Description     string            `yaml:"description"`
	Author          string            `yaml:"author"`
	Type            string            `yaml:"type"`
	Capabilities    []string          `yaml:"capabilities"`
	ModuleTools     []string          `yaml:"module_tools"`
	Domains         []string          `yaml:"domains"`
	ConfigSchema    any               `yaml:"config_schema"`
	UISchema        any               `yaml:"ui_schema"`
	Labels          map[string]string `yaml:"labels"`
	DescriptionI18n map[string]string `yaml:"description_i18n"`
	Dependencies    []Dependency      `yaml:"dependencies"`
	Exports         map[string]string `yaml:"exports"`
}

func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("manifest: %w", errcode.New(code, params...))
}

func invalidArchive(cause error) error {
	if cause == nil {
		return refuse(errcode.PluginInvalidArchive)
	}
	return fmt.Errorf("manifest: %w", errcode.Wrap(errcode.PluginInvalidArchive, cause))
}

// Open reads a zip archive of the given size and checks plugin.yaml against host.
// bin/plugin.wasm must be present and non-empty. The module is not compiled.
func Open(r io.ReaderAt, size int64, host Host) (Manifest, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return Manifest{}, invalidArchive(err)
	}
	raw, err := scan(zr)
	if err != nil {
		return Manifest{}, err
	}
	return parse(raw, host)
}

// scan checks every entry, then returns plugin.yaml.
// A path that escapes the archive root is refused, and so is a file under ui/.
func scan(zr *zip.Reader) ([]byte, error) {
	var yamlBytes []byte
	var sawWasm bool
	for _, f := range zr.File {
		name, skip, err := cleanEntry(f.Name)
		if err != nil {
			return nil, err
		}
		if skip || f.FileInfo().IsDir() {
			continue
		}
		if strings.HasPrefix(name, "ui/") {
			return nil, refuse(errcode.PluginUIUnsupported)
		}
		switch name {
		case pluginYAMLName:
			yamlBytes, err = readEntry(f)
			if err != nil {
				return nil, err
			}
		case wasmName:
			ok, err := nonEmpty(f)
			if err != nil {
				return nil, err
			}
			if ok {
				sawWasm = true
			}
		}
	}
	if yamlBytes == nil || !sawWasm {
		return nil, invalidArchive(nil)
	}
	return yamlBytes, nil
}

// cleanEntry applies ADR 0033 path rules: relative, slash-separated names.
// A colon, a backslash, an absolute path, or a ".." segment that leaves the
// root is refused. skip is true for the archive root and for directory entries.
func cleanEntry(name string) (cleaned string, skip bool, err error) {
	if name == "" {
		return "", true, nil
	}
	dir := strings.HasSuffix(name, "/")
	if strings.Contains(name, `\`) || strings.Contains(name, ":") || path.IsAbs(name) {
		return "", false, invalidArchive(nil)
	}
	cleaned = path.Clean(name)
	switch {
	case cleaned == ".":
		return "", true, nil
	case cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned):
		return "", false, invalidArchive(nil)
	case dir:
		return cleaned, true, nil
	default:
		return cleaned, false, nil
	}
}

func readEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, invalidArchive(err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, invalidArchive(err)
	}
	return data, nil
}

func nonEmpty(f *zip.File) (bool, error) {
	rc, err := f.Open()
	if err != nil {
		return false, invalidArchive(err)
	}
	defer rc.Close()
	var buf [1]byte
	n, err := rc.Read(buf[:])
	if n > 0 {
		return true, nil
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return false, invalidArchive(err)
	}
	return false, nil
}

func parse(raw []byte, host Host) (Manifest, error) {
	var doc document
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return Manifest{}, invalidArchive(err)
	}
	if err := checkIdentity(&doc); err != nil {
		return Manifest{}, err
	}
	if doc.Type != typeWasm {
		return Manifest{}, refuse(errcode.PluginUnsupportedType, "type", doc.Type)
	}
	if err := checkCapabilities(doc.Capabilities, host); err != nil {
		return Manifest{}, err
	}
	if err := checkTools(doc.ModuleTools); err != nil {
		return Manifest{}, err
	}
	if len(doc.Domains) > 0 {
		return Manifest{}, refuse(errcode.PluginNetworkUnavailable)
	}
	schema, err := checkConfigSchema(doc.ConfigSchema)
	if err != nil {
		return Manifest{}, err
	}
	ui, err := checkUISchema(doc.UISchema)
	if err != nil {
		return Manifest{}, err
	}
	if err := checkLocales(doc.Labels); err != nil {
		return Manifest{}, err
	}
	if err := checkLocales(doc.DescriptionI18n); err != nil {
		return Manifest{}, err
	}
	if err := checkDependencies(&doc); err != nil {
		return Manifest{}, err
	}
	if err := checkExports(doc.Exports); err != nil {
		return Manifest{}, err
	}
	return Manifest{
		ID:              doc.ID,
		Version:         doc.Version,
		Description:     doc.Description,
		Author:          doc.Author,
		Type:            doc.Type,
		Capabilities:    doc.Capabilities,
		ModuleTools:     doc.ModuleTools,
		Domains:         doc.Domains,
		ConfigSchema:    schema,
		UISchema:        ui,
		Labels:          doc.Labels,
		DescriptionI18n: doc.DescriptionI18n,
		Dependencies:    doc.Dependencies,
		Exports:         doc.Exports,
	}, nil
}

func checkIdentity(doc *document) error {
	if !idPattern.MatchString(doc.ID) || doc.Description == "" || doc.Author == "" {
		return invalidArchive(nil)
	}
	// The version is MAJOR.MINOR.PATCH, so a dependent's range can be
	// matched against it (ADR 0074).
	if _, err := parseVersion(doc.Version); err != nil {
		return invalidArchive(err)
	}
	return nil
}

func checkCapabilities(need []string, host Host) error {
	offered := make(map[string]struct{}, len(host.Capabilities))
	for _, name := range host.Capabilities {
		offered[name] = struct{}{}
	}
	for _, name := range need {
		if _, ok := offered[name]; !ok {
			return refuse(errcode.PluginCapabilityUnavailable, "capability", name)
		}
	}
	return nil
}

func checkTools(tools []string) error {
	for _, name := range tools {
		if !toolPattern.MatchString(name) {
			return invalidArchive(nil)
		}
	}
	return nil
}

func checkConfigSchema(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, invalidArchive(nil)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, invalidArchive(err)
	}
	if err := schemaform.CheckSubset(raw); err != nil {
		return nil, fmt.Errorf("config schema: %w", err)
	}
	return raw, nil
}

func checkUISchema(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, invalidArchive(nil)
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, invalidArchive(err)
	}
	return raw, nil
}

func checkLocales(labels map[string]string) error {
	for locale := range labels {
		if locale != "en" && locale != "fr" {
			return invalidArchive(nil)
		}
	}
	return nil
}

// checkDependencies refuses a dependency with a bad id or range, one named
// twice, the plugin itself, and any dependency without the modules
// capability: kleia.mcp is how a plugin calls another (ADR 0074).
func checkDependencies(doc *document) error {
	if len(doc.Dependencies) == 0 {
		return nil
	}
	if !slices.Contains(doc.Capabilities, capabilityModules) {
		return invalidArchive(nil)
	}
	seen := make(map[string]struct{}, len(doc.Dependencies))
	for _, dep := range doc.Dependencies {
		if !idPattern.MatchString(dep.ID) || dep.ID == doc.ID {
			return invalidArchive(nil)
		}
		if _, dup := seen[dep.ID]; dup {
			return invalidArchive(nil)
		}
		seen[dep.ID] = struct{}{}
		if _, err := parseRange(dep.Version); err != nil {
			return invalidArchive(err)
		}
	}
	return nil
}

// checkExports refuses a bad tool suffix or a visibility other than
// plugins or both.
func checkExports(exports map[string]string) error {
	for suffix, visibility := range exports {
		if !suffixPattern.MatchString(suffix) {
			return invalidArchive(nil)
		}
		if visibility != ExportPlugins && visibility != ExportBoth {
			return invalidArchive(nil)
		}
	}
	return nil
}

// DependencyTools are the full names of the tools a plugin may call on its
// dependencies: for each dependency installed, its exports to plugins or
// both, as local.<dependency>.<suffix>, sorted. Neither a dependency's
// unexported tool nor another plugin's export is listed (ADR 0074).
func DependencyTools(m Manifest, installed []Manifest) []string {
	byID := make(map[string]Manifest, len(installed))
	for _, other := range installed {
		byID[other.ID] = other
	}
	var out []string
	for _, dep := range m.Dependencies {
		other, ok := byID[dep.ID]
		if !ok {
			continue
		}
		for suffix, visibility := range other.Exports {
			if visibility == ExportPlugins || visibility == ExportBoth {
				out = append(out, "local."+dep.ID+"."+suffix)
			}
		}
	}
	slices.Sort(out)
	return out
}
