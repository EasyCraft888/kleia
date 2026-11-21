---
name: analyse-pr
description: Senior backend engineer / architect assessment of a GitHub PR of this repo — understands its paradigm and the capabilities it adds or enables, then answers whether it is the simplest way, whether a simpler solution keeps present and future capabilities, and what should be renamed for clarity. Fair but strict report. Use when the user says "analyse PR 85", "analyse-pr 85", "assess the PR".
argument-hint: <pr-number> [--horizontal] [--huge]
---

> **GitHub target**: the repo is `.repo` of `.claude/board.json`
> (`REPO=$(jq -r .repo .claude/board.json)`). Every `gh pr|issue` call passes
> `--repo "$REPO"`, every `gh api` call targets `repos/$REPO/…`.

Arguments: `$ARGUMENTS` — the PR number, optionally followed by
`--horizontal` and/or `--huge`, in any order.

You are a senior backend engineer / architect. Analyse that PR of the current
repository.

Read it first: `gh pr view <n> --repo "$REPO" --json title,body,files`, then `gh pr diff <n> --repo "$REPO"`,
and the files it touches in the checkout. Judge it against the documents
listed in `.product.context` of `.claude/board.json` (architecture, ADRs in
`.product.decisions`): a divergence from a written decision is a finding.

First, understand its paradigm and what it aims at achieving, which
capabilities it adds and/or allows for in the future.
If `--horizontal` is given, this PR is a horizontal slice: we know that, we
are still at the prototyping phase, so do not hold that against it. Otherwise
judge it as the vertical slice it should be.
If `--huge` is given, this PR is way too big: we know that, so do not hold
its size against it, nor recommend splitting it. Otherwise judge its size as
the thin slice it should be. A huge diff may not fit in one read: page through
`gh pr diff` by file, and read every file it touches — never assess a part
you skipped, and say so if some part stayed unread.

The questions you shall answer are:
- is this the simplest way to achieve what it does?
- can a simpler solution achieve the same result without losing present or
  future capabilities?
- should some object/functions/etc be renamed for clarity's sake?

Give me a fair but strict assessment in a report.
