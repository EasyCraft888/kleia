# 0048 – Configurable contamination and session approvals in a tainted conversation

- Status: accepted
- Date: 2026-11-24
- Amends: [0005](0005-command-model.md) in part (scopes in a tainted
  conversation)

## Context

ADR 0005 and the specifications mark a conversation as tainted as soon as it
holds untrusted content. From then on, every tool with a side effect asks for
confirmation, and only "once" is offered. Most sources are untrusted: web
search, web pages, every MCP tool, plugins, emails, the semantic search,
downloaded files and imported skills. So a conversation is tainted almost at
once, and the user then confirms every call, one by one. Approving call after
call teaches the user to click without reading, which removes the protection
the rule was meant to give.

## Decision

- **Session approvals in a tainted conversation.** A tainted conversation
  offers "for this session" again. It covers both reasons a confirmation is
  asked: a tool set to Ask, and an automatic tool escalated by the taint.
  - The approval request carries `Contaminated`, whatever its reason. The
    window shows a warning and asks for a second click before approving a
    tool for the session.
  - Once-only tools (`email.send`) still ask every time, and forbidden tools
    stay forbidden.
- **Taint revokes.** Session grants are keyed by conversation, tool and taint
  state. A grant given while the conversation was sound never applies once
  it is tainted, and the taint is permanent. The core also drops those grants
  the first time it sees the conversation tainted. The user can approve the
  tool again, behind the warning.
- **Taint sources.** `command.Effects` gains `Source` (`ports.TaintSource`),
  the family of untrusted content a tool can bring. The families are
  `web_search`, `web_page`, `mcp`, `plugin`, `email`, `knowledge`,
  `downloaded_file` and `imported_skill`. A handler that raises
  `Output.External` declares its source too. An untrusted result without a
  source always taints.
- **User settings** (`contamination:` in the configuration, Settings ›
  Contamination):
  - `ignored_sources`: families that no longer taint;
  - `exceptions`: tool patterns, with the syntax of the permission rules
    (`notion.*`), whose results never taint;
  - `session_approval: false`: restores the strict rule ("once" only in a
    tainted conversation).

  The policy carries these settings (`policy.WithContamination`). The
  Command computes `Result.Contaminates`, and the agent marks the
  conversation only from it.
- **Spared content stays external.** `Result.Untrusted` is unchanged. A
  result from an ignored source, or from an exception, is still wrapped as
  external content for the model and persisted as untrusted. Only the
  conversation mark is spared.

## Consequences

- The default stays safe: every source taints, and automatic tools still ask
  in a tainted conversation. What changes by default is that the user can
  approve a tool for the session there, knowingly, after a warning and a
  second click.
- A user who turns off a source, or adds an exception, accepts that a prompt
  injection from it can trigger side effects without asking. The settings
  page says so.
- Grants stay in memory, as before. Any settings change forgets them
  (`Core.SetPolicy`).
