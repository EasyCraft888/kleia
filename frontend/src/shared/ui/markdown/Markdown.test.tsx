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
  it('renders GFM: tables, task lists, strikethrough', () => {
    const html = render('| a | b |\n| - | - |\n| 1 | 2 |\n\n- [x] done\n\n~~no~~')
    expect(html).toContain('<table>')
    expect(html).toContain('type="checkbox"')
    expect(html).toContain('<del>no</del>')
  })

  it("shows raw HTML as text, without interpreting it", () => {
    const html = render('before <script>alert(1)</script> <img src=x onerror=alert(1)> after')
    expect(html).not.toContain('<script')
    expect(html).not.toContain('<img')
    expect(html).toContain('&lt;img src=x onerror=alert(1)&gt;')
  })

  it('neutralises dangerous URLs', () => {
    const html = render('[click](javascript:alert(1)) [data](data:text/html,x)')
    expect(html).not.toContain('javascript:')
    expect(html).not.toContain('data:')
  })

  it("keeps the address of safe links", () => {
    expect(render('[site](https://example.com)')).toContain('href="https://example.com"')
  })

  it("loads no remote image without a resolver", () => {
    const html = render('![tracker](https://evil.example/p.png?secret=1)')
    expect(html).not.toContain('<img')
    expect(html).toContain('[image: tracker]')
  })

  it("only shows the images accepted by the resolver", () => {
    const resolveImage = (src: string) => (src === 'capture.png' ? '/assets/capture.png' : undefined)
    expect(render('![a](capture.png)', { resolveImage })).toContain('<img src="/assets/capture.png" alt="a"/>')
    expect(render('![b](https://x.example/b.png)', { resolveImage })).not.toContain('<img')
  })

  it("only adds heading identifiers on request", () => {
    expect(render('## Rules')).toBe('<div class="md"><h2>Rules</h2></div>')
    const html = render('# Budget\n\n## Budget\n\n## `code` and *bold*', { headingIds: true })
    expect(html).toContain('<h1 id="budget">')
    expect(html).toContain('<h2 id="budget-1">')
    expect(html).toContain('<h2 id="code-and-bold">')
  })
})

describe('slugify', () => {
  // Identifiers produced by VitePress on the documentation site.
  it.each([
    ['Model providers', 'model-providers'],
    ['Résumé of the model', 'resume-of-the-model'],
    ["The agent's loop", 'the-agent-s-loop'],
    ['5. Approval loop', '_5-approval-loop'],
    ['Local tools with a remote model', 'local-tools-with-a-remote-model'],
    ['LLM port contract', 'llm-port-contract'],
  ])('%s → %s', (title, slug) => {
    expect(slugify(title)).toBe(slug)
  })
})
