package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/manifest"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
	"github.com/easycraft/kleia/internal/schemaform"
)

// Options is the accepted view of one plugin. The guest does not choose the
// id, the capability set, or the module tools.
type Options struct {
	// ID is stored on the instance and becomes the tool-name segment.
	ID string
	// WASM is the guest module.
	WASM []byte
	// Capabilities is the accepted set. "modules" links kleia.mcp.
	Capabilities []string
	// ModuleTools is the accepted module-tool list.
	ModuleTools []string
	// Exports is the manifest's exports: tool suffix → "plugins" or "both".
	// An unlisted suffix is for the model only. A key tools/list does not
	// list fails Start with errcode.PluginInvalidArchive (ADR 0074).
	Exports map[string]string
	// DependencyTools are the full names (local.<dependency>.<tool>) of the
	// tools the dependencies export to plugins, resolved by the caller from
	// the installed manifests. The guest may call them through kleia.mcp,
	// like ModuleTools (ADR 0074).
	DependencyTools []string
	// Registry receives the plugin tools.
	Registry *registry.Registry
	// Core wraps each tool.
	Core *command.Core
	// MemoryLimitBytes is passed to the port. Zero selects the adapter default.
	MemoryLimitBytes uint64
}

// Plugin is a guest that has completed initialize and tools/list.
type Plugin struct {
	id       string
	reg      *registry.Registry
	accepted map[string]struct{}
	mod      ports.WasmHostModule
	guest    ports.WasmGuest
}

// Start compiles wasm, instantiates it, and registers every listed tool.
// A tool whose schema is outside the supported subset is not registered, and
// Start fails with errcode.FormUnsupportedSchema.
func Start(ctx context.Context, linker ports.WasmHost, opt Options) (*Plugin, error) {
	if linker == nil || opt.Registry == nil || opt.Core == nil {
		return nil, errors.New("host: linker, registry and core are required")
	}
	if opt.ID == "" {
		return nil, errors.New("host: plugin id is required")
	}
	p := &Plugin{
		id:       opt.ID,
		reg:      opt.Registry,
		accepted: make(map[string]struct{}, len(opt.ModuleTools)+len(opt.DependencyTools)),
	}
	for _, name := range opt.ModuleTools {
		p.accepted[name] = struct{}{}
	}
	for _, name := range opt.DependencyTools {
		p.accepted[name] = struct{}{}
	}
	mod, err := linker.Compile(ctx, opt.WASM, opt.MemoryLimitBytes)
	if err != nil {
		return nil, fmt.Errorf("host: compile: %w", err)
	}
	guest, err := mod.Instantiate(ctx, ports.WasmGuestSpec{
		PluginID:     opt.ID,
		Capabilities: opt.Capabilities,
		MCP:          p.onMCP,
	})
	if err != nil {
		_ = mod.Close(ctx)
		return nil, fmt.Errorf("host: instantiate: %w", err)
	}
	p.mod = mod
	p.guest = guest
	if err := p.handshake(ctx, opt.Core, opt.Exports); err != nil {
		_ = p.Close(ctx)
		return nil, err
	}
	return p, nil
}

// Close removes the plugin's tools and releases the guest.
func (p *Plugin) Close(ctx context.Context) error {
	if p.reg != nil && p.id != "" {
		p.reg.UnregisterPrefix("local." + p.id)
	}
	var err error
	if p.guest != nil {
		err = p.guest.Close(ctx)
	}
	if p.mod != nil {
		err = errors.Join(err, p.mod.Close(ctx))
	}
	return err
}

func (p *Plugin) handshake(ctx context.Context, core *command.Core, exports map[string]string) error {
	if _, err := callGuest(ctx, p.guest, "initialize", json.RawMessage(`{}`)); err != nil {
		return err
	}
	raw, err := callGuest(ctx, p.guest, "tools/list", json.RawMessage(`{}`))
	if err != nil {
		return err
	}
	var listed struct {
		Tools []listedTool `json:"tools"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		return fmt.Errorf("host: tools/list: %w", err)
	}
	if err := checkExports(listed.Tools, exports); err != nil {
		return err
	}
	cmds := make([]*command.Command, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		if err := schemaform.CheckSubset(tool.InputSchema); err != nil {
			return fmt.Errorf("host: %s: %w", tool.Name, err)
		}
		cmd, err := core.Wrap(&relay{
			name:        "local." + p.id + "." + tool.Name,
			description: tool.Description,
			schema:      tool.InputSchema,
			suffix:      tool.Name,
			visibility:  visibilityOf(exports[tool.Name]),
			guest:       p.guest,
		})
		if err != nil {
			return fmt.Errorf("host: %s: %w", tool.Name, err)
		}
		cmds = append(cmds, cmd)
	}
	if len(cmds) == 0 {
		return nil
	}
	if err := p.reg.Register(cmds...); err != nil {
		return fmt.Errorf("host: register: %w", err)
	}
	return nil
}

// onMCP is kleia.mcp. pluginID is the id stored at instantiation. Fields in
// the JSON that name a caller are ignored.
func (p *Plugin) onMCP(ctx context.Context, pluginID string, request []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("host: %w", err)
	}
	req, ok := requestOf(request)
	if !ok {
		return encodeError(nil, -32700, "parse error"), nil
	}
	if req.Method != "tools/call" {
		return encodeError(req.ID, -32601, "method not found"), nil
	}
	params, ok := callParams(req.Params)
	if !ok {
		return encodeError(req.ID, -32602, "invalid params"), nil
	}
	if _, ok := p.accepted[params.Name]; !ok {
		return encodeError(req.ID, -32602, "tool not accepted"), nil
	}
	inv := command.Invocation{}
	if cur, found := command.InvocationFrom(ctx); found {
		inv = cur
		inv.Chain = append([]ports.Caller{}, cur.Chain...)
	}
	inv.Chain = append(inv.Chain, ports.Caller{Kind: ports.CallerPlugin, ID: pluginID})
	res, err := p.reg.Execute(ctx, inv, ports.ToolCall{Name: params.Name, Args: params.Arguments})
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("host: %w", ctx.Err())
		}
		return nil, fmt.Errorf("host: %w", err)
	}
	if res.Status != command.StatusSuccess {
		return encodeError(req.ID, -32000, res.Text()), nil
	}
	return encodeResult(req.ID, map[string]any{
		"content": []map[string]string{{"type": "text", "text": res.Output.Text}},
	}), nil
}

func callGuest(ctx context.Context, guest ports.WasmGuest, method string, params json.RawMessage) (json.RawMessage, error) {
	body, err := encodeRequest(method, params)
	if err != nil {
		return nil, err
	}
	respBytes, err := guest.Exchange(ctx, body)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("host: %w", ctx.Err())
		}
		return nil, fmt.Errorf("host: %s: %w", method, err)
	}
	resp, err := decodeResponse(respBytes)
	if err != nil {
		return nil, fmt.Errorf("host: %s: %w", method, err)
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("host: %s: %s", method, resp.Error.Message)
	}
	if len(resp.Result) == 0 {
		return nil, fmt.Errorf("host: %s: empty result", method)
	}
	return resp.Result, nil
}

// relay is the handler Command runs after the policy check. Run is the first
// moment the guest sees tools/call.
type relay struct {
	name        string
	description string
	schema      json.RawMessage
	suffix      string
	visibility  command.Visibility
	guest       ports.WasmGuest
}

func (r *relay) Spec() command.Spec {
	return command.Spec{Name: r.name, Description: r.description, InputSchema: r.schema, Visibility: r.visibility}
}

// checkExports refuses an export key that tools/list does not list: the
// manifest cannot export a tool the guest does not have (ADR 0074).
func checkExports(tools []listedTool, exports map[string]string) error {
	listed := make(map[string]struct{}, len(tools))
	for _, tool := range tools {
		listed[tool.Name] = struct{}{}
	}
	for suffix := range exports {
		if _, ok := listed[suffix]; !ok {
			return fmt.Errorf("host: export %s: %w", suffix, errcode.New(errcode.PluginInvalidArchive))
		}
	}
	return nil
}

// visibilityOf reads a manifest export. Anything else than plugins or both
// is for the model only; the manifest already refused other values.
func visibilityOf(export string) command.Visibility {
	switch export {
	case manifest.ExportPlugins:
		return command.VisibilityPlugins
	case manifest.ExportBoth:
		return command.VisibilityBoth
	default:
		return command.VisibilityAgent
	}
}

// Effects is fixed. The host does not trust an effects declaration from the guest.
func (r *relay) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Untrusted, Source: ports.SourcePlugin}
}

func (r *relay) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	params, err := json.Marshal(toolCall{Name: r.suffix, Arguments: args})
	if err != nil {
		return command.Output{}, fmt.Errorf("host: %w", err)
	}
	result, err := callGuest(ctx, r.guest, "tools/call", params)
	if err != nil {
		return command.Output{}, err
	}
	text, err := textContent(result)
	if err != nil {
		return command.Output{}, err
	}
	return command.Output{Text: text}, nil
}
