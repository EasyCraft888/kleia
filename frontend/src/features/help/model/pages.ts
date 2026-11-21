// Le guide utilisateur vit dans docs/utilisateur/, partagé avec le site
// VitePress. Les pages sont importées au build : elles sont embarquées dans
// le binaire avec frontend/dist et lisibles hors ligne (ADR 0006).
import sommaire from '../../../../../docs/utilisateur/sommaire.json'

const sources = import.meta.glob<string>('../../../../../docs/utilisateur/*.md', {
  query: '?raw',
  import: 'default',
  eager: true,
})

export interface HelpPage {
  slug: string
  title: string
  content: string
}

/** Une page et, éventuellement, une section (ancre au format VitePress). */
export interface HelpTarget {
  page: string
  section?: string
}

export const HOME = 'index'

function load(): HelpPage[] {
  return sommaire.pages.map((slug) => {
    const content = sources[`../../../../../docs/utilisateur/${slug}.md`]
    if (content === undefined) {
      throw new Error(`aide : docs/utilisateur/${slug}.md introuvable (sommaire.json)`)
    }
    const title = /^# (.+)$/m.exec(content)?.[1] ?? slug
    return { slug, title, content }
  })
}

/** Pages du guide, dans l'ordre du sommaire. */
export const pages: readonly HelpPage[] = load()

/** Fichiers présents dans docs/utilisateur, sommaire ou non (pour les tests). */
export const sourceFiles: readonly string[] = Object.keys(sources).map((path) =>
  path.slice(path.lastIndexOf('/') + 1, -'.md'.length),
)

export function findPage(slug: string): HelpPage | undefined {
  return pages.find((page) => page.slug === slug)
}

/** « validation#refuser » → { page: 'validation', section: 'refuser' }. */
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

/** Classe un lien trouvé dans la page `from` du guide. */
export function resolveHelpLink(from: string, href: string): HelpLink {
  if (href.startsWith('#')) {
    return { kind: 'page', target: parseHelpTarget(`${from}${href}`) }
  }
  const match = PAGE_LINK.exec(href)
  if (match?.[1] !== undefined && findPage(match[1]) !== undefined) {
    return { kind: 'page', target: parseHelpTarget(`${match[1]}#${match[2] ?? ''}`) }
  }
  if (EXTERNAL_LINK.test(href)) {
    return { kind: 'external', url: href }
  }
  return { kind: 'unknown' }
}
