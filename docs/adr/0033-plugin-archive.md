# 0033 – Plugin archive format

- Status: superseded by [0086](0086-refocus.md)
- Date: 2026-11-21

## Context

[ADR 0003](0003-wasm-plugins.md) makes WebAssembly the default plugin
format and says a plugin is distributed as one archive. It does not say
what is inside that archive. Install has to reject a file before anything
is loaded: the file the user picked is only read, the module is not
compiled, and a plugin that asks for something this epic cannot provide
is refused up front.

Generated settings forms already have a schema subset
([ADR 0009](0009-generated-forms-json-schema.md)). A plugin configuration
has to use that subset, or the settings screen would render a form the
application cannot show.

## Decision

**A plugin archive is a zip file.** `plugin.yaml` sits at the archive
root. `bin/plugin.wasm` is required and non-empty. The application reads
the archive and does not compile the module while checking the format.

**`plugin.yaml` fields:**

- `id` matches `^[a-z][a-z0-9_]*$`. No dots: the id becomes the tool-name
  segment.
- `version`, `description` and `author` are non-empty.
- `type` is only `wasm`. `privileged` and `remote` are refused.
- `capabilities` is a list of strings. A capability is accepted only when
  it is in the set the caller passes. Any other capability is refused.
  This decision does not list the capabilities that exist. An empty list
  is valid.
- `module_tools` is a list of tool names matching
  `^[a-z0-9_]+\.[a-z0-9_]+$`. They are not checked against the registry.
- `domains`: a non-empty list is refused. This epic has no network host
  function. Empty or absent is valid.
- `config_schema` is a JSON Schema object, and it is required. It is
  checked with `schemaform.CheckSubset` (ADR 0009). A schema outside the
  subset refuses the archive. An absent schema refuses the archive.
- `ui_schema` is optional. When present, it is a JSON object. It is not a
  second schema language.
- `labels` is an optional map of locale to string. Only `en` and `fr` are
  accepted. `description_i18n` follows the same rule. The untranslated
  `description` stays the fallback.

**Paths.** Entries are relative, slash-separated names. A path that
escapes the archive root — absolute, a colon, a backslash, or a `..`
segment that leaves the root — is refused. A file under `ui/` is refused:
this epic has no plugin UI.

**Errors** are codes, with parameters, never human text:

- `plugin.invalid_archive` — not a zip, missing `plugin.yaml`, missing or
  empty `bin/plugin.wasm`, a bad id, version, author or description, or a
  path that escapes;
- `plugin.unsupported_type` — parameter `type`;
- `plugin.ui_unsupported`;
- `plugin.capability_unavailable` — parameter `capability`;
- `plugin.network_unavailable`;
- `form.unsupported_schema` — the configuration schema is outside the
  ADR 0009 subset. This is the existing code, not a new one.

The reader is `internal/plugins/manifest`. It does not import an adapter
and it does not instantiate the module.

## Consequences

- Install can reject an archive before a module is instantiated.
- Privileged processes, remote servers and plugin UI are outside this
  format. A later decision has to add them, not a looser parser.
- The capability catalogue stays with the caller. The archive check only
  compares the manifest to the set it was given.
- Plugin settings reuse the generated-form subset, so one schema language
  covers modules and plugins.
