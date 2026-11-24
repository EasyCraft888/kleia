import type { Nodes } from 'mdast'
import { fromMarkdown } from 'mdast-util-from-markdown'
import { gfmFromMarkdown } from 'mdast-util-gfm'
import { gfm } from 'micromark-extension-gfm'

interface Span {
  start: number
  end: number
}

/** Offsets of every code span and code block (fenced or indented), as the parser reads them. */
function codeSpans(source: string): Span[] {
  const tree = fromMarkdown(source, { extensions: [gfm()], mdastExtensions: [gfmFromMarkdown()] })
  const spans: Span[] = []
  const visit = (node: Nodes) => {
    if (node.type === 'code' || node.type === 'inlineCode') {
      const start = node.position?.start.offset
      const end = node.position?.end.offset
      if (start !== undefined && end !== undefined) {
        spans.push({ start, end })
      }
      return
    }
    if ('children' in node) {
      for (const child of node.children) {
        visit(child)
      }
    }
  }
  visit(tree)
  return spans
}

/** Applies `rewrite` to the prose of `source`, never inside code. */
function outsideCode(source: string, rewrite: (prose: string) => string): string {
  let out = ''
  let at = 0
  for (const span of codeSpans(source)) {
    out += rewrite(source.slice(at, span.start)) + source.slice(span.start, span.end)
    at = span.end
  }
  return out + rewrite(source.slice(at))
}

/**
 * What a TeX formula has and an escaped bracket (`\[optional\]`, `\[1\]`, as
 * Markdown exports write them) has not: a command, a script, an operator,
 * a group.
 */
const TEX = /[\\^_={}+\-*/<>|]/

/**
 * Models write math as `\(…\)` and `\[…\]` as often as with dollars: both
 * become the `$$` math the renderer reads. A `\[…\]` without any TeX is an
 * escaped bracket and stays text (`\(` is hardly ever an escaped
 * parenthesis). A single `$` is never math, so "$5 and $10" stays text.
 */
export function normalizeMath(source: string): string {
  if (!source.includes('\\(') && !source.includes('\\[')) {
    return source
  }
  const display = (body: string) => TEX.test(body) || body.includes('\n')
  return outsideCode(source, (prose) =>
    prose
      .replace(/\\\[([\s\S]+?)\\\]/g, (whole, body: string) => (display(body) ? `\n$$\n${body.trim()}\n$$\n` : whole))
      .replace(/\\\(([\s\S]+?)\\\)/g, (_, body: string) => `$$${body.trim()}$$`),
  )
}

function count(text: string, token: string): number {
  return text.split(token).length - 1
}

/** A fence line, inside a quote or a list item as well. */
const FENCE = /^[ \t>]*(?:(?:[-*+]|\d+[.)])[ \t]+)?(`{3,}|~{3,})(.*)$/

interface Fences {
  /** The text without its fenced code. */
  prose: string
  /** A fence is still open at the end: whatever follows is code. */
  open: boolean
  /** The text ends with a closing fence. */
  endsInCode: boolean
}

/** Separates fenced code, wherever it sits in the block, from its prose. */
function fences(text: string): Fences {
  const prose: string[] = []
  let fence: string | undefined
  let endsInCode = false
  for (const line of text.split('\n')) {
    const match = FENCE.exec(line)
    endsInCode = false
    if (fence === undefined) {
      if (match?.[1] === undefined) {
        prose.push(line)
      } else {
        fence = match[1]
      }
    } else if (
      match?.[1] !== undefined &&
      match[1].startsWith(fence.charAt(0)) &&
      match[1].length >= fence.length &&
      match[2]?.trim() === ''
    ) {
      fence = undefined
      endsInCode = true
    }
  }
  return { prose: prose.join('\n'), open: fence !== undefined, endsInCode }
}

/**
 * Closes what a streamed text left open in its last block, so half-written
 * syntax renders as it will once complete instead of flashing raw markers:
 * `**bold`, an inline code span, a `$$` formula, a link or image whose
 * address is still coming. Code needs nothing: an open fence runs to the
 * end, and markers inside fenced code, wherever it sits, are not counted.
 */
export function repairTail(block: string): string {
  const { open, endsInCode } = fences(block)
  if (open || endsInCode) {
    return block
  }
  // A link whose address is still streaming shows its label alone; an
  // image shows nothing yet.
  let text = block.replace(/(!?)\[([^\]\n]*)\]\([^)\s]*$/, (_, bang: string, label: string) =>
    bang === '' ? label : '',
  )
  // An opening marker with nothing after it yet is dropped (a closing one
  // is kept: the markers before it are odd).
  const dangling = /(\*\*|`|\$\$)\s*$/.exec(text)
  if (dangling?.[1] !== undefined) {
    const before = fences(text.slice(0, dangling.index)).prose
    if (count(before, dangling[1]) % 2 === 0) {
      text = text.slice(0, dangling.index)
    }
  }
  if (count(fences(text).prose.replace(/`[^`\n]*`/g, ''), '`') % 2 === 1) {
    text += '`'
  }
  const withoutCode = fences(text).prose.replace(/`[^`\n]*`/g, '')
  if (count(withoutCode, '$$') % 2 === 1) {
    text += '$$'
  }
  if (count(withoutCode.replace(/\$\$[\s\S]*?\$\$/g, ''), '**') % 2 === 1) {
    text += '**'
  }
  return text
}
