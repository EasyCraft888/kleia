package catalog

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/providers/sandboxed"
	"github.com/easycraft/kleia/internal/ports"
)

// KindSandboxed is the kind of a provider that runs a model in the sandbox
// (ADR 0041, E20-3).
const KindSandboxed = "sandboxed"

// holder is a running sandboxed process and the conversations that hold it.
type holder struct {
	run   ports.SandboxRun
	convs map[ports.ConversationID]struct{}
}

// WithSandbox gives the catalog what it needs to run sandboxed providers:
// the sandbox, the scratch folder under which each process gets its own
// directory, and the folders no model may be read from.
func WithSandbox(sb ports.Sandbox, scratch string, protected []string) Option {
	return func(c *Catalog) { c.sandbox, c.scratch, c.protected = sb, scratch, protected }
}

// sandboxedModels is the model of a sandboxed provider, named after its
// file, once both paths are set and pass the checks Start makes.
func (c *Catalog) sandboxedModels(p ports.ProviderConfig) []string {
	if p.ExecutablePath == "" || p.ModelPath == "" ||
		fsguard.CheckSandboxFiles(p.ExecutablePath, p.ModelPath, c.protected) != nil {
		return nil
	}
	return []string{filepath.Base(p.ModelPath)}
}

func (c *Catalog) sandboxedProvider(id string) (ports.ProviderConfig, bool) {
	p, ok := c.provider(id)
	return p, ok && p.Kind == KindSandboxed
}

// Acquire makes the conversation a holder of the provider's process, started
// for the first holder. Other kinds and unknown providers are ignored. A
// refusal of the sandbox is returned as it is and holds nothing.
func (c *Catalog) Acquire(ctx context.Context, conv ports.ConversationID, provider string) error {
	p, ok := c.sandboxedProvider(provider)
	if !ok {
		return nil
	}
	c.hmu.Lock()
	defer c.hmu.Unlock()
	h, running := c.holders[provider]
	if !running {
		if c.sandbox == nil {
			return errors.New("catalog: no sandbox configured")
		}
		run, err := c.sandbox.Start(ctx, ports.SandboxSpec{
			Executable: p.ExecutablePath, ModelPath: p.ModelPath, ScratchDir: filepath.Join(c.scratch, provider),
		})
		if err != nil {
			return err //nolint:wrapcheck // the sandbox's refusal carries its own code and reaches the caller as is
		}
		h = &holder{run: run, convs: map[ports.ConversationID]struct{}{}}
		c.holders[provider] = h
	}
	h.convs[conv] = struct{}{}
	return nil
}

// Release removes the conversation from the holders of the provider's
// process, stopped with the last one. A conversation that holds nothing is
// ignored.
func (c *Catalog) Release(ctx context.Context, conv ports.ConversationID, provider string) error {
	c.hmu.Lock()
	defer c.hmu.Unlock()
	h, ok := c.holders[provider]
	if !ok {
		return nil
	}
	if _, held := h.convs[conv]; !held {
		return nil
	}
	delete(h.convs, conv)
	if len(h.convs) > 0 {
		return nil
	}
	delete(c.holders, provider)
	if err := h.run.Stop(ctx); err != nil {
		return fmt.Errorf("catalog: stopping %s: %w", provider, err)
	}
	return nil
}

// Close stops every process still held. It is idempotent.
func (c *Catalog) Close(ctx context.Context) error {
	c.hmu.Lock()
	defer c.hmu.Unlock()
	var errs []error
	for id, h := range c.holders {
		delete(c.holders, id)
		if err := h.run.Stop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("catalog: stopping %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// endpoint is the socket of the provider's running process.
func (c *Catalog) endpoint(provider string) (string, bool) {
	c.hmu.Lock()
	defer c.hmu.Unlock()
	h, ok := c.holders[provider]
	if !ok {
		return "", false
	}
	return h.run.Endpoint, true
}

func (c *Catalog) buildSandboxed(p ports.ProviderConfig, model string) (ports.LLM, error) {
	a, err := sandboxed.New(sandboxed.Config{Model: model, Endpoint: func() (string, bool) { return c.endpoint(p.ID) }})
	if err != nil {
		return nil, fmt.Errorf("catalog: %s: %w", p.ID, err)
	}
	return a, nil
}
