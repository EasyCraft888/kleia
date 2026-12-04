# 0098 – A light model for the core micro-features

- Status: accepted (supersedes in part [0070](0070-summary-of-commands-to-confirm.md):
  the model that writes the summary and its switch)
- Date: 2026-12-05
- Cites: [0005](0005-command-model.md), [0057](0057-provider-choice-per-capability.md),
  [0065](0065-self-hosted-toolkit.md), [0084](0084-toolkit-gateway-over-grpc.md),
  [0086](0086-refocus.md)
- Extends: [0057](0057-provider-choice-per-capability.md)

## Context

Some small features of the core ask a model for a few words: the
suggestion of the next message, the title of a conversation, the summary
of a command to confirm ([ADR 0070](0070-summary-of-commands-to-confirm.md)). Today the
summary runs on "the first local model, otherwise the default model", so
with a remote default model each one costs a call to the user's main, slow
and expensive model, and the other features would do the same.

A fast and cheap model is enough for them. The toolkit stack can serve one
next to its other services (Qwen3 4B in llama-server,
[plan](../plans/managed-toolkit.md#micro-feature-models)), and a user
without a toolkit can name any small model of their providers. These
features help but are never needed to finish a task, so they must cost
little, fail quietly, and never stand in the way.

F9's `fast` tier (F9-5, #208) planned to serve these calls by routing; it
mixes two needs, the routing of the conversation and the auxiliary calls.

## Decision

**One light model, a fifth capability.** `light_model` joins the
capabilities of [ADR 0057](0057-provider-choice-per-capability.md): its
setting embeds a `ports.CapabilityChoice` (a provider of
`Settings.Providers` and a model, or `kleia_toolkit`). There is one light
model for every micro-feature, not one per feature.

- **The Kleia toolkit is preselected when it offers one.** When the
  configured toolkit advertises the light model in `Toolkit.Info`, an
  unset choice means the toolkit. The user can pick any configured provider
  and model instead.
- **No default without a toolkit.** Without a toolkit that advertises it,
  an unset choice is no light model: the field is empty, and the switches
  cannot be turned on until a model is chosen.

**One switch per feature, three states.** Each micro-feature (suggestions,
titles, command summaries, and the next ones) has its switch:

- absent from the settings file: it follows the situation's default, on
  with the toolkit's light model, off otherwise;
- `true` or `false`: the user's explicit choice, kept when the toolkit is
  added or removed.

Only a value that differs from the situation's default is written, as for
`subagents.agents`.

**The deliberate exception to "never a hidden default".** ADR 0057 uses a
provider only once the user picked it. Here the features are on by default
with the toolkit: the toolkit was chosen explicitly by the user, the calls
stay on that toolkit, and the features send nothing a conversation on the
toolkit would not. Without a toolkit nothing is on and nothing is chosen.

**Short calls only.** A feature joins the light model when its input is
short (at most 2,000 tokens), its answer short (at most 150 tokens), and
it is useful but never needed to finish a task. The compaction of long
conversations and the summaries of large attachments stay on their current
model.

**One core helper.** A micro-feature gets its light model from one helper
of the core, which returns the model or none, cuts the input to the cap,
caps the answer, and prices and records each call with no conversation (as
ADR 0070 does today). It replaces the rule "the first local model,
otherwise the default model".

**No fallback.** A light model call that fails or does not answer in time
shows nothing: no error reaches the user, and Kleia never retries on
another model, the main one included.

**The toolkit contract.** `kleia.toolkit.v1`, which only grows
([ADR 0084](0084-toolkit-gateway-over-grpc.md)), gains one generic method,
`LightModel.Complete`: a system prompt and messages in, text out; no tools,
no streaming.

- The gateway enforces the caps: an input over 2,000 tokens is rejected
  with an error code; the answer is capped at 150 tokens whatever the
  client asks.
- The gateway applies a per-key rate limit, answered with an error code.
- The gateway logs no prompt and no answer.
- `Toolkit.Info` advertises the light model only when its upstream is
  configured.
- The prompts live on the desktop: a new micro-feature needs no toolkit
  redeploy.
- The model is Qwen3 4B Q4_K_M in llama-server, thinking off, kept loaded,
  4 slots, an upstream of the gateway like the others (compose and
  `setup.sh` included). No "managed vs self-hosted" setting: any toolkit
  that advertises the light model offers it.

**The command summary moves to the light model.** `explain` (ADR 0070)
writes its summary with the light model and its switch, which replaces
`explain_commands`; an existing `explain_commands` value is carried over as
the switch's explicit value. The rest of ADR 0070 holds: the raw command
is always shown, the policy decides, the summary is never journaled.

**F9-5 is replaced.** The light model, not F9's `fast` tier, serves the
auxiliary calls. F9's tiers only route the conversation.

### Privacy and trust

- **Switching a feature on is the user's consent** to send what it sends:
  there is no automatic restriction on where the content goes. Each
  switch's hint says what is sent (the end of the conversation for
  suggestions and titles, the command for summaries). Accepted risk: a
  conversation on a local model with a remote light model sends its last
  turns out.
- **The answer is untrusted.** The text given to the light model can carry
  instructions that steer it. Its answer is shown as plain text, capped in
  length, and never acts: a summary, a suggestion or a title is advice,
  never a gate ([ADR 0005](0005-command-model.md)). A suggestion is text the
  user accepts and sends; it is never sent on its own.

## Consequences

- With a toolkit that serves it, the micro-features work out of the box at
  no cost of the main model.
- Without a toolkit, they stay off until the user picks a light model and
  switches each one on.
- A slow or broken light model is invisible: the features simply show
  nothing.
- The toolkit gains an upstream (about 3 GB of VRAM) and the gateway a rate
  limit per key.
- Some micro-features may wait for their caller: the command summary has no
  caller since ADR 0086 until a command tool comes back (F16, #648).
