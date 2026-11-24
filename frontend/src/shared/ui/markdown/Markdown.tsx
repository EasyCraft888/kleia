import { memo, useMemo, type Ref } from 'react'
import ReactMarkdown, { type Options } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import { MATH_OPTIONS, splitBlocks } from './blocks'
import { remarkCallouts } from './callouts'
import { BlockContext, COMPONENTS, ReaderContext, type ReaderOptions } from './components'
import { rehypeHeadingIds } from './headingIds'
import { hasMath, useKatexPlugins } from './math/katex'
import { normalizeMath, repairTail } from './repair'
import './markdown.css'

export interface MarkdownProps {
  /** Markdown text (GFM). It may come from the model: it is never trusted. */
  children: string
  /**
   * Called on every link click, in place of navigation: a link must never
   * load a page in the application's WebView.
   */
  onOpenLink: (href: string) => void
  /**
   * Returns the URL to display for a trusted image (bundled resource), or
   * undefined to block it. Without a resolver no image is loaded: a remote
   * image can exfiltrate data through its URL.
   */
  resolveImage?: (src: string) => string | undefined
  /** Adds VitePress-style identifiers (anchors) to headings. */
  headingIds?: boolean
  /**
   * The text is still growing (a streamed answer): half-written syntax in
   * its last block is closed, and code and diagrams wait for their fence to
   * close. An answer renders block by block, so only a changed block
   * renders again.
   */
  streaming?: boolean
  /** The rendered element (copy as text, find in document). */
  ref?: Ref<HTMLDivElement>
}

type Plugins = NonNullable<Options['remarkPlugins']>

const REMARK: Plugins = [remarkGfm, [remarkMath, MATH_OPTIONS], remarkCallouts]

interface BlockProps {
  text: string
  open: boolean
  rehypePlugins: Plugins
}

/** One top-level block: renders again only when its own text changes. */
const Block = memo(function Block({ text, open, rehypePlugins }: BlockProps) {
  const state = useMemo(() => ({ source: text, open }), [text, open])
  return (
    <BlockContext.Provider value={state}>
      <ReactMarkdown remarkPlugins={REMARK} rehypePlugins={rehypePlugins} components={COMPONENTS}>
        {text}
      </ReactMarkdown>
    </BlockContext.Provider>
  )
})

/**
 * Shared Markdown reader (model answers, help, notes, documents). Safe by
 * default: no raw HTML, dangerous URLs neutralised, no remote image, no link
 * navigates on its own (ADR 0006). Code is highlighted, `$$` math typeset
 * and Mermaid diagrams drawn from bundled, lazily loaded libraries, each
 * under the limits of ADR 0046.
 */
export const Markdown = memo(function Markdown({
  children,
  onOpenLink,
  resolveImage,
  headingIds = false,
  streaming = false,
  ref,
}: MarkdownProps) {
  const source = normalizeMath(children)
  const katex = useKatexPlugins(hasMath(source))
  const rehypePlugins = useMemo<Plugins>(
    () => [...(katex ?? []), ...(headingIds ? [rehypeHeadingIds] : [])],
    [katex, headingIds],
  )
  const options = useMemo<ReaderOptions>(() => ({ onOpenLink, resolveImage }), [onOpenLink, resolveImage])
  // An answer is split even once complete: when it stops streaming it keeps
  // its blocks, so nothing remounts (code stays highlighted, diagrams stay
  // drawn, a block keeps its wrap or expanded state). A document with
  // heading ids is one block: its duplicate headings are numbered across
  // the whole text, as VitePress does.
  const blocks = useMemo(() => (headingIds ? [source] : splitBlocks(source)), [source, headingIds])
  const last = blocks.length - 1
  return (
    <ReaderContext.Provider value={options}>
      <div ref={ref} className="md">
        {blocks.map((block, index) => (
          <Block
            // Blocks only ever grow at the end: the position is the identity.
            key={index}
            text={streaming && index === last ? repairTail(block) : block}
            open={streaming && index === last}
            rehypePlugins={rehypePlugins}
          />
        ))}
      </div>
    </ReaderContext.Provider>
  )
})
