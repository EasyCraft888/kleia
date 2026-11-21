import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { Markdown } from '@/shared/ui/markdown'
import { findPage, pages, parseHelpTarget, resolveHelpLink, sourceFiles } from './pages'

function sectionIds(content: string): Set<string> {
  const html = renderToStaticMarkup(
    <Markdown headingIds onOpenLink={() => undefined}>
      {content}
    </Markdown>,
  )
  return new Set(Array.from(html.matchAll(/<h[1-6] id="([^"]+)"/g), (m) => m[1] ?? ''))
}

function linksOf(content: string): string[] {
  const withoutCode = content.replace(/```[\s\S]*?```/g, '')
  return Array.from(withoutCode.matchAll(/\]\(([^)\s]+)\)/g), (m) => m[1] ?? '')
}

// Contrat des pages de docs/utilisateur, partagées avec VitePress (ADR 0006).
describe('guide utilisateur', () => {
  it('le sommaire et les fichiers correspondent', () => {
    expect([...sourceFiles].sort()).toEqual(pages.map((page) => page.slug).sort())
  })

  it.each(pages.map((page) => [page.slug, page] as const))('%s commence par son titre, sans front matter', (_, page) => {
    expect(page.content.startsWith(`# ${page.title}\n`)).toBe(true)
  })

  it.each(pages.map((page) => [page.slug, page] as const))('%s : chaque lien mène à une page et à une section existantes', (_, page) => {
    for (const href of linksOf(page.content)) {
      const link = resolveHelpLink(page.slug, href)
      expect(link.kind, `lien ${href}`).not.toBe('unknown')
      if (link.kind !== 'page') {
        continue
      }
      const target = findPage(link.target.page)
      expect(target, `page de ${href}`).toBeDefined()
      if (target !== undefined && link.target.section !== undefined) {
        expect(sectionIds(target.content), `section de ${href}`).toContain(link.target.section)
      }
    }
  })
})

describe('liens', () => {
  it('résout les liens entre pages, les ancres et les liens externes', () => {
    expect(resolveHelpLink('index', 'validation.md')).toEqual({ kind: 'page', target: { page: 'validation' } })
    expect(resolveHelpLink('index', './configuration.md#budget')).toEqual({
      kind: 'page',
      target: { page: 'configuration', section: 'budget' },
    })
    expect(resolveHelpLink('validation', '#refuser')).toEqual({
      kind: 'page',
      target: { page: 'validation', section: 'refuser' },
    })
    expect(resolveHelpLink('index', 'https://example.com')).toEqual({ kind: 'external', url: 'https://example.com' })
    expect(resolveHelpLink('index', 'absente.md')).toEqual({ kind: 'unknown' })
    expect(resolveHelpLink('index', 'file:///etc/passwd')).toEqual({ kind: 'unknown' })
  })

  it('lit une cible « page#section »', () => {
    expect(parseHelpTarget('validation#refuser')).toEqual({ page: 'validation', section: 'refuser' })
    expect(parseHelpTarget('validation')).toEqual({ page: 'validation' })
    expect(parseHelpTarget('')).toEqual({ page: 'index' })
  })
})
