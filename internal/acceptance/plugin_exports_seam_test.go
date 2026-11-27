package acceptance_test

import (
	"context"
	"fmt"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/plugins/host"
	pluginmanifest "github.com/easycraft/kleia/internal/plugins/manifest"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// E13-25 seam: the only place the steps reach what E13-25 creates — the
// manifest's dependencies and exports as the composition root hands them to
// the Wasm host. Nothing else in the steps names these declarations.
//
// Until they exist, the body of startInstalled returns errExportsNotWired
// and every scenario of features/plugins/exports.feature fails on it. The
// implementation replaces that body, and only it, with the wiring of
// cmd/assistant:
//
//	host.Start(ctx, linker, host.Options{
//	  ID:              p.id,
//	  WASM:            []byte("wasm"), // the fake linker does not compile
//	  Capabilities:    p.capabilities,
//	  Exports:         p.exports,      // manifest exports: suffix → plugins|both
//	  DependencyTools: <resolved>,     // see below
//	  Registry:        reg,
//	  Core:            core,
//	})
//
// <resolved> is what the composition root resolves from the installed
// manifests (ideally one exported function the composition root also
// calls, not a copy): for each id in p.dependencies, the plugin of
// installed with that id, and for each of its exports whose visibility is
// "plugins" or "both", the full name "local.<dep>.<suffix>". Nothing else:
// neither a dependency's unexported tool nor another installed plugin's
// export.
//
// The host then sets command.Spec.Visibility on each relayed tool from
// Exports (an unlisted suffix is "agent"), refuses an export key absent
// from tools/list, and merges DependencyTools into the tools the guest may
// call through kleia.mcp. The registry leaves a plugins-only tool out of
// Tools/Offered and answers StatusUnknownTool when the last caller of the
// chain is not a plugin.

// installedPlugin is a plugin as the composition root reads its installed
// manifest (E13-25 fields only, plus what host.Start already takes).
type installedPlugin struct {
	id           string
	capabilities []string
	// dependencies are the ids of the plugins it depends on; their version
	// ranges were checked at install.
	dependencies []string
	// exports are the manifest's exports: tool suffix → "plugins" | "both".
	exports map[string]string
}

// startInstalled starts one installed plugin the way the composition root
// does once its dependencies are resolved against the installed plugins.
func startInstalled(ctx context.Context, linker ports.WasmHost, reg *registry.Registry, core *command.Core,
	p installedPlugin, installed []installedPlugin,
) (*host.Plugin, error) {
	// manifestOf is the part of an installed manifest the resolution reads.
	manifestOf := func(p installedPlugin) pluginmanifest.Manifest {
		deps := make([]pluginmanifest.Dependency, len(p.dependencies))
		for i, id := range p.dependencies {
			deps[i] = pluginmanifest.Dependency{ID: id}
		}
		return pluginmanifest.Manifest{ID: p.id, Capabilities: p.capabilities, Dependencies: deps, Exports: p.exports}
	}
	all := make([]pluginmanifest.Manifest, len(installed))
	for i, other := range installed {
		all[i] = manifestOf(other)
	}
	plugin, err := host.Start(ctx, linker, host.Options{
		ID:              p.id,
		WASM:            []byte("wasm"), // the fake linker does not compile
		Capabilities:    p.capabilities,
		Exports:         p.exports,
		DependencyTools: pluginmanifest.DependencyTools(manifestOf(p), all),
		Registry:        reg,
		Core:            core,
	})
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", p.id, err)
	}
	return plugin, nil
}
