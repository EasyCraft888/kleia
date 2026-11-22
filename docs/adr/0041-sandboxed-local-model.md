# 0041 – Sandboxed local model: what the process may touch

- Status: accepted
- Date: 2026-11-23

## Context

E20 lets the user run a chat model that Kleia starts itself, in a process
that cannot open a connection of its own. LM Studio and Ollama are processes
Kleia does not own; incognito ([ADR 0036](0036-incognito-mode.md)) stops
Kleia recording, not a model process sending a prompt out; the embedder of
semantic search ([ADR 0014](0014-local-semantic-search.md)) embeds text and
is not confined. This record fixes the boundary before any process exists, so
that the supervisor, the chat provider and the settings share one contract.

## Decision

- **Tools stay where they are.** A tool call in the completion is parsed by
  the domain and run as a Command on the agent loop, outside the sandbox,
  through policy → Command → journal ([ADR 0005](0005-command-model.md)). The
  results are written into the next request. Nothing is executed inside the
  sandbox, and the model gets no second channel beside the tools.
- **What the process may touch.** The executable and the model file, both
  read-only, and a scratch directory Kleia owns, the only place it may write.
  No outbound network, no read of the user's files, no write elsewhere. The
  only input is what Kleia sends (prompt, history, tool definitions, tool
  results); the only output is the completion stream.
- **Port.** `ports.Sandbox.Start(ctx, SandboxSpec) (SandboxRun, error)`.
  `SandboxSpec` carries the executable, extra arguments, the model path and
  the scratch directory. `SandboxRun` carries the endpoint Kleia chose, a
  token (empty here: the socket is the access control) and `Stop`. The fake is
  `ports/sandboxtest`.
- **Endpoint.** A unix socket whose path Kleia chooses (the server is given a
  `--host` path ending in `.sock`). The profile allows no outbound or inbound
  network of any kind; the single exception is binding a unix socket inside
  the scratch directory, because the server must listen on it. The process
  cannot listen on or reach a TCP port.
- **Lifetime.** The process is reference-counted by conversation: a
  conversation pinned to the sandboxed model takes a reference, the process
  stops when the last one leaves. No idle timer.
- **CPU only.** The profile has no Metal or GPU allowance; the model runs on
  the CPU and may be slow.
- **Platforms.** macOS (Seatbelt) only. Elsewhere `Start` fails with
  `sandbox.unavailable` (parameter `os`) and spawns nothing.
- **Error codes.** `sandbox.unavailable` (`os`), `sandbox.executable_missing`,
  `sandbox.model_missing`, `sandbox.model_protected`. A missing program has
  its own code because `sandbox.unavailable` carries only the operating
  system.
- **Readiness.** The supervisor assumes the program is llama-server
  compatible and answers `GET /health` once the model is loaded; it waits for
  that before returning the run.
- **A crash of Kleia may leave the process running.** The profile still
  confines it. Another local process that can open the socket is out of
  scope.
- **What "no leak" means.** The sandboxed process has no way to send data off
  the machine on its own. It does not mean nothing leaves: a tool the user
  allowed (email, web search) can still send data, and that stays a decision
  of the validation policy, not of the sandbox. The sandbox does not disable
  tools. A conversation using the sandboxed model does not send its prompts
  or tool results to a remote provider.

## Consequences

- E20-2 (supervisor), E20-3 (chat provider) and E20-4 (settings) build on
  one port and four codes that are never renamed.
- The indicator in the interface says this model cannot open a connection of
  its own; it never claims that nothing leaves the machine.
- Linux and Windows sandboxes, a GPU allowlist and an embedded binary are
  later decisions.
