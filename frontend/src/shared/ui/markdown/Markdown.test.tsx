import { renderToStaticMarkup } from 'react-dom/server'
import { beforeAll, describe, expect, it } from 'vitest'
import { fenceClosed } from './components'
import { sanitizeSvg, svgDataUrl } from './diagram/render'
import { Markdown, type MarkdownProps } from './Markdown'
import { loadKatex } from './math/katex'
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

  it('shows raw HTML as text, without interpreting it', () => {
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

  it('keeps the address of safe links', () => {
    expect(render('[site](https://example.com)')).toContain('href="https://example.com"')
  })

  it('loads no remote image without a resolver', () => {
    const html = render('![tracker](https://evil.example/p.png?secret=1)')
    expect(html).not.toContain('<img')
    expect(html).toContain('[image: tracker]')
  })

  it('only shows the images accepted by the resolver', () => {
    const resolveImage = (src: string) => (src === 'capture.png' ? '/assets/capture.png' : undefined)
    expect(render('![a](capture.png)', { resolveImage })).toContain('<img src="/assets/capture.png" alt="a"/>')
    expect(render('![b](https://x.example/b.png)', { resolveImage })).not.toContain('<img')
  })

  it('only adds heading identifiers on request', () => {
    expect(render('## Rules')).toBe('<div class="md"><h2>Rules</h2></div>')
    const html = render('# Budget\n\n## Budget\n\n## `code` and *bold*', { headingIds: true })
    expect(html).toContain('<h1 id="budget">')
    expect(html).toContain('<h2 id="budget-1">')
    expect(html).toContain('<h2 id="code-and-bold">')
  })
})

describe('Markdown: rich blocks', () => {
  beforeAll(async () => {
    await loadKatex()
  })

  it('renders a fenced block as a code block with its language', () => {
    const html = render('```go\nfmt.Println(1)\n```')
    expect(html).toContain('class="md-code"')
    expect(html).toContain('data-language="go"')
    expect(html).toContain('Copy code')
  })

  it('wraps tables with a copy button', () => {
    expect(render('| a |\n| - |\n| 1 |')).toContain('Copy table')
  })

  it('turns GitHub alerts into callouts, marker removed', () => {
    const html = render('> [!WARNING]\n> Back up first.')
    expect(html).toContain('data-callout="warning"')
    expect(html).toContain('Warning')
    expect(html).toContain('Back up first.')
    expect(html).not.toContain('[!WARNING]')
  })

  it('keeps an ordinary blockquote', () => {
    expect(render('> quoted')).toContain('<blockquote>')
  })

  it('typesets $$ math, inline and in blocks', () => {
    const html = render('Inline $$a^2$$ and\n\n$$\n\\frac{1}{2}\n$$')
    expect(html).toContain('class="katex"')
    expect(html).toContain('katex-display')
  })

  it('typesets \\( \\) math as models write it', () => {
    expect(render('Area \\(\\pi r^2\\)')).toContain('class="katex"')
  })

  it('never treats single dollars as math', () => {
    const html = render('It costs $5 and $10.')
    expect(html).not.toContain('katex')
    expect(html).toContain('$5 and $10')
  })

  it('makes \\href in math inert', () => {
    const html = render('$$\\href{javascript:alert(1)}{x}$$')
    // Only the TeX source annotation keeps the text: no link is made.
    expect(html).not.toMatch(/<a[\s>]/)
    expect(html).not.toContain('href=')
    expect(html).toContain('katex')
  })

  it('shows a formula that does not parse as its source, without throwing', () => {
    expect(render('$$\\frac{1}{$$')).toContain('katex-error')
  })

  it('renders footnotes', () => {
    const html = render('Claim[^1].\n\n[^1]: Source.')
    expect(html).toContain('footnotes')
    expect(html).toContain('Source.')
  })

  it('renders a streamed answer block by block, closing open syntax', () => {
    const html = render('# Plan\n\nThis is **key', { streaming: true })
    expect(html).toContain('<h1>Plan</h1>')
    expect(html).toContain('<strong>key</strong>')
  })

  it('leaves a streamed fence that is still open unhighlighted and uncollapsed', () => {
    const html = render(`Intro\n\n\`\`\`mermaid\ngraph TD\nA-->B`, { streaming: true })
    // Not drawn yet: the diagram source streams as code.
    expect(html).toContain('data-language="mermaid"')
    expect(html).not.toContain('md-diagram"')
  })
})

describe('fenceClosed', () => {
  it.each([
    ['```ts\ncode\n```', true],
    ['```ts\ncode', false],
    ['````\na\n```', false],
    ['~~~\na\n~~~~', true],
    ['    indented code', true],
    ['```', false],
  ])('%j → %s', (source, closed) => {
    expect(fenceClosed(source)).toBe(closed)
  })
})

describe('sanitizeSvg', () => {
  it('strips scripts, links, foreign objects, external images and fetches', () => {
    const dirty =
      '<svg viewBox="0 0 10 10"><script>alert(1)</script><a href="https://x"><text>t</text></a>' +
      '<foreignObject><div>html</div></foreignObject><image href="https://evil/p.png"/>' +
      '<style>@import url(https://evil/a.css); .n{fill:url(https://evil/x)} .m{fill:url(#grad)}</style>' +
      '<rect onclick="alert(1)" width="1" height="1"/></svg>'
    const clean = sanitizeSvg(dirty)
    expect(clean).not.toMatch(/script|foreignObject|<image|<a |onclick|https:\/\/evil|@import/i)
    expect(clean).toContain('url(#grad)')
    expect(clean).toContain('<rect')
  })

  it('makes a data URL, never a remote address', () => {
    expect(svgDataUrl('<svg></svg>')).toMatch(/^data:image\/svg\+xml;charset=utf-8,/)
    expect(decodeURIComponent(svgDataUrl('<svg></svg>'))).toContain('xmlns="http://www.w3.org/2000/svg"')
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
