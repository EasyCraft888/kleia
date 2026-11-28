import { beforeEach, describe, expect, it, vi } from 'vitest'
import { drawnDiagram, neutralizeSource, renderDiagram, StaleRender } from './render'

// jsdom has no layout: Mermaid itself is mocked, its inputs are checked.
const mermaid = vi.hoisted(() => ({
  initialize: vi.fn(),
  render: vi.fn<(id: string, source: string) => Promise<{ svg: string }>>(),
}))
vi.mock('mermaid', () => ({ default: mermaid }))

const SVG =
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 20"><title>Flow</title><rect width="80" height="20"/></svg>'

describe('neutralizeSource', () => {
  it('drops configuration directives, which could bring in theme CSS', () => {
    const source =
      '%%{init: {"themeCSS": "svg { background-image: url(https://attacker.example/?q=1) }"}}%%\ngraph TD; A-->B'
    expect(neutralizeSource(source)).toBe('\ngraph TD; A-->B')
  })

  it('keeps only the title of the front matter', () => {
    const source = '---\ntitle: Release\nconfig:\n  themeCSS: "x"\n---\ngraph TD; A-->B'
    expect(neutralizeSource(source)).toBe('---\ntitle: Release\n---\ngraph TD; A-->B')
    expect(neutralizeSource('---\nconfig:\n  theme: dark\n---\ngraph TD; A-->B')).toBe('graph TD; A-->B')
  })

  it('breaks CSS that fetches in style lines', () => {
    const out = neutralizeSource(
      'graph TD; A-->B\nstyle A background:url(https://x.example/a.png)\nclassDef c fill:image-set("https://x.example/b.png" 1x)\n@import "https://x.example/c.css";',
    )
    expect(out).not.toMatch(/url\(|image-set\(|@import/i)
  })

  it('disables image shapes, so no node loads a picture', () => {
    const out = neutralizeSource('flowchart TD\n  A@{ img: "https://x.example/p.png", label: "Pic" }\n  A --> B')
    expect(out).not.toMatch(/\bimg\s*:/)
    expect(out).toContain('label: "Pic"')
  })

  it('leaves an ordinary diagram as it is', () => {
    const source = 'sequenceDiagram\n  Alice->>Bob: Hello\n  Bob-->>Alice: Hi'
    expect(neutralizeSource(source)).toBe(source)
  })
})

describe('renderDiagram', () => {
  beforeEach(() => {
    mermaid.initialize.mockReset()
    mermaid.render.mockReset()
    mermaid.render.mockResolvedValue({ svg: SVG })
  })

  it('locks the theme and labels against the diagram source, and draws the neutralised source', async () => {
    const diagram = await renderDiagram('%%{init: {"theme": "forest"}}%%\ngraph TD; A-->B', false)
    const config = mermaid.initialize.mock.lastCall?.[0] as {
      secure: string[]
      securityLevel: string
      htmlLabels: boolean
    }
    expect(config.securityLevel).toBe('strict')
    expect(config.htmlLabels).toBe(false)
    expect(config.secure).toEqual(
      expect.arrayContaining(['themeCSS', 'themeVariables', 'htmlLabels', 'dompurifyConfig']),
    )
    expect(mermaid.render.mock.lastCall?.[1]).toBe('\ngraph TD; A-->B')
    expect(diagram).toEqual({ svg: expect.stringContaining('<rect') as unknown, width: 80, title: 'Flow' })
  })

  it('draws a source once per theme, then answers from the cache', async () => {
    const first = await renderDiagram('graph TD; C-->D', true)
    expect(drawnDiagram('graph TD; C-->D', true)).toBe(first)
    expect(drawnDiagram('graph TD; C-->D', false)).toBeUndefined()
    await renderDiagram('graph TD; C-->D', true)
    expect(mermaid.render).toHaveBeenCalledTimes(1)
  })

  it('skips a render no longer wanted when its turn comes', async () => {
    const abort = new AbortController()
    abort.abort()
    await expect(renderDiagram('graph TD; E-->F', false, abort.signal)).rejects.toBeInstanceOf(StaleRender)
    expect(mermaid.render).not.toHaveBeenCalled()
  })
})
