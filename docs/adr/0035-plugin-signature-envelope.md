# 0035 – Plugin signature envelope

- Status: superseded by [0086](0086-refocus.md)
- Date: 2026-11-22

## Context

[ADR 0033](0033-plugin-archive.md) fixes the zip a plugin is distributed
as. [ADR 0003](0003-wasm-plugins.md) says a published archive carries a
signature. Install has to tell a plugin built on this machine from a
plugin someone else signed, and it has to do that before the module is
started. The private key that signs local plugins must not land in
`config.yaml`, in a log, or in an error string.

Where an accepted key is remembered is
[ADR 0032](0032-plugin-acceptance-marker.md). This decision fixes the
bytes that are signed and the YAML names.

## Decision

**Algorithm.** Ed25519 (`crypto/ed25519`). The signed message is the exact
zip bytes of the archive. The detached signature file is `plugin.sig`,
next to `plugin.zip`. It is YAML:

```yaml
version: 1
public_key: <standard base64 of the 32-byte public key>
signature: <standard base64 of the 64-byte signature>
```

**Machine key.** The private key is created the first time an unsigned
archive is installed. It is stored under the secret ref `plugin/machine`,
which is a valid `ports.SecretRef`. The stored value is the standard
base64 of the 64-byte Ed25519 private key. The public half is derived
when verifying and is not stored as a secret. The private key is never
written to `config.yaml`, to a log, or into an error string.

`ports.Secrets` stays get-only. The signing package has its own store
interface, with Get and Set. The system keychain implements that
interface. Tests use an in-memory store and do not call the keychain.

**The file the user picked is only read.** An unsigned archive is copied
to `<plugins dir>/<id>/plugin.zip`, and `plugin.sig` is written there
with the machine key. The copy is the class `local`. If signing fails,
the copy is removed. A signature that does not verify returns
`plugin.invalid_signature`, leaves nothing under that plugin directory,
and is not re-signed. A signature that verifies under another key is
copied with its existing `plugin.sig` unchanged.

**Settings YAML**, round-tripped by `internal/adapters/yamlconfig`:

- `plugins.<id>.accepted_key` — standard base64 of the public key. Empty
  or absent means this plugin was not accepted. This is a host field, a
  sibling of `capabilities`, not a field inside `config`.
- `trusted_plugin_keys` — a list of standard base64 public keys, at the
  root of the settings file.

Comparison is by decoded key bytes, not by the author string.

## Consequences

- A local plugin can be installed again on this machine without a dialog,
  because the machine key is still the machine key.
- Another author's valid signature is kept as they signed it. Install
  does not re-sign it with the machine key.
- The acceptance marker and the trust list are settings, so one save
  persists a revocation of both
  ([ADR 0032](0032-plugin-acceptance-marker.md)).
