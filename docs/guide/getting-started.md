# Getting started

## Prerequisites

- Go 1.26 or later
- [Task](https://taskfile.dev) (`brew install go-task`)
- [golangci-lint](https://golangci-lint.run) v2 (`brew install golangci-lint`)
- Wails v3 CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`
- Node.js 24 and pnpm 10
- Linux: `libgtk-4-dev` and `libwebkitgtk-6.0-dev` (see `wails3 doctor`)

## Tasks

Every command goes through Task, from the repository root.

```sh
task --list   # list of tasks
task dev      # runs the application with hot reload
task build    # compiles into bin/
task test     # Go tests (with -race) and frontend tests
task lint     # golangci-lint, tsc and ESLint
task check    # lint + tests + build, like CI
```

### Recorded LLM responses

The provider tests replay responses recorded in `testdata/`.
To record them again against the real APIs (billed requests):

```sh
ANTHROPIC_API_KEY=… OPENROUTER_API_KEY=… task record:llm
```

## Documentation

This site is built with [VitePress](https://vitepress.dev) from the
`docs/` folder.

```sh
task docs:dev      # local server with hot reload
task docs:build    # static site in docs/.vitepress/dist
task docs:preview  # serves the built site
```

The build fails on a dead link: a broken link between two pages is caught
by CI, like a lint error.
