---
name: audit
description: >-
  Senior architect audit of this repository on security, data privacy, control
  of what agents and LLMs do, architecture, and code quality. Writes a frozen
  snapshot under docs/audit and registers it in the docs index and sidebar.
  Use when the user says "audit", "audit this repository", "architecture
  audit", "security audit", or "write an audit report".
argument-hint: "[axes to keep — default all five]"
---

# Audit

You are a senior architect / expert and you have been tasked to audit this repository. The main axes of your audit are:

- security
- data-privacy
- control over what agents/LLMs do
- architecture
- code quality and good practices

Audit the repository and write a report.

If the user names a subset of those axes, audit only that subset and say so in the scope. Do not add an axis they did not ask for.

## How to review

Read the code. When a doc and the code disagree, the finding follows the code and says so. Ignore `.claude` worktrees; they are not the tree under review.

Before writing, read [docs/audit/index.md](../../../docs/audit/index.md) and the latest report it lists. The new report says what changed since that snapshot. Do not edit an older report.

State whether the test suite was re-run. A review that only read the tests says so. This is not a dynamic penetration test unless the user asked for one.

Write in English.

## Output

One new file:

`docs/audit/YYYY-MM-DD-<slug>.md`

`YYYY-MM-DD` is the date of the audit. The default slug is `architecture-security`. A narrowed audit uses a shorter slug (`privacy`, `agent-control`).

Then, in the same change:

1. Add a row at the top of the table in `docs/audit/index.md` (newest first). Link the new file with a relative `.md` link. Do not rewrite the index intro.
2. Append one item to the `Audits` list in `docs/.vitepress/config.mts` (`sidebar['/audit/']`). Text: `YYYY-MM-DD – <report title>`. Link: `/audit/YYYY-MM-DD-<slug>` with no `.md`. Leave the Index item first.

The file is a frozen snapshot. Say that in the report, and point at the index.

No `{{` in the file. VitePress treats double curly braces as a template outside fenced code.

Reply with the path of the new report. The file is the deliverable; the chat message is not a second copy of it.

## Report shape

Follow this outline, in this order. Drop a section only when the narrowed axes make it meaningless, and say why.

```markdown
# <title> — <D Month YYYY>

<One paragraph: static or dynamic, the axes, the tree reviewed, whether tests were re-run.>

This page is a frozen snapshot. A later audit adds a new dated page and a row in the [index](./index.md). It does not rewrite this one.

## Verdict

<What holds, what the live risk is, what must be fixed before the next capability that makes a latent finding exploitable.>

| | |
| --- | --- |
| High | <n> |
| Medium | <n> |
| Low | <n> |

## Since the previous audit

| Earlier finding | Status |
| --- | --- |
| <date> <id> — <title> | Still open / Fixed / Changed / Superseded by <new id> |

## Findings

| ID | Severity | Axis | Finding | When |
| --- | --- | --- | --- | --- |

### K-1 — <title>

<Severity> · <axis, using the names below> · <when: true now / latent until … / design note, not implemented>.

`<path>`

<What is true, with the mechanism. No recommendation mixed in.>

<The change, in one short paragraph.>
```

Then, still in the file:

- **Controls that already hold** — a table, control and where it is enforced.
- **What is actually built** — a table, piece / state / note. State is one of: shipped and tested, shipped, written not wired, package comment only, plan only.
- **Before the next risky change** — only the changes the findings require, grouped. Name what to keep.
- **Scope** — what was read, what was left out.

Finding ids restart at `K-1` inside each report. A finding that is the same issue as an earlier report cites that report's id in "Since the previous audit".

## Severity and axes

Severity:

- **High** — exploitable in the running app, or a defect that becomes exploitable as soon as the next planned capability ships.
- **Medium** — true in the running app, or written down in a plan that would ship the defect.
- **Low** — residual risk or quality debt that does not by itself block the next capability.

Axis, written this way in the tables:

| Prompt | Written as |
| --- | --- |
| security | Security |
| data-privacy | Data privacy |
| control over what agents/LLMs do | Agent control |
| architecture | Architecture |
| code quality and good practices | Code quality |

`When` distinguishes a live defect from a latent one. A package that is only a `doc.go` is not described as shipped.

## Format example

[docs/audit/2026-11-21-architecture-security.md](../../../docs/audit/2026-11-21-architecture-security.md) is the format to match: verdict, findings table, one section per finding with path and the change, then the controls and build-state tables.
