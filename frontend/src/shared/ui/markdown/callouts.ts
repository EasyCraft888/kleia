import type { Blockquote, Root } from 'mdast'
import { visit } from 'unist-util-visit'

/** GitHub alert kinds, also rendered by VitePress (help pages, ADR 0006). */
export const CALLOUT_KINDS = ['note', 'tip', 'important', 'warning', 'caution'] as const
export type CalloutKind = (typeof CALLOUT_KINDS)[number]

const MARKER = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\][ \t]*(?:\r?\n|$)/i

/** The kind of a blockquote that opens with `[!KIND]`, marker removed. */
function takeKind(quote: Blockquote): CalloutKind | undefined {
  const paragraph = quote.children[0]
  if (paragraph?.type !== 'paragraph') {
    return undefined
  }
  const text = paragraph.children[0]
  if (text?.type !== 'text') {
    return undefined
  }
  const match = MARKER.exec(text.value)
  if (match?.[1] === undefined) {
    return undefined
  }
  text.value = text.value.slice(match[0].length)
  if (text.value === '') {
    paragraph.children.shift()
    // A break right after the marker line goes with it.
    if (paragraph.children[0]?.type === 'break') {
      paragraph.children.shift()
    }
  }
  if (paragraph.children.length === 0) {
    quote.children.shift()
  }
  return match[1].toLowerCase() as CalloutKind
}

/**
 * Remark plugin: `> [!NOTE]` blockquotes become callouts. The kind travels
 * as `data-callout` on the blockquote, which the reader renders with its
 * icon and title.
 */
export function remarkCallouts() {
  return (tree: Root) => {
    visit(tree, 'blockquote', (quote: Blockquote) => {
      const kind = takeKind(quote)
      if (kind !== undefined) {
        quote.data = { ...quote.data, hProperties: { dataCallout: kind } }
      }
    })
  }
}
