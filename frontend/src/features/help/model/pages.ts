// The user guide lives in docs/user/ (English source) and docs/user/fr/
// (French translation), shared with the VitePress site. The pages are
// imported at build time: they are embedded in the binary with frontend/dist
// and readable offline (ADR 0006, ADR 0040).
import toc from '../../../../../docs/user/toc.json'
import { slugify } from '@/shared/ui/markdown'
import { SOURCE_LOCALE, isLocale, type Locale } from '@/shared/i18n'

const english = import.meta.glob<string>('../../../../../docs/user/*.md', {
  query: '?raw',
  import: 'default',
  eager: true,
})

const french = import.meta.glob<string>('../../../../../docs/user/fr/*.md', {
  query: '?raw',
  import: 'default',
  eager: true,
})

function bySlug(files: Record<string, string>): Map<string, string> {
  return new Map(Object.entries(files).map(([path, content]) => [slugOf(path), content]))
}

function slugOf(path: string): string {
  return path.slice(path.lastIndexOf('/') + 1, -'.md'.length)
}

/** Pages written for each interface language; English is the source. */
const sources: Sources = {
  en: bySlug(english),
  fr: bySlug(french),
}

export interface HelpPage {
  slug: string
  title: string
  content: string
  /** Language the page is actually written in (English when not translated). */
  locale: Locale
}

/** A page and, optionally, a section (anchor in the VitePress format). */
export interface HelpTarget {
  page: string
  section?: string
}

export const HOME = 'index'

/** Interface language → a language the guide is written in. */
export function guideLocale(language: string): Locale {
  const base = language.split('-')[0] ?? ''
  return isLocale(base) ? base : SOURCE_LOCALE
}

type Sources = Record<Locale, ReadonlyMap<string, string>>

function load(slug: string, locale: Locale, from: Sources): HelpPage {
  const translated = from[locale].get(slug)
  const content = translated ?? from[SOURCE_LOCALE].get(slug)
  if (content === undefined) {
    throw new Error(`help: docs/user/${slug}.md not found (toc.json)`)
  }
  const title = /^# (.+)$/m.exec(content)?.[1] ?? slug
  return { slug, title, content, locale: translated === undefined ? SOURCE_LOCALE : locale }
}

/** Builds the pages of a language from page files; a missing translation falls back to English. */
export function buildPages(slugs: readonly string[], locale: Locale, from: Sources): readonly HelpPage[] {
  return slugs.map((slug) => load(slug, locale, from))
}

const cache = new Map<Locale, readonly HelpPage[]>()

/** Guide pages in table-of-contents order, in the given language (English where a page is not translated). */
export function pagesFor(locale: Locale): readonly HelpPage[] {
  let result = cache.get(locale)
  if (result === undefined) {
    result = buildPages(toc.pages, locale, sources)
    cache.set(locale, result)
  }
  return result
}

/** Guide pages in English (the source). */
export const pages: readonly HelpPage[] = pagesFor(SOURCE_LOCALE)

/** Slugs of the pages that have a file for a language (for tests). */
export function sourceFiles(locale: Locale): readonly string[] {
  return [...sources[locale].keys()]
}

export function findPage(slug: string, locale: Locale = SOURCE_LOCALE): HelpPage | undefined {
  return pagesFor(locale).find((page) => page.slug === slug)
}

/**
 * Anchors of a page's headings, in order, following the VitePress rule
 * (the same slugs as the `headingIds` option of the Markdown component).
 */
export function headingIds(content: string): string[] {
  const seen = new Set<string>()
  const ids: string[] = []
  let fenced = false
  for (const line of content.split('\n')) {
    if (/^\s*(```|~~~)/.test(line)) {
      fenced = !fenced
      continue
    }
    const text = fenced ? undefined : /^#{1,6}\s+(.+?)\s*#*\s*$/.exec(line)?.[1]
    if (text === undefined) {
      continue
    }
    const plain = text.replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/[`*_]/g, '')
    const base = slugify(plain)
    let id = base
    for (let i = 1; seen.has(id); i++) {
      id = `${base}-${String(i)}`
    }
    seen.add(id)
    ids.push(id)
  }
  return ids
}

/**
 * Anchor of `section` in the page as displayed.
 *
 * Section targets given from outside (contextual help, `page#section`) use
 * the anchors of the English source. A translated page has its own anchors
 * (its headings differ), so an English anchor is mapped to the heading at
 * the same position in the displayed page, provided both have the same
 * headings structure. Anchors of the displayed page are kept as they are.
 */
export function resolveSection(page: HelpPage, section: string): string | undefined {
  const own = headingIds(page.content)
  if (own.includes(section)) {
    return section
  }
  if (page.locale === SOURCE_LOCALE) {
    return undefined
  }
  const source = findPage(page.slug, SOURCE_LOCALE)
  if (source === undefined) {
    return undefined
  }
  const sourceIds = headingIds(source.content)
  const index = sourceIds.indexOf(section)
  return index >= 0 && sourceIds.length === own.length ? own[index] : undefined
}

/** "validation#refusing" → { page: 'validation', section: 'refusing' }. */
export function parseHelpTarget(value: string): HelpTarget {
  const [page = '', section] = value.split('#', 2)
  const target: HelpTarget = { page: page === '' ? HOME : page }
  if (section !== undefined && section !== '') {
    target.section = section
  }
  return target
}

export type HelpLink =
  | { kind: 'page'; target: HelpTarget }
  | { kind: 'external'; url: string }
  | { kind: 'unknown' }

const PAGE_LINK = /^(?:\.\/)?([a-z0-9-]+)\.md(?:#(.*))?$/
const EXTERNAL_LINK = /^(?:https?:|mailto:)/i

/** Classifies a link found in the guide page `from`. */
export function resolveHelpLink(from: string, href: string, locale: Locale = SOURCE_LOCALE): HelpLink {
  if (href.startsWith('#')) {
    return { kind: 'page', target: parseHelpTarget(`${from}${href}`) }
  }
  const match = PAGE_LINK.exec(href)
  if (match?.[1] !== undefined && findPage(match[1], locale) !== undefined) {
    return { kind: 'page', target: parseHelpTarget(`${match[1]}#${match[2] ?? ''}`) }
  }
  if (EXTERNAL_LINK.test(href)) {
    return { kind: 'external', url: href }
  }
  return { kind: 'unknown' }
}
