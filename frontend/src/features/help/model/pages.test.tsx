import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import toc from '../../../../../docs/user/toc.json'
import { LOCALES } from '@/shared/i18n'
import { Markdown } from '@/shared/ui/markdown'
import {
  buildPages,
  findPage,
  guideLocale,
  headingIds,
  pages,
  pagesFor,
  parseHelpTarget,
  resolveHelpLink,
  resolveSection,
  sourceFiles,
} from './pages'

function renderedIds(content: string): string[] {
  const html = renderToStaticMarkup(
    <Markdown headingIds onOpenLink={() => undefined}>
      {content}
    </Markdown>,
  )
  return Array.from(html.matchAll(/<h[1-6] id="([^"]+)"/g), (m) => m[1] ?? '')
}

function linksOf(content: string): string[] {
  const withoutCode = content.replace(/```[\s\S]*?```/g, '')
  return Array.from(withoutCode.matchAll(/\]\(([^)\s]+)\)/g), (m) => m[1] ?? '')
}

// Contract of the docs/user pages (English source) and docs/user/fr
// (translation), shared with VitePress (ADR 0006, ADR 0040).
describe('user guide', () => {
  it('has an English page for every slug of the table of contents, and no other', () => {
    expect([...sourceFiles('en')].sort()).toEqual([...toc.pages].sort())
  })

  it('translates only pages of the table of contents', () => {
    for (const slug of sourceFiles('fr')) {
      expect(toc.pages, `docs/user/fr/${slug}.md`).toContain(slug)
    }
  })

  describe.each(LOCALES)('in %s', (locale) => {
    const guide = pagesFor(locale)

    it.each(guide.map((page) => [page.slug, page] as const))(
      '%s starts with its title, without front matter',
      (_, page) => {
        expect(page.content.startsWith(`# ${page.title}\n`)).toBe(true)
      },
    )

    it.each(guide.map((page) => [page.slug, page] as const))(
      '%s : every link leads to an existing page and section',
      (_, page) => {
        for (const href of linksOf(page.content)) {
          const link = resolveHelpLink(page.slug, href, locale)
          expect(link.kind, `link ${href}`).not.toBe('unknown')
          if (link.kind !== 'page') {
            continue
          }
          const target = findPage(link.target.page, locale)
          expect(target, `page of ${href}`).toBeDefined()
          if (target !== undefined && link.target.section !== undefined) {
            expect(headingIds(target.content), `section of ${href}`).toContain(link.target.section)
          }
        }
      },
    )

    it.each(guide.map((page) => [page.slug, page] as const))(
      '%s : maps every English section to a section',
      (_, page) => {
        const source = findPage(page.slug, 'en')
        const ids = headingIds(page.content)
        const sourceIds = headingIds(source?.content ?? '')
        if (ids.length !== sourceIds.length) {
          // Structure differs: only the page's own anchors are addressable.
          expect(sourceIds.filter((id) => resolveSection(page, id) !== undefined)).toEqual(
            sourceIds.filter((id) => ids.includes(id)),
          )
          return
        }
        for (const id of sourceIds) {
          expect(resolveSection(page, id), `section ${id}`).toBeDefined()
        }
      },
    )
  })

  it('computes the same heading anchors as the Markdown renderer', () => {
    for (const locale of LOCALES) {
      for (const page of pagesFor(locale)) {
        expect(headingIds(page.content), `${locale}/${page.slug}`).toEqual(renderedIds(page.content))
      }
    }
  })

  it('shows English by default and for an unknown language', () => {
    expect(guideLocale('en')).toBe('en')
    expect(guideLocale('de')).toBe('en')
    expect(guideLocale('fr-CA')).toBe('fr')
    expect(pages.every((page) => page.locale === 'en')).toBe(true)
  })

  it('falls back to English for a page without translation', () => {
    const source = new Map([
      ['index', '# Home\n'],
      ['other', '# Other\n'],
    ])
    const built = buildPages(['index', 'other'], 'fr', { en: source, fr: new Map([['index', '# Accueil\n']]) })
    expect(built.map((page) => [page.title, page.locale])).toEqual([
      ['Accueil', 'fr'],
      ['Other', 'en'],
    ])
  })

  it('maps an English anchor to the same heading of a translated page', () => {
    const [translated] = buildPages(['p'], 'fr', {
      en: new Map([['p', '# Page\n\n## Budget\n\n## Model prices\n']]),
      fr: new Map([['p', '# Page\n\n## Budget\n\n## Prix des modèles\n']]),
    })
    expect(translated).toBeDefined()
    if (translated === undefined) {
      return
    }
    // The English source is the one found by slug in the real guide, so this
    // checks the in-page anchors and the unknown ones only.
    expect(resolveSection(translated, 'prix-des-modeles')).toBe('prix-des-modeles')
    expect(resolveSection(translated, 'nope')).toBeUndefined()
  })
})

describe('links', () => {
  it('resolves links between pages, anchors and external links', () => {
    expect(resolveHelpLink('index', 'validation.md')).toEqual({ kind: 'page', target: { page: 'validation' } })
    expect(resolveHelpLink('index', './configuration.md#budget')).toEqual({
      kind: 'page',
      target: { page: 'configuration', section: 'budget' },
    })
    expect(resolveHelpLink('validation', '#refusing')).toEqual({
      kind: 'page',
      target: { page: 'validation', section: 'refusing' },
    })
    expect(resolveHelpLink('index', 'https://example.com')).toEqual({ kind: 'external', url: 'https://example.com' })
    expect(resolveHelpLink('index', 'absent.md')).toEqual({ kind: 'unknown' })
    expect(resolveHelpLink('index', 'file:///etc/passwd')).toEqual({ kind: 'unknown' })
  })

  it('reads a "page#section" target', () => {
    expect(parseHelpTarget('validation#refusing')).toEqual({ page: 'validation', section: 'refusing' })
    expect(parseHelpTarget('validation')).toEqual({ page: 'validation' })
    expect(parseHelpTarget('')).toEqual({ page: 'index' })
  })
})
