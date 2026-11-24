/**
 * Code spans and fences, left untouched by the rewrites below. An open fence
 * runs to the end of the text, as the parser reads it.
 */
const CODE = /(```[\s\S]*?(?:```|$)|~~~[\s\S]*?(?:~~~|$)|`[^`\n]*`)/

/** Applies `rewrite` to the prose of `source`, never inside code. */
function outsideCode(source: string, rewrite: (prose: string) => string): string {
  return source
    .split(CODE)
    .map((part, index) => (index % 2 === 1 ? part : rewrite(part)))
    .join('')
}

/**
 * Models write math as `\(…\)` and `\[…\]` as often as with dollars: both
 * become the `$$` math the renderer reads. A single `$` is never math, so
 * "$5 and $10" stays text.
 */
export function normalizeMath(source: string): string {
  if (!source.includes('\\(') && !source.includes('\\[')) {
    return source
  }
  return outsideCode(source, (prose) =>
    prose
      .replace(/\\\[([\s\S]+?)\\\]/g, (_, body: string) => `\n$$\n${body.trim()}\n$$\n`)
      .replace(/\\\(([\s\S]+?)\\\)/g, (_, body: string) => `$$${body.trim()}$$`),
  )
}

function count(text: string, token: string): number {
  return text.split(token).length - 1
}

/**
 * Closes what a streamed text left open in its last block, so half-written
 * syntax renders as it will once complete instead of flashing raw markers:
 * `**bold`, an inline code span, a `$$` formula, a link whose address is
 * still coming. A fence needs nothing: the parser runs it to the end.
 */
export function repairTail(block: string): string {
  if (/^ {0,3}(```|~~~)/.test(block)) {
    return block
  }
  // A link whose address is still streaming shows its label alone.
  let text = block.replace(/\[([^\]\n]*)\]\([^)\s]*$/, '$1')
  // An opening marker with nothing after it yet is dropped (a closing one
  // is kept: the markers before it are odd).
  const dangling = /(\*\*|`|\$\$)\s*$/.exec(text)
  if (dangling?.[1] !== undefined && count(text.slice(0, dangling.index), dangling[1]) % 2 === 0) {
    text = text.slice(0, dangling.index)
  }
  const prose = text.replace(/`[^`\n]*`/g, '')
  if (count(prose, '`') % 2 === 1) {
    text += '`'
  }
  const withoutCode = text.replace(/`[^`\n]*`/g, '')
  if (count(withoutCode, '$$') % 2 === 1) {
    text += '$$'
  }
  if (count(withoutCode.replace(/\$\$[\s\S]*?\$\$/g, ''), '**') % 2 === 1) {
    text += '**'
  }
  return text
}
