# Contributing

## Language

Everything in the repository is written in English: file and folder names,
identifiers, comments, documentation, Gherkin scenarios, commit messages,
issues and pull requests. User-facing strings live in the frontend locale
files (`en` source, `fr` translation) and the backend returns error codes,
never text. See [ADR 0008](../adr/0008-english-repository-language.md).

Some existing content is still in French; epic E14 translates it area by
area. Don't translate it as a side effect of an unrelated change.

## Naming

Names are whole words that say what the value is: `job`, `upload`,
`queue`, `engine`, `config`, `request`. Don't use one-letter names or
abbreviations such as `j`, `u`, `cfg`, `req`, `res`, `src`, `inst` or
`dims`. This covers variables, parameters, method receivers, results, struct
fields, types and functions.

A few Go idioms stay allowed:

- `ctx`, `err`, `ok`, `id`, `mu` (or a `…Mu` field) and `wg`;
- `t *testing.T`;
- `i` as a plain loop index.

Short names break this rule too when they hide what the code does. A
receiver is a word (`func (queue *queue) pop()`,
`func (gateway *Gateway) Info()`). A local that would shadow its package
gets a longer name (`toolkitGateway := gateway.New(…)`), not a letter.

The `varnamelen` linter (`.golangci.yml`) enforces this rule on the toolkit
gateway (`internal/gateway`, `cmd/toolkit-gateway`) and the adapters
(`internal/adapters`). The rest of the code base will be renamed and brought
under the linter later. Until then, new code everywhere follows the rule.

## Adding a label

Every user-facing string lives in the frontend locales
(`frontend/src/shared/i18n/locales/`), never in a component
([ADR 0010](../adr/0010-i18n-library.md)):

1. add the key to `en.json` (source locale), grouped by feature
   (`chat.composer.placeholder`);
2. add the same key to `fr.json` with the French wording of the mockups;
3. render it with `t()`:

```tsx
import { useTranslation } from '@/shared/i18n'

const { t } = useTranslation()
return <button aria-label={t('shell.newConversation')}>…</button>
```

Parameters are interpolated with double curly braces in the locale files
and passed to `t()`:

```json
{ "validation": { "counter": "{{n}} of {{total}} pending" } }
```

```tsx
t('validation.counter', { n: 1, total: 2 })
```

Numbers, amounts and dates are formatted with `Intl` in the active locale.

`pnpm test` fails when `fr.json` lacks a key of `en.json`; `pnpm lint` fails
on literal text in JSX or in `aria-*`, `title`, `placeholder`, `alt` and
`label` (rule `kleia/no-literal-ui-text`). A test renders a component in a
given locale with `renderInLocale(<Component />, 'fr')` from
`@/shared/i18n/testing`. The interface follows the system language unless
`language: en` or `language: fr` is set in `config.yaml`.

## Build secrets

Kleia's own Google OAuth client ([ADR 0041](../adr/0041-kleia-google-client.md))
is linked in at build time, never committed. Put it in `.env` at the root
(gitignored), which every `task` command reads; the environment wins over
the file:

```sh
GOOGLE_CLIENT_ID=1234-abcd.apps.googleusercontent.com
GOOGLE_CLIENT_SECRET=…
```

`task dev` and `task build` then pass both to `go build` as
`-ldflags -X main.googleClientID=… -X main.googleClientSecret=…`. Without
them the app builds and runs, but does not offer Gmail
([ADR 0042](../adr/0042-gmail-kleia-client-only.md)). The tests never use
them.

## Running the toolkit gateway locally

`task toolkit:dev` runs the Kleia toolkit gateway (`cmd/toolkit-gateway`)
on this computer with `go run`, in the foreground, on `127.0.0.1:8765`;
Ctrl-C stops it. Its upstreams (Redis, docling-serve, pandoc-server,
speaches, llama-server and, with `PROFILES=qdrant`, Qdrant) run in Docker,
published on loopback only by `compose.dev.yaml`, and stay up between runs
until `task toolkit:down`. The uploads go to `.task/toolkit-uploads`.
`task toolkit:dev` is `task toolkit:services` (the upstreams alone, in the
background, once healthy) then `task toolkit:gateway` (the gateway alone, no
Docker call): once the upstreams are up, restart only the gateway after a
code change with `task toolkit:gateway`.
`task toolkit:up` runs the same stack with the gateway in Docker instead.

## The gateway image

The workflow `.github/workflows/gateway-image.yml` publishes the Kleia
toolkit gateway (`cmd/toolkit-gateway`,
[ADR 0084](../adr/0084-toolkit-gateway-over-grpc.md)) to Docker Hub. It runs
after the CI workflow, only for a push to `main` whose run succeeded (its
`ci-ok` job gates the run), never for a pull request. It builds
`build/docker/Dockerfile.toolkit-gateway` for `linux/amd64` and
`linux/arm64` from the commit CI validated and pushes `sha-<first 12
characters of the commit>`, plus `latest` when that commit is still the tip
of `main`, so re-running an older CI run never moves `latest` back.

Set once in the repository's settings (Secrets and variables › Actions):

| Kind | Name | Value |
| --- | --- | --- |
| variable | `DOCKERHUB_REPOSITORY` | the image's name, e.g. `easycraft/kleia-toolkit-gateway` |
| secret | `DOCKERHUB_USERNAME` | the Docker Hub account that pushes |
| secret | `DOCKERHUB_TOKEN` | a Docker Hub access token with read and write access |

Without them the workflow fails and names what is missing.

## Tickets and commits

Work is split into tickets: a ticket `E<epic>-<ticket>` is a deliverable,
testable slice. Commit messages follow
[Conventional Commits](https://www.conventionalcommits.org), in English, with
the ticket as scope:

```text
feat(E4-2): OpenAI-compatible adapter
test(E3-1): scripted fake LLM
docs(E1-7): first ADRs
```

## Before opening a pull request

```sh
task fmt     # Go (golangci-lint) and frontend (Prettier)
task check
```

`task lint` fails on unformatted frontend code, on an unused frontend file
or dependency (knip; `pnpm --dir frontend run knip:exports` lists unused
exports without failing), on a feature folder that breaks the
`api/`/`components/`/`model/` layout (`kleia/feature-structure`), and when
`go.mod`/`go.sum` are not tidy.

CI (`.github/workflows/ci.yml`) runs lint, tests and build on Linux, macOS
and Windows, `govulncheck` (`task vulncheck`), then builds this site. Each
job runs only when the change touches its paths: a docs-only change skips
the code jobs, except under `docs/user/`, which is embedded in the binary.
The `ci-ok` status aggregates all of it, a skipped job counting as passed,
and can be made required on `main` with
`.github/setup-branch-protection.sh <owner/repo>`.

## Writing tests

Two levels of tests, described in
[ADR 0007](../adr/0007-test-strategy.md):

- **unit tests**, next to the code (`_test.go`, `*.test.ts(x)`), cover edge
  cases;
- **acceptance scenarios**, in Gherkin, describe the tickets' acceptance
  criteria.

A ticket is done only when its acceptance criteria are described by
scenarios.

### Go scenarios

`.feature` files live in `features/`, one folder per domain. Each scenario
carries its ticket's tag. Scenarios are written in English:

```gherkin
# language: en
Feature: Taint rule

  @E2-5
  Scenario: an automatic tool with side effects goes back to "confirm"
    Given a rule "files.*" at level "auto"
    ...
```

Steps live in `internal/acceptance`, one file per domain. They drive the core
through its ports and reuse the existing test doubles (`commandtest`,
`llmtest`, recorded responses).

```sh
task test:acceptance                                   # all scenarios
go test ./internal/acceptance/ -godog.tags=@E2-5       # one ticket
go test ./internal/acceptance/ -godog.tags=@wip        # pending scenarios
go test ./internal/acceptance/ -godog.paths=../../features/attachments  # some feature files
```

The scenarios share package-level state, so they cannot run concurrently in
one process: `TestFeatures` re-runs its own test binary as parallel shards,
one per CPU (up to 8), each playing a share of the feature files. A failing
shard prints the files it played. `KLEIA_ACCEPTANCE_SHARDS=1` plays everything
in one process, any other number sets the count. Coverage and `go test`'s
cache work as for a single process.

An undefined step fails the suite. The tags `@wip` (ticket not delivered),
`@system-keychain` and `@network` are excluded by default: CI uses neither the
network nor the system keychain. They stay excluded from a `-godog.tags`
expression that does not name them: `@E45-1` plays that ticket's offline
scenarios, `@E45-1 && @network` its network ones.

### Frontend scenarios

`.feature` files sit next to the code they describe
(`src/features/<feature>/<behaviour>.feature`), with their steps in
`<behaviour>.feature.test.tsx`. Components are rendered with Testing Library
in jsdom; `pnpm test` runs everything.

### Coverage

`task test` (and so CI) fails when coverage drops below a minimum:

| Side | Minimum | Measured on | Set in |
| --- | --- | --- | --- |
| Go | 85% of statements | unit tests and Gherkin scenarios together (`-coverpkg=./...`) | `GO_COVERAGE_MIN` in `Taskfile.yml` |
| Frontend | 70% of lines, statements, functions and branches | Vitest, `src/` and `eslint-rules/` | `coverage.thresholds` in `frontend/vitest.config.ts` |

Code that isn't product logic is left out. On the Go side that means
`cmd/`, `tools/`, the acceptance harness, the test doubles (`commandtest`,
`llmtest`) and generated files; see `tools/covercheck`. On the frontend
side it means the generated Wails bindings, `main.tsx` and the tests.

```sh
task test:go                              # Go unit tests and scenarios side by side, then the check (lists the 10 least covered packages)
pnpm --dir frontend run test:coverage     # frontend tests + per-file report
```

Raise a threshold when coverage grows. Never lower one to make a change
pass: add the missing tests, or ask.

## Recording a decision

An architecture decision is written as an ADR: copy a record from
`docs/adr/` with the next number, then add it to
[the index](../adr/README.md) and to the sidebar in
`docs/.vitepress/config.mts`. An accepted decision is not rewritten: a new
record declares it "superseded".

## Writing for this site

- Pages are Markdown; links between pages stay relative and point to the
  `.md` file, so they also work on GitHub.
- Diagrams are written in [Mermaid](https://mermaid.js.org) in a `mermaid`
  code block.
- VitePress compiles each page as a Vue template: double curly braces are
  interpreted everywhere, even inside backticks; only fenced code blocks
  (three backticks) escape them. To write them elsewhere, wrap the passage in
  a `<span v-pre>`.

## Writing the user guide

The user guide is published on this site **and** embedded in the
application, which renders it with its own components (see
[ADR 0006](../adr/0006-embedded-user-documentation.md) and
[ADR 0040](../adr/0040-user-guide-language-and-layout.md)). Hence stricter
rules than for the rest of the site:

- the English pages in `docs/user/` are the source; the French translation
  sits in `docs/user/fr/` with the same file names. The help shows the
  interface language and falls back to English for a page without a French
  translation;
- a page starts with its `#` title, with no front matter and no Vue
  component;
- a new page is an English page, its French page and an entry in
  `docs/user/toc.json`, which sets the order in the application as well as in
  the sidebars;
- links point to `page.md` or `page.md#section`; in a French page they use
  the anchors of the French headings (a heading's slug changes with its
  text). The frontend tests check, in both languages, that the page and the
  section exist;
- keep the headings of a translation in the same order and number as the
  English page: contextual help opens a section by its English anchor and
  maps it to the heading at the same position;
- every ticket that changes the interface updates the relevant help page, in
  both languages.

To open the help on a section from a feature, `app/` mounts `HelpPanel` with
`initialTarget={parseHelpTarget('validation#refusing')}`.
