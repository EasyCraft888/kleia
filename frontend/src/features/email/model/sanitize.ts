import DOMPurify from 'dompurify'

// The sanitizer of untrusted email HTML (ADR 0022): DOMPurify's defaults
// (no script, no event handler, no meta, no base...), plus what keeps the
// message from reaching the network or navigating: every link address is
// removed (kept visible as the title), and every URL that is not data: is
// dropped, in attributes and in CSS — cid: sources included. CSS that could
// hide a URL from the url() rewrite (an escape, image-set, @import) is
// dropped whole. The frame's CSP is the second barrier.

const isData = (url: string) => url.trim().toLowerCase().startsWith('data:')

/** Attributes holding a resource the browser would fetch. */
const SOURCES = ['src', 'srcset', 'background', 'poster', 'lowsrc', 'dynsrc']
/** Attributes holding an address the browser would navigate or submit to. */
const ADDRESSES = ['href', 'xlink:href', 'action', 'formaction', 'ping']
/** SVG presentation attributes that take a url(...) reference. */
const REFERENCES = [
  'fill',
  'stroke',
  'filter',
  'mask',
  'clip-path',
  'marker-start',
  'marker-mid',
  'marker-end',
  'cursor',
]

/**
 * CSS the url() rewrite cannot be trusted on: an escape (u\72l, @\69mport),
 * image-set (which takes bare strings), or @import in any form.
 */
const UNSAFE_CSS = /\\|image-set|@import/i
/** A url( whose target is not data:, left after the rewrite. */
const REMOTE_URL = /url\(\s*(?!['"]?\s*data:)/i

/**
 * CSS with every non-data: url(...) replaced by none, or the empty string
 * when it could still reach the network (see UNSAFE_CSS).
 */
export function stripRemoteCSS(css: string): string {
  if (UNSAFE_CSS.test(css)) {
    return ''
  }
  const out = css.replace(/url\(\s*(['"]?)(.*?)\1\s*\)/gi, (whole, _quote: string, url: string) =>
    isData(url) ? whole : 'none',
  )
  return REMOTE_URL.test(out) ? '' : out
}

/** Whether every url() of an attribute value points to a local #fragment. */
function localReferences(value: string): boolean {
  if (value.includes('\\')) {
    return false
  }
  for (const [, target] of value.matchAll(/url\(\s*['"]?([^'")]*)/gi)) {
    if (!(target ?? '').trim().startsWith('#')) {
      return false
    }
  }
  return true
}

const purifier = DOMPurify()

purifier.addHook('uponSanitizeElement', (node, data) => {
  if (data.tagName === 'style') {
    node.textContent = stripRemoteCSS(node.textContent ?? '')
  }
})

purifier.addHook('afterSanitizeAttributes', (node) => {
  for (const name of ADDRESSES) {
    const url = node.getAttribute(name)
    if (url === null) {
      continue
    }
    if (name.endsWith('href') && url.trim() !== '' && !node.hasAttribute('title')) {
      node.setAttribute('title', url.trim())
    }
    node.removeAttribute(name)
  }
  for (const name of SOURCES) {
    const url = node.getAttribute(name)
    if (url !== null && !isData(url)) {
      node.removeAttribute(name)
    }
  }
  for (const name of REFERENCES) {
    const value = node.getAttribute(name)
    if (value !== null && !localReferences(value)) {
      node.removeAttribute(name)
    }
  }
  const style = node.getAttribute('style')
  if (style !== null) {
    const css = stripRemoteCSS(style)
    if (css === '') {
      node.removeAttribute('style')
    } else {
      node.setAttribute('style', css)
    }
  }
})

/**
 * Sanitizes the HTML of an email into a whole document (its head's styles
 * kept), with nothing active and nothing remote left.
 */
export function sanitizeEmailHtml(html: string): string {
  return purifier.sanitize(html, { WHOLE_DOCUMENT: true })
}
