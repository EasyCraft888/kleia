# 0032 – Plugin acceptance marker

- Status: superseded by [0086](0086-refocus.md)
- Date: 2026-11-22

## Context

[ADR 0035](0035-plugin-signature-envelope.md) signs a plugin archive. A
signature that verifies still has to say whether this installation should
start the plugin. The user can accept one plugin, or trust the key for
every plugin it signs. Those are different decisions. The plugin's own
configuration document is the user's settings for that plugin, rendered
from its schema. The trust list is not a per-plugin fact.

Loading a plugin has to choose among the machine key, a trusted key, a key
this plugin already accepted, any other valid key, and an invalid
signature. Revoking a key has to undo both the trust and every acceptance
of that key, without keeping a denylist of rejected authors.

## Decision

**Accepting one plugin stores the verified public key on that plugin's
settings entry, beside its capabilities.** The field is
`plugins.<id>.accepted_key`
([ADR 0035](0035-plugin-signature-envelope.md)). It is not written inside
the plugin's configuration document, and it is not an entry on the trust
list.

**On load, classification is data: a class, an accepted flag, and the
verified public key.** It is never a sentence. The order is:

1. The machine key is the class `local` and accepted. It does not warn.
2. A key on the trust list is the class `trusted` and accepted. It does
   not warn.
3. The same plugin id, with a stored `accepted_key` equal to the verified
   key, is the class `untrusted` (the unknown author) and accepted, so the
   caller starts it with no dialog.
4. Any other valid key is the class `untrusted` and not accepted. It does
   not start, and the caller shows the warning.
5. An invalid signature is refused. The installed copy is not replaced.

A different plugin id signed by the same key, with no marker of its own,
is not accepted. Replacing the installed copy with a signature under
another key does not match the stored key, so it is not accepted, and the
stored key is not overwritten.

**Revoking a key** removes that key from the trust list and clears
`accepted_key` on every installed plugin whose stored key is that one.
Both edits are made on one settings value and are persisted by one save.
No denylist is kept.

Keys are compared by their decoded bytes, not by the author string. The
YAML names are fixed by ADR 0035.

## Consequences

- The acceptance screen and the lifecycle that starts or warns are later
  tickets. They read this classification; they do not invent another store.
- Forgetting a key is revocation. There is no list of rejected keys to
  consult.
- The machine key never needs a marker. It is local because it is the
  machine key.
