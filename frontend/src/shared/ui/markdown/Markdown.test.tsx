import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { Markdown, type MarkdownProps } from './Markdown'
import { slugify } from './slugify'

function render(source: string, props: Partial<MarkdownProps> = {}): string {
  return renderToStaticMarkup(
    <Markdown onOpenLink={() => undefined} {...props}>
      {source}
    </Markdown>,
  )
}

describe('Markdown', () => {
  it('rend le GFM : tableaux, listes de tâches, texte barré', () => {
    const html = render('| a | b |\n| - | - |\n| 1 | 2 |\n\n- [x] fait\n\n~~non~~')
    expect(html).toContain('<table>')
    expect(html).toContain('type="checkbox"')
    expect(html).toContain('<del>non</del>')
  })

  it("affiche le HTML brut comme du texte, sans l'interpréter", () => {
    const html = render('avant <script>alert(1)</script> <img src=x onerror=alert(1)> après')
    expect(html).not.toContain('<script')
    expect(html).not.toContain('<img')
    expect(html).toContain('&lt;img src=x onerror=alert(1)&gt;')
  })

  it('neutralise les URL dangereuses', () => {
    const html = render('[clic](javascript:alert(1)) [data](data:text/html,x)')
    expect(html).not.toContain('javascript:')
    expect(html).not.toContain('data:')
  })

  it("garde l'adresse des liens sûrs", () => {
    expect(render('[site](https://example.com)')).toContain('href="https://example.com"')
  })

  it("ne charge aucune image distante sans résolveur", () => {
    const html = render('![suivi](https://evil.example/p.png?secret=1)')
    expect(html).not.toContain('<img')
    expect(html).toContain('[image : suivi]')
  })

  it("n'affiche que les images acceptées par le résolveur", () => {
    const resolveImage = (src: string) => (src === 'capture.png' ? '/assets/capture.png' : undefined)
    expect(render('![a](capture.png)', { resolveImage })).toContain('<img src="/assets/capture.png" alt="a"/>')
    expect(render('![b](https://x.example/b.png)', { resolveImage })).not.toContain('<img')
  })

  it("n'ajoute des identifiants aux titres que sur demande", () => {
    expect(render('## Règles')).toBe('<div class="md"><h2>Règles</h2></div>')
    const html = render('# Budget\n\n## Budget\n\n## `code` et *gras*', { headingIds: true })
    expect(html).toContain('<h1 id="budget">')
    expect(html).toContain('<h2 id="budget-1">')
    expect(html).toContain('<h2 id="code-et-gras">')
  })
})

describe('slugify', () => {
  // Identifiants produits par VitePress sur le site de documentation.
  it.each([
    ['Fournisseurs de modèles', 'fournisseurs-de-modeles'],
    ["Boucle de l'agent", 'boucle-de-l-agent'],
    ['5. Boucle de validation', '_5-boucle-de-validation'],
    ['Principe des outils locaux avec un modèle distant', 'principe-des-outils-locaux-avec-un-modele-distant'],
    ['Contrat du port LLM', 'contrat-du-port-llm'],
  ])('%s → %s', (title, slug) => {
    expect(slugify(title)).toBe(slug)
  })
})
