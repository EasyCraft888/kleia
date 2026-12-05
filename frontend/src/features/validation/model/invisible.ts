/** A run of text as shown: plain, or one character that would not show, written as its code point. */
export interface ShownPart {
  text: string
  /** The part stands for a character that would not show as itself. */
  escaped: boolean
}

/**
 * The characters that make shown text differ from the text that runs (Trojan
 * Source): every control (Cc) but the line feed and the tab, every format
 * character (Cf: bidi embeddings, overrides and isolates, zero-width
 * characters, the byte order mark, tags), lone surrogates, private use and
 * unassigned code points (Cs, Co, Cn), and the line and paragraph separators.
 */
const HIDDEN = /(?![\n\t])[\p{C}\p{Zl}\p{Zp}]/gu

/**
 * Splits text into what shows as itself and the characters that would not,
 * each written `\u{202E}`: the approval window shows the script that runs,
 * not the one bidi controls or invisible characters draw.
 */
export function revealHidden(text: string): ShownPart[] {
  const parts: ShownPart[] = []
  let start = 0
  for (const match of text.matchAll(HIDDEN)) {
    if (match.index > start) {
      parts.push({ text: text.slice(start, match.index), escaped: false })
    }
    const codePoint = match[0].codePointAt(0) ?? 0
    parts.push({ text: `\\u{${codePoint.toString(16).toUpperCase().padStart(4, '0')}}`, escaped: true })
    start = match.index + match[0].length
  }
  if (start < text.length || parts.length === 0) {
    parts.push({ text: text.slice(start), escaped: false })
  }
  return parts
}
