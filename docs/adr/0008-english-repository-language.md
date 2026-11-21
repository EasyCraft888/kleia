# 0008 – English as the repository language

- Status: accepted
- Date: 2026-11-21
- Partially supersedes: [0007](0007-strategie-de-tests.md), on the language
  of the Gherkin scenarios only

## Context

The repository mixes two languages: identifiers are in English, while
comments, test messages, documentation, Gherkin scenarios, commit messages
and user-facing strings are in French. Contributors and tools (including
coding agents) have to switch languages inside a single file, and nothing
says which language new content should use.

The interface is also written directly in French. Adding another language
later would mean hunting down strings spread across components and error
messages built by the Go backend.

## Decision

**English is the only language of the repository**: file and folder names,
identifiers, comments, test names and messages, documentation, ADRs, Gherkin
scenarios (`# language: en`), commit messages, issues and pull requests.

**The interface is internationalized from the start**:

- every user-facing string lives in the frontend locale files; `en` is the
  source locale and `fr` the first translation. No literal UI text in
  components; a lint rule enforces it;
- the backend never returns human-readable text to the interface: errors
  cross the Wails boundary as a stable error code with parameters, and the
  frontend maps each code to a locale key;
- the i18n library is chosen in ticket E7-0, in its own ADR.

**Migration**: new content is written in English from now on. Existing
French content is translated by the tickets of epic E14, area by area, not
opportunistically in unrelated changes. Translating the wording of an
accepted ADR is allowed as long as its meaning is unchanged; changing a
decision still requires a new ADR.

## Consequences

- One language to read and write in the code base; agents and contributors
  no longer guess.
- Adding a language means adding a locale file, not touching components or
  the backend.
- The Go core and the interface share an error-code catalogue that has to be
  maintained: a new user-facing error means a new code and its translations.
- During the migration the repository is temporarily bilingual; E14 tracks
  what is left. File and folder renames (`features/securite`,
  `docs/utilisateur`…) happen in E14 so that links break only once.
