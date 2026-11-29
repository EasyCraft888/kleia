const ELLIPSIS = '…'

/**
 * Shortens `text` to at most `max` characters by cutting its middle, so that
 * both ends stay readable: "quarterly-rep…-final.pdf". The end keeps a
 * little more than the start, for a file's extension. Characters are code
 * points: an emoji is never cut in two.
 */
export function truncateMiddle(text: string, max: number): string {
  const chars = Array.from(text)
  if (chars.length <= max) {
    return text
  }
  if (max <= 1) {
    return ELLIPSIS.slice(0, Math.max(max, 0))
  }
  const kept = max - 1
  const head = Math.floor(kept / 2)
  const tail = kept - head
  return chars.slice(0, head).join('') + ELLIPSIS + chars.slice(chars.length - tail).join('')
}

/** "report.pdf" of "/Users/me/Q3/report.pdf", whatever its separator (a Windows path too). */
export function fileName(path: string): string {
  return path.slice(Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\')) + 1)
}
