# CLAUDE.md

Kleia is a desktop assistant that acts as an executive assistant (notes,
tasks, emails, files, web search, generated UIs). It talks to several models
(Claude, OpenAI, OpenRouter, LM Studio, Ollama) and runs every tool locally behind a security
core. Go backend in hexagonal architecture; Wails v3 + React + strict
TypeScript interface.

Read before deciding anything non-trivial:
[README](README.md) ·
[architecture](docs/guide/architecture.md) ·
[contributing](docs/guide/contributing.md) ·
[specifications](docs/design/specifications.md) ·
[design brief](docs/design/design-brief.md) ·
[ADRs](docs/adr/README.md).

## Commands

```sh
task check                 # lint + tests + build in parallel — what CI runs; green before any commit/PR
task test                  # Go (-race) + frontend tests
task test:acceptance       # Go Gherkin scenarios (features/)
go test ./internal/acceptance/ -godog.tags=@E2-5   # one ticket's scenarios
KLEIA_ACCEPTANCE_SHARDS=1 go test ./internal/acceptance/  # no parallel shards (debugging)
task lint                  # golangci-lint (+ hex boundaries, go mod tidy) + typecheck + ESLint + Prettier check + knip
task fmt                   # format Go (golangci-lint) and frontend (Prettier)
task dev                   # run the app with hot reload
task docs:build            # docs site; fails on a dead link
task vulncheck             # govulncheck (needs the network)
pnpm --dir frontend test   # frontend tests only
```

## Architecture rules

- Hexagonal core: `internal/domain`, `internal/ports`, `internal/command`,
  `internal/registry`, `internal/fsguard`, `internal/appdirs` never import
  adapters, modules, plugins or Wails. Enforced by depguard in
  `.golangci.yml`.
- The composition roots are `cmd/assistant` (the desktop) and
  `cmd/toolkit-gateway` (the Kleia toolkit gateway, ADR 0084).
  `internal/gateway` is the gateway's hexagonal core: standard library,
  `internal/ports` and `internal/errcode` only (no adapter, gRPC, Redis or
  `pkg/toolkitpb`); the desktop core and it never import each other.
  Enforced by depguard.
- `task proto` regenerates `pkg/toolkitpb` from `proto/` (committed);
  `kleia.toolkit.v1` only grows (`buf breaking`).
- Every tool call goes through the security core (policy → Command →
  journal); see [ADR 0005](docs/adr/0005-command-model.md).
- Frontend: `app/` (shell), `features/<name>/` (imported only through its
  `index.ts`, never from another feature), `shared/` (imports neither
  `features` nor `app`). Wails bindings/runtime only inside an `api/` folder.
  A feature folder is kebab-case, keeps only `index.ts` and tests at its
  root, and its code in `api/`, `components/` or `model/` (one subfolder at
  most). Enforced by the ESLint rules `kleia/feature-boundaries` and
  `kleia/feature-structure` (`frontend/eslint-rules`).
- UI stack: Tailwind, shadcn/ui copied into `frontend/src/shared/ui`, Lucide
  icons (see epic E7).

## Language

[ADR 0008](docs/adr/0008-english-repository-language.md):

- **Everything is English**: file and folder names, identifiers, comments,
  test names and messages, docs, Gherkin (`# language: en`), commits,
  issues, PRs.
- **UI text only through locale files**: `en` source, `fr` translation. No
  literal string in components or `aria-*`.
- **The backend returns error codes + params, never human text**; the
  frontend maps codes to locale keys.
- The repository was migrated to English by epic E14. New French text is only
  allowed in `fr` locale files, `docs/user/fr/` and deliberate test data.

## Naming

- **Names are whole words**: no one-letter names and no abbreviations
  (`job` not `j`, `config` not `cfg`, `request` not `req`), including
  receivers (`func (queue *queue)`). Allowed: `ctx`, `err`, `ok`, `id`,
  `mu`, `wg`, `t *testing.T`, `i` as a loop index. Rules in
  [contributing](docs/guide/contributing.md#naming).
- The `varnamelen` linter enforces it on `internal/gateway`,
  `cmd/toolkit-gateway` and `internal/adapters`. New code everywhere follows
  the rule.

## Tests

- Unit tests next to the code (`_test.go`, `*.test.ts(x)`); acceptance
  scenarios in Gherkin, tagged with their ticket (`@E7-3`). A ticket is done
  only when its acceptance criteria are covered by scenarios
  ([ADR 0007](docs/adr/0007-test-strategy.md)).
- Go: `features/<domain>/*.feature`, steps in `internal/acceptance`.
  Frontend: `.feature` next to the component, steps in
  `<behaviour>.feature.test.tsx`.
- Drive the core through its ports and reuse the doubles: `commandtest`,
  `llmtest`, recorded provider responses in
  `internal/modules/providers/*/testdata/`.
- Coverage minimums, enforced by `task test`: Go 85% of statements (unit +
  acceptance, `GO_COVERAGE_MIN` in `Taskfile.yml`, checked by
  `tools/covercheck`), frontend 70% on every metric
  (`frontend/vitest.config.ts`). Never lower them without asking.
- The suite is strict (an undefined step fails). `@wip`, `@network`,
  `@system-keychain` are excluded by default.

## Docs

- A change to the interface updates its user-guide page: English source in
  `docs/user/`, French translation in `docs/user/fr/` (a page without
  translation falls back to English), order in `docs/user/toc.json`; adding a
  page = English page + French page + toc entry. Rules in
  [contributing](docs/guide/contributing.md#writing-the-user-guide).
- A new architecture decision is a new ADR + a row in `docs/adr/README.md` +
  an entry in the `docs/.vitepress/config.mts` sidebar.
- VitePress interprets double curly braces everywhere except fenced code
  blocks.

## Git

- Conventional Commits, in English, ticket as scope: `feat(E7-1): app shell`.
- **Ask each time** whether to commit on `main` or to open a branch + PR
  (`ci-ok` gates `main`). Run `task check` first.

## Backlog

GitHub Project "Kleia – Backlog V0" (EasyCraft888 #2), repo
`EasyCraft888/kleia`:

- epic `[EX] Title` (labels `epic`, `EX`); ticket `[EX-n] Title` (labels
  `ticket`, `EX`), body sections Epic / Acceptance criteria / Depends on /
  Blocks; each ticket is a sub-issue of its epic, dependencies are
  `blockedBy` relationships;
- project fields: Épic, Niveau, ID, Nb dépendances, Status;
- a new issue is not always auto-added to the project: add it, and if
  `gh project item-add` fails with "Content already exists", look the
  existing item up instead;
- adding an option to the Épic field must resend every existing option id,
  or all values are wiped.

## Known gotchas

- **Look for an existing helper before writing one**: `frontend/src/shared/`
  and the `internal/` packages already cover most needs, and a duplicated
  helper is the most common defect in AI-written code.
- `frontend/src/bindings` is generated and gitignored: after changing a
  Wails-bound Go signature, regenerate (`task common:generate:bindings`, or
  any `task lint`/`task test`) before trusting the typecheck.
- Go code embeds `frontend/dist`: on a fresh clone a bare `go build`/`go
  test` fails until it exists (`task` creates it).
- A new `internal/errcode` code needs `errors.<code>` in `en.json` and
  `fr.json` (`TestCatalogueIsTranslated`); every UI key needs both locales
  (`frontend/src/shared/i18n/i18n.test.ts`).
- `docs/user/` is embedded in the binary (`userguide.go`): a change there runs
  the full CI, not just the docs build.

## Never without asking

- `task record:llm`: billed requests with real API keys.
- Loosening depguard (`.golangci.yml`) or `kleia/feature-boundaries` to make
  an import pass. Fix the design instead.
- Rewriting an accepted ADR. A new ADR supersedes it.
- A test that needs the network or the system keychain outside the `@network`
  / `@system-keychain` tags.

## Claude tooling

`.claude/board.json` holds the repo-specific config (repo, project, product
context, commands) used by the agents and skills in `.claude/`. The skills
(`pickup-task`, `refine-task`, `write-specs`, `review-pr`, `qa-tickets`,
`qa-run`, `analyse-pr`) run only when asked. `pickup-task` reads the backlog
convention above (`[EX-n]` titles, `E*` labels, `blockedBy`) and tracks state
with `status:*` labels.
