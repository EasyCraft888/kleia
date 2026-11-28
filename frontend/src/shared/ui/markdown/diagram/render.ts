import DOMPurify from 'dompurify'

/** A drawn diagram: sanitised SVG markup, its natural width and its title. */
export interface Diagram {
  svg: string
  width: number | undefined
  /** The diagram's own accessible title (`accTitle`), when it has one. */
  title: string | undefined
}

/** Font stack the diagram is measured and drawn with, inside and outside an image. */
const FONT = 'system-ui, -apple-system, "Segoe UI", sans-serif'

/** Any CSS `url(…)` that is not a reference inside the document (`#id`). */
const EXTERNAL_URL = /url\(\s*(?!['"]?#)[^)]*\)/gi

/**
 * Configuration a diagram's own source (`%%{init}%%`, front matter) may
 * never change. Mermaid draws in the live document before Kleia sanitises
 * the result, so the theme's CSS, its variables and the label settings stay
 * Kleia's: none of them can bring in a remote URL or HTML labels.
 */
const SECURE_KEYS = [
  'secure',
  'securityLevel',
  'startOnLoad',
  'maxTextSize',
  'maxEdges',
  'suppressErrorRendering',
  'theme',
  'themeCSS',
  'themeVariables',
  'fontFamily',
  'altFontFamily',
  'htmlLabels',
  'darkMode',
  'look',
  'dompurifyConfig',
  'arrowMarkerAbsolute',
]

/** Tags and attributes Mermaid's own label sanitiser must drop: they load. */
const LABEL_PURIFY = {
  FORBID_TAGS: [
    'style',
    'img',
    'image',
    'picture',
    'source',
    'video',
    'audio',
    'iframe',
    'object',
    'embed',
    'link',
    'use',
    'a',
  ],
  FORBID_ATTR: ['style', 'src', 'srcset', 'href', 'xlink:href', 'poster', 'background'],
}

/**
 * Prepares untrusted Mermaid source to be drawn in the live document
 * (ADR 0046):
 * - configuration directives (`%%{…}%%`) are dropped, and front matter keeps
 *   only its title;
 * - CSS functions that fetch (`url(`, `image-set(`…) and `@import` are
 *   broken, so a `style` or `classDef` line cannot load anything;
 * - image shapes (`@{ img: … }`) are disabled, so no node loads a picture.
 */
export function neutralizeSource(source: string): string {
  let text = source.replace(/%%\{[\s\S]*?\}%%/g, '')
  text = text.replace(/^\s*---\r?\n([\s\S]*?)\r?\n---[ \t]*(?:\r?\n|$)/, (_, matter: string) => {
    const title = /^title:.*$/m.exec(matter)?.[0]
    return title === undefined ? '' : `---\n${title}\n---\n`
  })
  return text
    .replace(/\b(url|image-set|image|cross-fade|element|src)\s*\(/gi, '$1 (')
    .replace(/@import/gi, '@ import')
    .replace(/@\{[^}]*\}/g, (data) => data.replace(/\bimg\s*:/gi, 'imgDisabled:'))
}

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

/** The accessible title Mermaid writes from `accTitle`. */
function titleOf(svg: string): string | undefined {
  const doc = new DOMParser().parseFromString(svg, 'image/svg+xml')
  const title = doc.querySelector('svg > title')?.textContent.trim()
  return title === undefined || title === '' ? undefined : title
}

/** Drawn diagrams, by theme and source: a remount shows them at once. */
const CACHE_SIZE = 50
const drawn = new Map<string, Diagram>()

function cacheKey(source: string, dark: boolean): string {
  return `${String(dark)}\0${source}`
}

/** A diagram already drawn in this theme, read synchronously. */
export function drawnDiagram(source: string, dark: boolean): Diagram | undefined {
  return drawn.get(cacheKey(source, dark))
}

/** Rejection of a render that was no longer wanted when its turn came. */
export class StaleRender extends Error {
  constructor() {
    super('stale diagram render')
    this.name = 'StaleRender'
  }
}

let sequence = 0
let queue: Promise<unknown> = Promise.resolve()

/**
 * Draws Mermaid source to sanitised SVG. Mermaid is a lazy chunk, loaded on
 * the first diagram. Its configuration is global: renders run one at a
 * time, each with the current theme. A render whose `signal` is aborted
 * before its turn is skipped. Rejects on a syntax error.
 */
export function renderDiagram(source: string, dark: boolean, signal?: AbortSignal): Promise<Diagram> {
  const key = cacheKey(source, dark)
  const known = drawn.get(key)
  if (known !== undefined) {
    return Promise.resolve(known)
  }
  const run = queue.then(async () => {
    if (signal?.aborted === true) {
      throw new StaleRender()
    }
    const { default: mermaid } = await import('mermaid')
    mermaid.initialize({
      startOnLoad: false,
      securityLevel: 'strict',
      secure: SECURE_KEYS,
      htmlLabels: false,
      suppressErrorRendering: true,
      theme: dark ? 'dark' : 'neutral',
      themeCSS: '',
      fontFamily: FONT,
      maxTextSize: 50_000,
      maxEdges: 500,
      dompurifyConfig: LABEL_PURIFY,
    })
    sequence += 1
    const { svg } = await mermaid.render(`kleia-diagram-${String(sequence)}`, neutralizeSource(source))
    const clean = sanitizeSvg(svg)
    const diagram: Diagram = { svg: clean, width: widthOf(clean), title: titleOf(clean) }
    if (drawn.size >= CACHE_SIZE) {
      const oldest = drawn.keys().next().value
      if (oldest !== undefined) {
        drawn.delete(oldest)
      }
    }
    drawn.set(key, diagram)
    return diagram
  })
  queue = run.catch(() => undefined)
  return run
}

/** The diagram as an image source: a data URL, never a remote address. */
export function svgDataUrl(svg: string): string {
  const withNamespace = svg.includes('xmlns=') ? svg : svg.replace('<svg', '<svg xmlns="http://www.w3.org/2000/svg"')
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(withNamespace)}`
}
