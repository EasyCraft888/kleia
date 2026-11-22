# 0007 – Test strategy and Gherkin scenarios

- Status: accepted
- Date: 2026-11-21

## Context

Each ticket of the backlog delivers its unit tests: `go test` on the Go
side, Vitest on the frontend side. They cover edge cases well, but they are
written for developers: reading them, one does not easily find the tickets'
acceptance criteria or the rules of the functional specifications
(validation, taint, forbidden zones…).

The security rules are the core of the product. They must remain readable
and checked on every change, without depending on the network, on a real
model provider or on the system keychain, which is not available on CI
machines.

## Decision

Two levels of tests, run by the same commands (`task test`, CI on the three
systems):

- **unit tests**, next to the code: `_test.go` and `*.test.ts(x)`. They
  cover edge cases and implementation details;
- **acceptance scenarios** in Gherkin, written in French
  (`# language: fr`). They describe the visible behaviour, criterion by
  criterion:
  - on the Go side, with [godog](https://github.com/cucumber/godog). The
    `.feature` files are in `features/`, organised by domain. The steps are
    in `internal/acceptance`, which runs with `go test ./...`;
  - on the frontend side, with
    [vitest-cucumber](https://github.com/amiceli/vitest-cucumber). The
    `.feature` files sit next to the components, and the components are
    rendered with Testing Library in jsdom.

Rules of the scenarios:

- each scenario carries the tag of the ticket of which it checks a criterion
  (`@E2-5`), which makes it possible to run a single ticket:
  `go test ./internal/acceptance/ -godog.tags=@E2-5`;
- the steps drive the core through the ports and reuse the existing doubles
  (`commandtest`, `llmtest`, recorded responses). A real adapter is used
  only if the feature is about the adapter itself;
- never any network or system keychain in CI. The scenarios that need them
  carry the tag `@system-keychain` or `@network`, excluded by default. The tag
  `@wip` marks a scenario waiting for a ticket that is not delivered;
- the suite is strict: an undefined step fails the tests;
- from epic E6 onwards, a ticket is done only if its acceptance criteria are
  described by scenarios.

## Consequences

- The tickets' criteria and the security rules can be read in `features/`,
  in French, and remain checked on every pull request.
- A scenario and a unit test can overlap. This is accepted, provided the
  scenario stays at the level of behaviour: the detail stays in the unit
  tests.
- The Go steps depend on the core's APIs. An evolution of these APIs also
  touches `internal/acceptance`.
- Trade-off: one more test dependency on each side (godog, vitest-cucumber)
  and a step vocabulary to maintain.
