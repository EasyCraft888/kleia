# 0010 – i18next for the interface translations

- Status: accepted
- Date: 2026-11-21

## Context

[ADR 0008](0008-english-repository-language.md) makes the interface
internationalized from the first screen: every label lives in the frontend
locales, `en` is the source and `fr` a translation. We need a library that:

- works with React 19 and strict TypeScript, with keys checked at compile
  time;
- interpolates parameters (error codes from the backend, E7-12) and handles
  plurals;
- falls back to the source locale when a translation is missing;
- switches language at runtime, without reloading the WebView;
- formats numbers, amounts and dates per locale (through `Intl`).

Candidates: **i18next + react-i18next**, **FormatJS (react-intl)**,
**Lingui**.

## Decision

**i18next with react-i18next.**

- Locales are JSON files in `frontend/src/shared/i18n/locales/` (`en.json`,
  `fr.json`), bundled with the frontend: the application works offline.
- Keys are typed from `en.json` (`CustomTypeOptions`): an unknown key fails
  `tsc`.
- `fallbackLng` is `en`: a key missing from `fr` shows the English text. A
  unit test fails when `fr` lacks a key of `en` or has an extra one.
- The language follows the system language (`navigator.languages`) unless
  the setting `language` (`en`, `fr`) of `config.yaml` overrides it.
- Numbers, amounts and dates go through `Intl` in the active locale, never
  through hand-written formats.
- The ESLint rule `kleia/no-literal-ui-text` fails on literal text in JSX and
  in the `aria-*`, `title`, `placeholder`, `alt` and `label` attributes.

FormatJS relies on ICU messages and a compilation step to stay small; Lingui
requires a macro and an extraction step in the build. i18next needs neither,
has the largest ecosystem, and its JSON format is what translation tools
expect.

## Consequences

- Components call `useTranslation()` from `@/shared/i18n`; tests render in a
  given locale with `renderInLocale` (`@/shared/i18n/testing`).
- Adding a label means adding a key to both locale files (see
  [contributing](../guide/contributing.md#adding-a-label)).
- The backend never sends human text: it sends codes and parameters, mapped
  to locale keys by the frontend (E7-12).
