# 0074 – Plugin dependencies and exports

- Status: accepted
- Date: 2026-11-26
- Extends: [0033](0033-plugin-archive.md) (two manifest fields),
  [0034](0034-wasm-host-abi.md) (what `kleia.mcp` accepts, tool visibility)
- Supersedes: the [specifications](../design/specifications.md#dependencies)
  line "No plugin calls another plugin directly: the agent orchestrates"

## Context

The specifications said no plugin calls another: the agent orchestrates.
That forces a plugin that needs another one's data (a planner that reads
contacts) to hand the work back to the model, which then has to be offered
tools meant only for plugins. ADR 0034 already lets a guest call module
tools through `kleia.mcp`, through the security core, with the chain
`[agent, plugin]`, against a list the user accepted at install. A call to
another plugin's tool can take the same path.

What must hold: the callee chooses what it shares, never the caller; a
tool meant for plugins is not offered to the model; the target's own
permission rule applies; the guest never chooses its identity or the
visibility of its tools; an install that cannot work is refused with a code
naming the plugin at fault.

## Decision

**Manifest.** `plugin.yaml` gains two optional fields.

```yaml
capabilities: [modules]
dependencies:
  - id: contacts
    version: "^1.0.0"
exports:
  lookup: plugins
  share: both
```

- `dependencies`: a list of `{id, version}`. The id follows the plugin id
  pattern, is not the plugin's own and appears once. The plugin's own
`version` must be `MAJOR.MINOR.PATCH`, each part at most 10⁹ (so a range
bound cannot overflow). The range is a simple
  semver range: `X.Y.Z` (that version), `~X.Y.Z` (same minor), `^X.Y.Z`
  (same major; same minor under 1.0.0; same patch under 0.1.0), as npm
  reads them; no pre-release, no comparator, no union. A non-empty list
  needs the `modules` capability, since `kleia.mcp` carries the calls; no
  new capability is added. Anything else refuses the archive with
  `plugin.invalid_archive`.
- `exports`: tool suffix → `plugins` (other plugins only) or `both`
  (plugins and the model). An unlisted tool is for the model only. Another
  value refuses the archive. The keys are checked against the guest's
  `tools/list` at the install preview and at every start: a key the guest
  does not list refuses it with `plugin.invalid_archive`.

**Visibility.** `command.Spec.Visibility` says who may call a tool:
`VisibilityAgent` (the zero value), `VisibilityPlugins`, `VisibilityBoth`.
The host sets it on each relayed tool from the manifest's `exports`, never
from the guest. The registry leaves a plugins-only tool out of `Tools` and
`Offered`; `Registry.Execute` answers `unknown_tool` for it when the last
caller of the chain is not a plugin, before its Command runs (no policy,
no approval, no journal). In defence in depth, it also answers
`unknown_tool` when a plugin calls a `local.*` tool for the model only, so
an allowed set gone stale never reaches a tool no longer exported; module
tools keep the accepted-list rule of ADR 0034.

**Calls.** `host.Options.DependencyTools` holds the full names
(`local.<dependency>.<suffix>`) of the exports to `plugins` or `both` of
the plugins this one depends on, resolved by the caller from the installed
manifests (`manifest.DependencyTools`). The host merges them into the
names `kleia.mcp` accepts, next to `ModuleTools`. The set is static from
the start: a dependency's unexported tool, another installed plugin's
export, or any other name gets JSON-RPC `-32602` and `Registry.Execute` is
not called. An accepted call goes through `Registry.Execute` with the
chain `[agent, plugin]`, as ADR 0034 says for module tools.

**Confused deputy and callee isolation hold by construction.** The policy
resolves on the target tool's own name: a `confirm` export still asks the
user when an `auto` plugin tool triggers it, and the approval request and
the journal carry the chain. A refused, forbidden or unknown call never
reaches the dependency's guest: the relay's `Run` is the first moment it
sees `tools/call`.

**No start ordering.** A plugin starts whether or not its dependencies
run. A call to a dependency that is not running finds no tool: the
registry answers `unknown_tool`, the guest gets JSON-RPC `-32000`, nothing
is journaled.

**Install.** At preview, before anything is staged, the installer reads
each dependency's installed manifest (one installed version per id):

- not installed → `plugin.dependency_missing` {`dependency`, `range`};
- version outside the range → `plugin.dependency_incompatible`
  {`dependency`, `range`, `installed`};
- one of them leads back, through the installed manifests, to the plugin
  being installed → `plugin.dependency_cycle` {`dependency`, `range`},
  naming the plugin's own dependency the cycle goes through. A plugin no
  longer installed ends that path; each plugin is walked once.

The interface maps the codes to locale keys (en, fr); there is no offer to
install the missing plugin (there is no catalog). The preview lists the
declared dependencies and the dependency tools, next to the module tools.
An update asks for a new agreement also when the set of dependency ids
or the set of exported tools grows; a changed range, or an export moving
between `plugins` and `both`, does not (whether the model also sees a tool
is no consent: every unlisted tool is the model's).

**Kind rules (recorded for [#354](https://github.com/EasyCraft888/kleia/issues/354), not enforced here).**
"Dependencies are constrained by plugin kinds (#354): a restricted kind
(`embedder`, LLM provider, `vector_store`) is injected by the host only and
cannot be a dependency; some kinds (web search, transcription) cannot
declare dependencies. Everything else is importable unless its kind is
explicitly restricted." The manifest has no `kind` field yet; E31 enforces
these rules at the install dependency check.

## Consequences

- Dependencies are resolved by plugin id only: no signer is pinned, so any
  plugin installed under that id satisfies them.
- Reinstalling a dependency at a version outside a dependent's range, or
  removing an export a dependent uses, is not checked yet (→ the
  uninstall/disable/update ticket).
- A plugin calls another one's tools only when the callee exports them and
  the caller declared it; the user sees both at install.
- **A→B works through the host; the app runs one plugin at a time until a
  supervisor exists.** `cmd/assistant` starts no plugin supervisor: the
  installer starts the plugin the user just accepted, with its
  `DependencyTools` resolved from the installed manifests, and closes the
  one it started before. In the app, a dependency is therefore not running
  next to its dependent, and the dependent gets `-32000` from its tools.
  The framing's "after a dependency is reinstalled, the supervisor runs
  Off/On on its enabled dependents" waits for that supervisor.
- The transitive capabilities of the dependencies are not rolled up on the
  consent screen (slice 2).
- There is no uninstall or disable action yet, so nothing guards removing a
  plugin others depend on; the cycle walk skips a dependency no longer
  installed.
- A plugins-only tool never reaches the model, even through a sub-agent:
  sub-agents read `Registry.Offered`.
