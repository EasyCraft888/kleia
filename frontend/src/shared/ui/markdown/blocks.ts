import { fromMarkdown } from 'mdast-util-from-markdown'
import { gfmFromMarkdown } from 'mdast-util-gfm'
import { mathFromMarkdown } from 'mdast-util-math'
import { gfm } from 'micromark-extension-gfm'
import { math } from 'micromark-extension-math'

/**
 * A footnote or a link reference definition is shared across the whole
 * document: a reference in one block resolves to a definition in another.
 * Such a document is not split.
 */
const DEFINITION = /^ {0,3}\[[^\]\n]+\]:/m

/** Parsing options shared with the renderer (same GFM and math syntax). */
export const MATH_OPTIONS = { singleDollarTextMath: false } as const

/**
 * Splits Markdown into its top-level blocks (paragraph, list, fence, table…),
 * at the offsets the parser gives. While an answer streams, only its last
 * block changes: the others keep their text, so a memoised block never
 * renders again. Returns the whole text as one block when splitting would
 * change the meaning (shared definitions).
 */
export function splitBlocks(source: string): string[] {
  if (source.trim() === '') {
    return []
  }
  if (DEFINITION.test(source)) {
    return [source]
  }
  const tree = fromMarkdown(source, {
    extensions: [gfm(), math(MATH_OPTIONS)],
    mdastExtensions: [gfmFromMarkdown(), mathFromMarkdown()],
  })
  const blocks: string[] = []
  for (const node of tree.children) {
    const start = node.position?.start.offset
    const end = node.position?.end.offset
    if (start === undefined || end === undefined) {
      return [source]
    }
    blocks.push(source.slice(start, end))
  }
  return blocks
}
