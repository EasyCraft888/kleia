package main

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// defaultGrants saves a dedicated grant of contaminated conversations in the
// user's settings, chosen from an approval dialog (ADR 0079), through the
// settings service once it exists (wails.SaveDefaultGrant): the same lock
// as every save of the settings, and the policy applied at once.
type defaultGrants struct {
	mu   sync.Mutex
	with func(ports.Grant) error
}

// saveWith sets what saves the grant, known once the settings service is
// built.
func (d *defaultGrants) saveWith(save func(ports.Grant) error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.with = save
}

// save saves the grant in the user's settings.
func (d *defaultGrants) save(_ context.Context, g ports.Grant) error {
	d.mu.Lock()
	save := d.with
	d.mu.Unlock()
	if save == nil {
		return errors.New("settings: not ready")
	}
	return save(g)
}

// grantable reports whether a dedicated grant may name the tool (ADR 0079):
// a registered tool that does not ask at every call, and that the user's
// rules do not forbid.
func grantable(tools *registry.Registry, ceiling func() *policy.Policy) func(string) bool {
	return func(name string) bool {
		cmd, ok := tools.Lookup(name)
		return ok && !cmd.Spec().OnceOnly && !ceiling().Forbidden(name)
	}
}

// grantableTools lists the registered tools a dedicated grant may name.
func grantableTools(tools *registry.Registry, ok func(string) bool) func() []string {
	return func() []string {
		return slices.DeleteFunc(tools.Names(), func(name string) bool { return !ok(name) })
	}
}
