// The document the reading frame shows (ADR 0015): a sanitized email,
// headed by a Content-Security-Policy that loads nothing remote.

/** The frame's policy: inline styles and data: images only. */
export const FRAME_POLICY = "default-src 'none'; style-src 'unsafe-inline'; img-src data:"

/** Minimal styles of the frame; the message's own styles come after. */
const BASE_STYLE = 'body{margin:0;padding:12px;font-family:system-ui,sans-serif;font-size:14px;overflow-wrap:anywhere}'

/**
 * Builds the frame's srcdoc from sanitized HTML: the policy is the first
 * element of the head, before anything of the message.
 */
export function buildSrcdoc(sanitized: string): string {
  const doc = new DOMParser().parseFromString(sanitized, 'text/html')
  const style = doc.createElement('style')
  style.textContent = BASE_STYLE
  doc.head.prepend(style)
  const csp = doc.createElement('meta')
  csp.setAttribute('http-equiv', 'Content-Security-Policy')
  csp.setAttribute('content', FRAME_POLICY)
  doc.head.prepend(csp)
  return `<!doctype html>${doc.documentElement.outerHTML}`
}
