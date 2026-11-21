# Setting up the board — GitHub issues

The board **is the repo**. Nothing to provision elsewhere, nothing to connect:
an authenticated `gh` + issues enabled, that's all.

## 1. Prerequisites

```bash
gh auth status          # must list the account, scopes 'repo' and 'project'
gh repo view --json hasIssuesEnabled -q .hasIssuesEnabled   # must say true
jq --version
```

The `repo` scope covers reading **and** writing issues, private repos
included — it carries the board. The `project` scope is only used for the
**projection** onto a GitHub Project (§3a): without it everything works, only
the kanban view stops following.

```bash
gh auth refresh -s project     # if the scope is missing
```

## 2. Configure

```bash
cp .claude/skills/pickup-task/config.example.json .claude/board.json
```

To fill in: `repo` (`owner/name`) and `assignee.login` (the GitHub login — the
claim lock compares against it). `labels.exclude` lists the labels that take
an issue off the board (`epic`, `documentation`): they are the human's
umbrellas, never pickable tasks.

`product` and `commands` are what make the skills and agents independent of
the repo — they name no command and no path of the product, they read these
two blocks:

```json
"product": {
  "name": "MyProduct",
  "summary": "The product in one sentence: for whom, what, on which stack.",
  "context": ["README.md", "docs/architecture.md", "docs/adr/"],
  "decisions": "docs/adr/",
  "acceptance": { "main": "features/" }
},
"commands": {
  "install": "<install dependencies>",
  "check": "<full gate, same as CI>",
  "test": "<all tests>",
  "acceptance": "<Gherkin scenarios, accepts a path>",
  "lint": "<lint>", "format": "<format>",
  "dev": "<run the app>", "build": "<build>"
}
```

- `product.summary` frames the `senior-pm`; `product.context` lists the
  authoritative documents (the `tech-lead` and `pr-reviewer` reread them
  before deciding); `product.decisions` is where a new decision is recorded;
  `product.acceptance` says where the `.feature` files live (plain paths or
  globs).
- `commands.*` run from the worktree root (`cd "$WT" && <cmd>`). `check` is
  the gate before commit and PR: it must equal the CI. A key with no meaning
  in the repo is omitted; a skill that needs it reports it instead of
  improvising a command.

`labels.*`: change them only before the first `bootstrap`. After that, the
labels exist on the repo and renaming them would break reading the board.

## 3. Create the state labels

```bash
.claude/skills/pickup-task/scripts/board.sh bootstrap --dry-run   # first
.claude/skills/pickup-task/scripts/board.sh bootstrap             # then
```

This creates `status:ready`, `status:inProgress`, `status:inReview`,
`status:blocked` and `awaiting-human`. Once per repo, and that's it: the
tasks' content already lives in the issues, **nothing to copy elsewhere**.

The `epic:*` and `priority:*` labels are created as you go, by hand or with
`gh label create` — they carry business meaning (which epic the task belongs
to, which position in the intended order), not state.

## 3a. The projection onto a GitHub Project (optional)

The board is **computed**; it is not arranged. But a human wants to see it in
columns, and GitHub cannot draw a kanban from labels: it takes a GitHub
Project. So we feed it as a **projection** — the labels are authoritative,
the card follows, nothing ever reads the project back to decide.

```bash
gh project create --owner <login|org> --title "<title>" --format json   # once
# or an existing project: gh project list --owner <login|org>
```

Then the `project` block of `.claude/board.json`:

```json
"project": {
  "enabled": true,
  "owner": "<login|org>",
  "number": <n>,
  "fields": { "status": "Status", "priority": "Rank", "epic": "Epic" },
  "columns": {
    "ready": "Ready",          "inProgress": "In progress",
    "inReview": "In review",   "blocked": "Blocked",
    "done": "Done",            "awaitingHuman": "Blocked"
  },
  "order": ["Backlog", "Ready", "In progress", "In review",
            "Done", "Blocked"],
  "terminal": []
}
```

```bash
.claude/skills/pickup-task/scripts/project.sh bootstrap --dry-run
.claude/skills/pickup-task/scripts/project.sh bootstrap
.claude/skills/pickup-task/scripts/project.sh sync        # places the cards
```

`bootstrap` **completes** the columns of the `Status` field without touching
the existing ones — rewriting the option list from scratch would wipe the
column of every card already placed — and creates the priority field
(`fields.priority`, number; an existing single-select `Priority` field stays
the human's) and the epic field (`fields.epic`, single select, fed from the
`epic:*` labels). If the project already has columns or an epic field under
other names (`Todo`, `In Progress`, `Épic`…), map them in `columns` and
`fields` rather than creating duplicates.

Three things to know:

- **`terminal` belongs to the human.** No skill write enters a terminal
  column, and none moves a card out of it. Leave the list empty unless
  needed: `done` goes in `columns.done`, which the skill can observe.
- **The project doesn't open as a kanban.** No API drives a view's *layout*:
  once the cards are placed, open the project and switch **Layout → Board**
  once, by hand.
- **An issue missing from the project is added** at the first `place` or
  `sync`: a ticket opened afterwards joins the board on its own.

`enabled: false` disables everything: `place` and `sync` become no-ops, and
nothing requires the `project` scope any more.

**Writing a task** means opening an issue from GitHub, titled
`[<ID>] <title>` with the id first (the SKILL's *naming contract*;
`<ID> · <title>` is read too). The body carries the acceptance criterion, the
demo path, the scope and the out of scope; dependencies are the issue's
`blockedBy` relationships (or, with `"dependencies": "marker"`, a
`<!-- backlog: deps=E7-1,E7-3 -->` marker at the end of the body, which
`board.sh dep` can write).

## 4. Check

```bash
.claude/skills/pickup-task/scripts/board.sh doctor
.claude/skills/pickup-task/scripts/board.sh queue
.claude/skills/pickup-task/scripts/preflight.sh
```

`doctor` looks for duplicate ids, dependencies on an unknown task, cycles,
open issues with no status label or several, duplicate `inProgress` tasks —
and above all **open issues outside the board**: a title without the
`[<ID>] ` prefix, on an issue that is neither an epic nor docs, is almost
always a task someone forgot to name.

## 5. Isolation: one worktree per task

`worktree` block of `.claude/board.json`:

```json
"worktree": {
  "enabled": true,
  "dir": ".claude/worktrees",
  "copy": [".env", ".env.local"],
  "postCreate": ["<install dependencies, see commands.install>"],
  "removeAfterPr": true
}
```

- `dir` is relative to the **main** checkout — whichever checkout calls the
  script, the worktrees all end up there, never nested inside one another.
  It must be **gitignored** — `.gitignore` carries `.claude/worktrees/` — and
  excluded from lint if there is any.
- `copy` must list only files **ignored by git**: a fresh worktree has no
  `.env`, but copying a tracked file there would make it dirty from birth.
  The script refuses to copy a tracked file and says so.
- `postCreate` runs in the worktree, at creation only — usually
  `commands.install`. Its cost is paid once per task.

```bash
.claude/skills/pickup-task/scripts/worktree.sh list      # who occupies what, here and now
.claude/skills/pickup-task/scripts/worktree.sh doctor    # forgotten or dirty worktrees, or whose PR is merged
.claude/skills/pickup-task/scripts/worktree.sh remove <id>
```

`remove` refuses while uncommitted changes or unpushed commits remain — on
purpose: a task worktree is the only place that work exists.

`enabled: false` restores the old behaviour (everything in the current
checkout). Only if `git worktree` is not an option.

## What GitHub tolerates

| Pot | Limit | What a pickup consumes |
|---|---|---|
| reads (`core`) | 5,000 / hour | ~15 |
| creations (issues **and** comments) | 500 / hour, 80 / minute | ~8 |
| search (`gh search`) | 30 / minute | 0 — we filter with `gh issue list` |

Creating a full backlog (thirty or so issues with their labels) costs ~150
writes: the only time the creations pot shows. A `--drain` of 3 tasks costs
~25. `preflight.sh` shows the quota left and refuses the pickup below 200
reads left.

## What doesn't exist

- **No markdown backlog.** The repo is the only source of truth: the issue
  body *is* the authored content. No chance to diverge. The GitHub Project
  (§3a) changes nothing: it is downstream, never upstream — a **projection**
  nobody reads to decide, and that `project.sh sync` recomputes in full.
- **No state file.** The state lives in the labels, so in no checkout: that
  is what makes worktrees and restacks safe.
- **No third-party integration to check.** `Closes #N` is native GitHub — but
  it only closes the issue on a merge into the default branch, so
  reconciliation stays the safety net (SKILL §2).
- **No daily quota.** GitHub counts per hour and separates reads from writes,
  unlike SaaS connectors whose daily quota included reads.
