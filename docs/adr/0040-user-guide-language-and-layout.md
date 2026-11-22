# 0040 – User guide: English source, French translation

- Status: accepted
- Date: 2026-11-22
- Amends: [ADR 0006](0006-embedded-user-documentation.md) (in part: the
  location, the table-of-contents file and the language of the guide)

## Context

[ADR 0006](0006-embedded-user-documentation.md) writes the user guide in
`docs/utilisateur/`, ordered by `sommaire.json`, and shows it in the
application and on the site. Since
[ADR 0008](0008-english-repository-language.md) the repository is written in
English, and the interface ships in English and French
([ADR 0010](0010-i18n-library.md)). A guide in a single language, with French
names for its folder and its table of contents, no longer fits: the embedded
help should follow the interface language.

Anchors are the difficulty. A `page#section` anchor is the slug of a heading,
so a translated heading gives a different anchor, and links written for the
English page (`configuration.md#model-providers`) would break in French.

## Decision

- The guide is written in English, in `docs/user/`. This is the source.
- The French translation lives in `docs/user/fr/`, with the same file names.
  The table of contents, `docs/user/toc.json` (formerly `sommaire.json`), is
  shared by every language and lists the slugs of the English pages. A page
  without a French translation is shown in English, in the application and,
  through its sidebar entry, on the site.
- Everything else of ADR 0006 holds: strict GFM, no front matter, one level-1
  title per page (the title of the contents entry), relative links to `.md`
  files, build-time import (`import.meta.glob`), one safe Markdown reader.
- The embedded help shows the pages of the active interface language, falling
  back to English per page.
- A link inside a page uses the anchors of **that page**: a French page links
  to the French headings of its siblings, which is also what VitePress needs
  to resolve it on the site. A section given from outside a page (contextual
  help such as `validation#refusing`, written with the English anchor) is
  mapped to the heading at the same position in the displayed page when the
  English and translated pages have the same heading structure; otherwise
  the page opens at its top.
- The site publishes the English guide at `/user/` and the French one at
  `/user/fr/`, each with its own sidebar and a link to the other language.
- Adding a page means an English page, its French translation and an entry in
  `toc.json`.

## Consequences

- The frontend tests check, in both languages, that every toc slug has an
  English page, that every `page.md#section` link resolves, and that the
  fallback works; the VitePress build fails on a dead link in either language.
- Translators must keep the heading structure of a page aligned with its
  English source so that contextual help lands on the right section.
- Another language is a new folder `docs/user/<locale>/` plus the matching
  interface locale.
- Existing links to `/utilisateur/` break once, which E14 groups with the
  other renames.
