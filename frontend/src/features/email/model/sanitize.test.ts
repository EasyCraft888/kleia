import { describe, expect, it } from 'vitest'
import { sanitizeEmailHtml, stripRemoteCSS } from './sanitize'
import { buildSrcdoc, FRAME_POLICY } from './srcdoc'

const parse = (html: string) => new DOMParser().parseFromString(html, 'text/html')

describe('stripRemoteCSS', () => {
  it('replaces remote url(), keeping data: urls', () => {
    const css = `a { background: url("https://evil.test/x.png") } b { background: url(data:image/png;base64,AA==) }`
    const out = stripRemoteCSS(css)
    expect(out).not.toContain('evil.test')
    expect(out).toContain('background: none')
    expect(out).toContain('url(data:image/png;base64,AA==)')
  })

  it.each([
    ['an escape in url', 'p{background:u\\72l(https://evil.test/x)}'],
    ['an escape in a property', 'p{background:u\\rl(https://evil.test/x)}'],
    ['an @import', '@import "https://evil.test/a.css"; p { color: red }'],
    ['an escaped @import', '@\\69mport "https://evil.test/a.css";'],
    ['@import without a semicolon', '@import url(https://evil.test/a.css)'],
    ['image-set without url', 'p{background-image:image-set("https://evil.test/x.png" 1x)}'],
    ['-webkit-image-set', 'p{background-image:-webkit-image-set("https://evil.test/x.png" 1x)}'],
    ['an unclosed url', 'p{background:url(https://evil.test/x'],
  ])('drops CSS with %s whole', (_name, css) => {
    expect(stripRemoteCSS(css)).toBe('')
  })
})

describe('sanitizeEmailHtml', () => {
  it('keeps the head styles and the body', () => {
    const doc = parse(
      sanitizeEmailHtml('<html><head><style>p { color: red }</style></head><body><p>Hi</p></body></html>'),
    )
    expect(doc.querySelector('style')?.textContent).toContain('color: red')
    expect(doc.body.textContent).toBe('Hi')
  })

  it('drops remote srcset, form addresses and svg links, and keeps an existing title', () => {
    const doc = parse(
      sanitizeEmailHtml(
        '<img srcset="https://evil.test/a.png 2x" alt="a">' +
          '<form action="https://evil.test/post"><button formaction="https://evil.test/b">go</button></form>' +
          '<svg><a xlink:href="https://evil.test/svg"><text>svg</text></a></svg>' +
          '<a href="https://evil.test/x" title="kept">x</a><a href="">empty</a>',
      ),
    )
    const html = doc.documentElement.outerHTML
    expect(html).not.toContain('evil.test/a.png')
    expect(html).not.toContain('evil.test/post')
    expect(html).not.toContain('evil.test/b')
    expect(html).not.toMatch(/href=/)
    const links = [...doc.querySelectorAll('a')]
    expect(links.find((a) => a.textContent === 'x')?.getAttribute('title')).toBe('kept')
    expect(links.find((a) => a.textContent === 'empty')?.hasAttribute('title')).toBe(false)
  })
})

describe('sanitizeEmailHtml against CSS and SVG references', () => {
  it.each([
    ['an escaped url in a style element', '<style>p{background:u\\72l(https://evil.test/x)}</style><p>x</p>'],
    ['an escaped @import in a style element', '<style>@\\69mport "https://evil.test/a.css";</style><p>x</p>'],
    [
      'image-set in a style element',
      '<style>p{background-image:image-set("https://evil.test/x.png" 1x)}</style><p>x</p>',
    ],
    ['an @import in an svg style', '<svg><style>@import "https://evil.test/a.css";</style></svg>'],
    ['an escaped url in a style attribute', '<p style="background:u\\rl(https://evil.test/x)">x</p>'],
    ['image-set in a style attribute', `<p style="background-image:image-set('https://evil.test/x.png' 1x)">x</p>`],
    [
      'remote references in svg presentation attributes',
      '<svg><rect fill="url(https://evil.test/f.svg#a)" stroke="url(https://evil.test/s.svg#a)" ' +
        'filter="url(https://evil.test/g.svg#b)" mask="url(\'https://evil.test/m.svg#c\')" ' +
        'clip-path="url(https://evil.test/c.svg#d)"/>' +
        '<path marker-start="url(https://evil.test/1.svg#m)" marker-mid="url(https://evil.test/2.svg#m)" ' +
        'marker-end="url(https://evil.test/3.svg#m)" d="M0 0"/></svg>',
    ],
    ['an escaped reference in an svg attribute', '<svg><rect fill="u\\72l(https://evil.test/f.svg#a)"/></svg>'],
  ])('leaves nothing remote with %s', (_name, html) => {
    expect(sanitizeEmailHtml(html)).not.toContain('evil.test')
  })

  it('keeps local svg references and drops an unsafe style attribute whole', () => {
    const doc = parse(
      sanitizeEmailHtml(
        '<svg><rect fill="url(#grad)" filter="url(\'#blur\')" stroke="red"/></svg>' +
          '<p style="background:u\\rl(https://evil.test/x)">x</p>',
      ),
    )
    const rect = doc.querySelector('rect')
    expect(rect?.getAttribute('fill')).toBe('url(#grad)')
    expect(rect?.getAttribute('filter')).toBe("url('#blur')")
    expect(rect?.getAttribute('stroke')).toBe('red')
    expect(doc.querySelector('p')?.hasAttribute('style')).toBe(false)
  })
})

describe('buildSrcdoc', () => {
  it('heads the document with the policy, before the message', () => {
    const doc = parse(buildSrcdoc(sanitizeEmailHtml('<style>p{}</style><p>Hi</p>')))
    const first = doc.head.firstElementChild
    expect(first?.getAttribute('http-equiv')).toBe('Content-Security-Policy')
    expect(first?.getAttribute('content')).toBe(FRAME_POLICY)
  })
})
