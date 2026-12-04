// Package builtin is the catalog of the built-in modules: their manifests,
// for the settings pages, and their tools, already wrapped by the security
// core, registered while the module is enabled.
//
// Apply follows the user's settings at startup and on every change: an
// enabled module's tools are registered, a disabled module's tools are
// unregistered, without a restart. The agent reads the registry on every
// turn, so a change applies from the next message.
package builtin

import (
	"fmt"
	"slices"
	"sync"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// Module is a built-in module: its manifest and its tools, wrapped once by
// the security core. Its tools are prefixed by its ID.
type Module struct {
	Manifest module.Manifest
	Commands []*command.Command
}

// Catalog is the catalog of the built-in modules. It is safe for concurrent
// use.
type Catalog struct {
	mu      sync.Mutex
	tools   *registry.Registry
	modules []Module
}

// New creates the catalog of these modules, registering in this registry.
// Every module's tools are declared to it, enabled or not: a call of a
// module switched off still reads as an action in a reopened conversation
// (F1-8).
func New(tools *registry.Registry, modules ...Module) *Catalog {
	for _, builtin := range modules {
		tools.Declare(builtin.Commands...)
	}
	return &Catalog{tools: tools, modules: modules}
}

// Manifests returns the manifests of the built-in modules (the settings
// pages).
func (c *Catalog) Manifests() []module.Manifest {
	out := make([]module.Manifest, 0, len(c.modules))
	for _, m := range c.modules {
		out = append(out, m.Manifest)
	}
	return out
}

// Apply registers the tools of the modules these settings enable and
// unregisters those of the modules they disable, or whose configuration is
// invalid. It is idempotent.
func (c *Catalog) Apply(settings ports.Settings) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	registered := c.tools.Names()
	for _, m := range c.modules {
		st := module.Resolve([]module.Module{manifest{m.Manifest}}, settings)[0]
		if !st.Enabled {
			c.tools.UnregisterPrefix(m.Manifest.ID)
			continue
		}
		if all(registered, m.Commands) {
			continue
		}
		c.tools.UnregisterPrefix(m.Manifest.ID)
		if err := c.tools.Register(m.Commands...); err != nil {
			return fmt.Errorf("module %s: %w", m.Manifest.ID, err)
		}
	}
	return nil
}

// all tells whether every command is among the registered names.
func all(registered []string, cmds []*command.Command) bool {
	for _, cmd := range cmds {
		if !slices.Contains(registered, cmd.Name()) {
			return false
		}
	}
	return true
}

type manifest struct{ m module.Manifest }

func (x manifest) Manifest() module.Manifest { return x.m }
