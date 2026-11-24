import DOMPurify from 'dompurify'

/** A drawn diagram: sanitised SVG markup and its natural width. */
export interface Diagram {
  svg: string
  width: number | undefined
}

/** Font stack the diagram is measured and drawn with, inside and outside an image. */
const FONT = 'system-ui, -apple-system, "Segoe UI", sans-serif'

/** Any CSS `url(…)` that is not a reference inside the document (`#id`). */
const EXTERNAL_URL = /url\(\s*(?!['"]?#)[^)]*\)/gi

/**
 * Sanitises the SVG of a diagram (ADR 0046): SVG elements only, no script,
 * no foreignObject, no link, no external image or `<use>`, no CSS that
 * imports or fetches. The drawing is then shown as an image, which runs no
 * script and loads nothing: this is defence in depth.
 */
export function sanitizeSvg(svg: string): string {
  const clean = DOMPurify.sanitize(svg, {
    USE_PROFILES: { svg: true, svgFilters: true },
    FORBID_TAGS: ['a', 'image', 'use', 'foreignObject', 'script', 'animate', 'set'],
    FORBID_ATTR: ['href', 'xlink:href', 'onclick', 'onload'],
  })
  return clean.replace(/@import[^;]*;?/gi, '').replace(EXTERNAL_URL, 'none')
}

/** Natural width of an SVG, from its viewBox. */
function widthOf(svg: string): number | undefined {
  const match = /viewBox="[\d.\s-]*?\s([\d.]+)\s[\d.]+"/.exec(svg)
  const width = match?.[1] === undefined ? Number.NaN : Number(match[1])
  return Number.isFinite(width) && width > 0 ? width : undefined
}

let sequence = 0
let queue: Promise<unknown> = Promise.resolve()

/**
 * Draws Mermaid source to sanitised SVG. Mermaid is a lazy chunk, loaded on
 * the first diagram. Its configuration is global: renders run one at a
 * time, each with the current theme. Rejects on a syntax error.
 */
export function renderDiagram(source: string, dark: boolean): Promise<Diagram> {
  const run = queue.then(async () => {
    const { default: mermaid } = await import('mermaid')
    mermaid.initialize({
      startOnLoad: false,
      securityLevel: 'strict',
      htmlLabels: false,
      suppressErrorRendering: true,
      theme: dark ? 'dark' : 'neutral',
      fontFamily: FONT,
      maxTextSize: 50_000,
      maxEdges: 500,
    })
    sequence += 1
    const { svg } = await mermaid.render(`kleia-diagram-${String(sequence)}`, source)
    const clean = sanitizeSvg(svg)
    return { svg: clean, width: widthOf(clean) }
  })
  queue = run.catch(() => undefined)
  return run
}

/** The diagram as an image source: a data URL, never a remote address. */
export function svgDataUrl(svg: string): string {
  const withNamespace = svg.includes('xmlns=') ? svg : svg.replace('<svg', '<svg xmlns="http://www.w3.org/2000/svg"')
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(withNamespace)}`
}
