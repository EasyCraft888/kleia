package installer

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/plugins/host"
	"github.com/easycraft/kleia/internal/plugins/manifest"
	"github.com/easycraft/kleia/internal/plugins/signing"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// Author classes returned to the interface. They are data, never a sentence.
// signing.ClassUntrusted is reported as ClassUnknown.
const (
	ClassLocal   = "local"
	ClassUnknown = "unknown"
	ClassTrusted = "trusted"
)

const (
	archiveFile = "plugin.zip"
	wasmFile    = "bin/plugin.wasm"
)

// offered is the capability set this epic can grant. "modules" links kleia.mcp.
// It matches the set signing accepts when it reads a plugin id.
var offered = manifest.Host{Capabilities: []string{"modules"}}

// Preview is what the install screen shows before the user decides.
type Preview struct {
	ID           string
	Class        string
	Accepted     bool
	Tools        []string
	ModuleTools  []string
	Capabilities []string
	// Dependencies are the plugins this one depends on, each installed in
	// its range (ADR 0074).
	Dependencies []manifest.Dependency
	// DependencyTools are the tools of those dependencies the plugin may
	// call: their exports to plugins, local.<dependency>.<tool>.
	DependencyTools []string
	// Agreement is true when the user must accept or cancel. An update
	// sets it only when a capability, a module tool, a dependency or an
	// export is new.
	Agreement bool
}

// Deps wires the installer. Host may be a fake: suffixes come from its
// tools/list, so install does not need a real wasm module.
type Deps struct {
	Dirs     appdirs.Dirs
	Keys     signing.Store
	Host     ports.WasmHost
	Registry *registry.Registry
	Core     *command.Core
}

// Service installs one archive at a time.
type Service struct {
	dirs    appdirs.Dirs
	keys    signing.Store
	sign    *signing.Service
	wasm    ports.WasmHost
	reg     *registry.Registry
	core    *command.Core
	stage   string
	pending *pending
	running *host.Plugin
}

type pending struct {
	path            string
	id              string
	capabilities    []string
	moduleTools     []string
	exports         map[string]string
	dependencyTools []string
	agreement       bool
}

// New returns an installer. A nil host, registry, core or key store is refused.
func New(d Deps) (*Service, error) {
	if d.Host == nil || d.Registry == nil || d.Core == nil || d.Keys == nil {
		return nil, errors.New("installer: host, registry, core and keys are required")
	}
	return &Service{
		dirs: d.Dirs,
		keys: d.Keys,
		sign: signing.New(d.Dirs, d.Keys),
		wasm: d.Host,
		reg:  d.Registry,
		core: d.Core,
	}, nil
}

// Preview reads zipPath and classifies it. The file the user picked is not
// modified, and no tool is registered.
func (s *Service) Preview(ctx context.Context, zipPath string, settings ports.Settings) (Preview, error) {
	s.pending = nil
	raw, err := readOnly(zipPath)
	if err != nil {
		return Preview{}, err
	}
	got, err := manifest.Open(bytes.NewReader(raw), int64(len(raw)), offered)
	if err != nil {
		return Preview{}, fmt.Errorf("installer: %w", err)
	}
	wasm, err := moduleBytes(raw)
	if err != nil {
		return Preview{}, err
	}
	deps, err := s.resolve(got)
	if err != nil {
		return Preview{}, err
	}
	depTools := manifest.DependencyTools(got, deps)
	result, err := s.classify(ctx, zipPath, settings)
	if err != nil {
		return Preview{}, err
	}
	class, err := previewClass(result.Class)
	if err != nil {
		return Preview{}, err
	}
	suffixes, err := s.suffixes(ctx, got, wasm)
	if err != nil {
		_ = s.clearStage()
		return Preview{}, err
	}
	agreement, err := s.needsAgreement(settings, got)
	if err != nil {
		_ = s.clearStage()
		return Preview{}, err
	}
	s.pending = &pending{
		path:            zipPath,
		id:              got.ID,
		capabilities:    append([]string(nil), got.Capabilities...),
		moduleTools:     append([]string(nil), got.ModuleTools...),
		exports:         maps.Clone(got.Exports),
		dependencyTools: depTools,
		agreement:       agreement,
	}
	return Preview{
		ID:              got.ID,
		Class:           class,
		Accepted:        result.Accepted,
		Tools:           prefixTools(got.ID, suffixes),
		ModuleTools:     append([]string(nil), got.ModuleTools...),
		Capabilities:    append([]string(nil), got.Capabilities...),
		Dependencies:    append([]manifest.Dependency(nil), got.Dependencies...),
		DependencyTools: append([]string(nil), depTools...),
		Agreement:       agreement,
	}, nil
}

// Accept writes the installed copy, stores the plugin in settings, and
// registers its tools. Permissions are left unchanged.
func (s *Service) Accept(ctx context.Context, settings ports.Settings) (ports.Settings, error) {
	if s.pending == nil {
		return ports.Settings{}, errors.New("installer: nothing to accept")
	}
	p := *s.pending
	result, err := s.sign.Install(ctx, p.path, settings)
	if err != nil {
		return ports.Settings{}, fmt.Errorf("installer: %w", err)
	}
	next := apply(settings, p, result)
	if err := s.register(ctx, p); err != nil {
		return ports.Settings{}, err
	}
	s.pending = nil
	if err := s.clearStage(); err != nil {
		return ports.Settings{}, err
	}
	return next, nil
}

// Cancel removes the staged copy and registers nothing.
func (s *Service) Cancel() error {
	s.pending = nil
	return s.clearStage()
}

// Close stops the plugin Accept started. The installed files stay.
func (s *Service) Close(ctx context.Context) error {
	if s.running == nil {
		return nil
	}
	err := s.running.Close(ctx)
	s.running = nil
	if err != nil {
		return fmt.Errorf("installer: %w", err)
	}
	return nil
}

func (s *Service) classify(ctx context.Context, zipPath string, settings ports.Settings) (signing.Result, error) {
	if err := s.clearStage(); err != nil {
		return signing.Result{}, err
	}
	if err := os.MkdirAll(s.dirs.Data, 0o700); err != nil {
		return signing.Result{}, fmt.Errorf("installer: %w", err)
	}
	dir, err := os.MkdirTemp(s.dirs.Data, "stage-")
	if err != nil {
		return signing.Result{}, fmt.Errorf("installer: %w", err)
	}
	s.stage = dir
	probe := signing.New(appdirs.In(dir), s.keys)
	result, err := probe.Install(ctx, zipPath, settings)
	if err != nil {
		_ = s.clearStage()
		return signing.Result{}, fmt.Errorf("installer: %w", err)
	}
	return result, nil
}

func (s *Service) clearStage() error {
	if s.stage == "" {
		return nil
	}
	err := os.RemoveAll(s.stage)
	s.stage = ""
	if err != nil {
		return fmt.Errorf("installer: %w", err)
	}
	return nil
}

func (s *Service) register(ctx context.Context, p pending) error {
	if s.running != nil {
		if err := s.running.Close(ctx); err != nil {
			return fmt.Errorf("installer: %w", err)
		}
		s.running = nil
	}
	raw, err := readOnly(p.path)
	if err != nil {
		return err
	}
	wasm, err := moduleBytes(raw)
	if err != nil {
		return err
	}
	plugin, err := host.Start(ctx, s.wasm, host.Options{
		ID:              p.id,
		WASM:            wasm,
		Capabilities:    p.capabilities,
		ModuleTools:     p.moduleTools,
		Exports:         p.exports,
		DependencyTools: p.dependencyTools,
		Registry:        s.reg,
		Core:            s.core,
	})
	if err != nil {
		return fmt.Errorf("installer: %w", err)
	}
	s.running = plugin
	return nil
}

func apply(settings ports.Settings, p pending, result signing.Result) ports.Settings {
	out := settings.Clone()
	cfg := out.Plugins[p.id]
	cfg.Enabled = true
	cfg.Capabilities = append([]string(nil), p.capabilities...)
	out.Plugins[p.id] = cfg
	if p.agreement && result.Class == signing.ClassUntrusted {
		out = signing.Accept(out, p.id, result.PublicKey)
	}
	return out
}

func previewClass(class signing.Class) (string, error) {
	switch class {
	case signing.ClassLocal:
		return ClassLocal, nil
	case signing.ClassTrusted:
		return ClassTrusted, nil
	case signing.ClassUntrusted:
		return ClassUnknown, nil
	default:
		return "", fmt.Errorf("installer: class %q", class)
	}
}

func (s *Service) needsAgreement(settings ports.Settings, got manifest.Manifest) (bool, error) {
	prev, ok, err := s.installed(got.ID)
	if err != nil {
		return false, err
	}
	if !ok {
		return true, nil
	}
	var caps []string
	if settings.Plugins != nil {
		caps = settings.Plugins[got.ID].Capabilities
	}
	return grows(got.Capabilities, caps) || grows(got.ModuleTools, prev.ModuleTools) ||
		grows(dependencyIDs(got), dependencyIDs(prev)) || grows(exportedTools(got), exportedTools(prev)), nil
}

func dependencyIDs(m manifest.Manifest) []string {
	out := make([]string, len(m.Dependencies))
	for i, dep := range m.Dependencies {
		out[i] = dep.ID
	}
	return out
}

// exportedTools are the suffixes the plugin shares with other plugins. Both
// visibilities share it; whether the model also sees it is no consent.
func exportedTools(m manifest.Manifest) []string {
	out := make([]string, 0, len(m.Exports))
	for suffix := range m.Exports {
		out = append(out, suffix)
	}
	return out
}

func grows(next, prev []string) bool {
	have := make(map[string]struct{}, len(prev))
	for _, name := range prev {
		have[name] = struct{}{}
	}
	for _, name := range next {
		if _, ok := have[name]; !ok {
			return true
		}
	}
	return false
}

func (s *Service) installed(id string) (manifest.Manifest, bool, error) {
	path := filepath.Join(s.dirs.Plugins, id, archiveFile)
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the path is the plugins directory plus the plugin id.
	if errors.Is(err, os.ErrNotExist) {
		return manifest.Manifest{}, false, nil
	}
	if err != nil {
		return manifest.Manifest{}, false, fmt.Errorf("installer: %w", err)
	}
	got, err := manifest.Open(bytes.NewReader(raw), int64(len(raw)), offered)
	if err != nil {
		return manifest.Manifest{}, false, fmt.Errorf("installer: %w", err)
	}
	return got, true, nil
}

// suffixes starts the guest on a scratch registry for its tools/list. An
// export key the guest does not list is refused there.
func (s *Service) suffixes(ctx context.Context, got manifest.Manifest, wasm []byte) ([]string, error) {
	id := got.ID
	tmp := registry.New()
	plugin, err := host.Start(ctx, s.wasm, host.Options{
		ID:           id,
		WASM:         wasm,
		Capabilities: got.Capabilities,
		ModuleTools:  got.ModuleTools,
		Exports:      got.Exports,
		Registry:     tmp,
		Core:         s.core,
	})
	if err != nil {
		return nil, fmt.Errorf("installer: %w", err)
	}
	prefix := "local." + id + "."
	var out []string
	for _, name := range tmp.Names() {
		if strings.HasPrefix(name, prefix) {
			out = append(out, strings.TrimPrefix(name, prefix))
		}
	}
	if err := plugin.Close(ctx); err != nil {
		return nil, fmt.Errorf("installer: %w", err)
	}
	return out, nil
}

func prefixTools(id string, suffixes []string) []string {
	out := make([]string, len(suffixes))
	for i, suffix := range suffixes {
		out[i] = "local." + id + "." + suffix
	}
	return out
}

func moduleBytes(raw []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("installer: %w", err)
	}
	for _, f := range zr.File {
		if f.Name != wasmFile {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("installer: %w", err)
		}
		data, readErr := io.ReadAll(rc)
		closeErr := rc.Close()
		if readErr != nil {
			return nil, fmt.Errorf("installer: %w", readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("installer: %w", closeErr)
		}
		return data, nil
	}
	return nil, errors.New("installer: module missing")
}

func readOnly(path string) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: read-only. The archive the user picked is not written.
	if err != nil {
		return nil, fmt.Errorf("installer: read: %w", err)
	}
	return data, nil
}
