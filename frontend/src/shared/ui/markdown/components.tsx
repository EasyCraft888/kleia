import type { Element, ElementContent } from 'hast'
import { AlertOctagon, AlertTriangle, Check, Copy, Info, Lightbulb, MessageSquareWarning } from 'lucide-react'
import { createContext, useContext, useRef, type MouseEvent, type ReactNode } from 'react'
import type { Components } from 'react-markdown'
import { useTranslation } from '@/shared/i18n'
import { CALLOUT_KINDS, type CalloutKind } from './callouts'
import { CodeBlock } from './code/CodeBlock'
import { tableToTsv, useCopy } from './copy'
import { MermaidBlock } from './diagram/MermaidBlock'

/** What the reader's elements need from their caller. */
export interface ReaderOptions {
  onOpenLink: (href: string) => void
  resolveImage?: ((src: string) => string | undefined) | undefined
}

/** The block being rendered: its source, and whether it is still streaming. */
export interface BlockState {
  source: string
  open: boolean
}

export const ReaderContext = createContext<ReaderOptions>({ onOpenLink: () => undefined })
export const BlockContext = createContext<BlockState>({ source: '', open: false })

function textOf(nodes: readonly ElementContent[]): string {
  return nodes.map((n) => (n.type === 'text' ? n.value : n.type === 'element' ? textOf(n.children) : '')).join('')
}

/** Whether the fenced code at the end of a block has its closing fence. */
export function fenceClosed(source: string): boolean {
  const lines = source.trimEnd().split('\n')
  const open = /^ {0,3}(`{3,}|~{3,})/.exec(lines[0] ?? '')
  if (open?.[1] === undefined) {
    // Indented code has no fence: it is complete as soon as it is read.
    return true
  }
  const fence = open[1]
  const last = (lines.at(-1) ?? '').trim()
  return lines.length > 1 && last.length >= fence.length && last.replaceAll(fence.charAt(0), '') === ''
}

function languageOf(code: Element): string {
  const classes = code.properties.className
  const list = Array.isArray(classes) ? classes : []
  const language = list.map(String).find((c) => c.startsWith('language-'))
  return language === undefined ? '' : language.slice('language-'.length)
}

function Pre({ node, children }: { node?: Element | undefined; children?: ReactNode }) {
  const block = useContext(BlockContext)
  const code = node?.children.find((c): c is Element => c.type === 'element' && c.tagName === 'code')
  if (node === undefined || code === undefined) {
    return <pre>{children}</pre>
  }
  const language = languageOf(code)
  const text = textOf(code.children)
  const start = node.position?.start.offset
  const end = node.position?.end.offset
  const complete =
    !block.open || start === undefined || end === undefined || fenceClosed(block.source.slice(start, end))
  if (language === 'math') {
    // Display math before KaTeX is loaded: its source, briefly.
    return <pre className="md-math-source">{text}</pre>
  }
  if (language === 'mermaid') {
    return <MermaidBlock source={text.replace(/\n$/, '')} complete={complete} />
  }
  return <CodeBlock code={text} language={language} complete={complete} />
}

function Table({ children }: { children?: ReactNode }) {
  const { t } = useTranslation()
  const { copied, copy } = useCopy()
  const table = useRef<HTMLTableElement>(null)
  return (
    <div className="md-table">
      <button
        type="button"
        className="md-icon-button md-table-copy"
        aria-label={copied ? t('markdown.copied') : t('markdown.table.copy')}
        onClick={() => {
          if (table.current !== null) {
            copy(tableToTsv(table.current))
          }
        }}
      >
        {copied ? <Check aria-hidden className="size-3.5" /> : <Copy aria-hidden className="size-3.5" />}
      </button>
      <div className="md-table-scroll">
        <table ref={table}>{children}</table>
      </div>
    </div>
  )
}

const CALLOUT_ICONS: Record<CalloutKind, typeof Info> = {
  note: Info,
  tip: Lightbulb,
  important: MessageSquareWarning,
  warning: AlertTriangle,
  caution: AlertOctagon,
}

function isCallout(kind: unknown): kind is CalloutKind {
  return CALLOUT_KINDS.includes(kind as CalloutKind)
}

function Blockquote({ node, children }: { node?: Element | undefined; children?: ReactNode }) {
  const { t } = useTranslation()
  const kind = node?.properties['dataCallout']
  if (!isCallout(kind)) {
    return <blockquote>{children}</blockquote>
  }
  const Icon = CALLOUT_ICONS[kind]
  return (
    <div className="md-callout" data-callout={kind} role="note">
      <p className="md-callout-title">
        <Icon aria-hidden className="size-4" />
        {t(`markdown.callout.${kind}`)}
      </p>
      {children}
    </div>
  )
}

/**
 * The element an in-document link points to, inside the same reader. GFM
 * prefixes footnote ids (`user-content-`); headings are matched either way.
 */
function anchorTarget(link: HTMLElement, id: string): HTMLElement | undefined {
  const root = link.closest('.md')
  if (root === null || id === '') {
    return undefined
  }
  let wanted = id
  try {
    wanted = decodeURIComponent(id)
  } catch {
    // A malformed escape: the id as written.
  }
  const ids = new Set([wanted, `user-content-${wanted}`])
  return Array.from(root.querySelectorAll<HTMLElement>('[id]')).find((element) => ids.has(element.id))
}

function Link({ href, children }: { href?: string | undefined; children?: ReactNode }) {
  const { onOpenLink } = useContext(ReaderContext)
  if (href === undefined || href === '') {
    return <span>{children}</span>
  }
  const open = (event: MouseEvent<HTMLAnchorElement>) => {
    event.preventDefault()
    if (href.startsWith('#')) {
      // A footnote or a heading of this document: scroll to it, never open it.
      anchorTarget(event.currentTarget, href.slice(1))?.scrollIntoView({ block: 'start', behavior: 'smooth' })
      return
    }
    onOpenLink(href)
  }
  return (
    <a href={href} onClick={open}>
      {children}
    </a>
  )
}

function Image({ src, alt }: { src?: string | Blob | undefined; alt?: string | undefined }) {
  const { t } = useTranslation()
  const { resolveImage } = useContext(ReaderContext)
  const url = typeof src === 'string' ? resolveImage?.(src) : undefined
  if (url === undefined) {
    return (
      <span className="md-image-blocked" title={typeof src === 'string' ? src : undefined}>
        {alt ? t('markdown.imageBlockedWithAlt', { alt }) : t('markdown.imageBlocked')}
      </span>
    )
  }
  return <img src={url} alt={alt ?? ''} />
}

/**
 * The reader's elements. One stable map for every render: what changes
 * (link handler, streamed block) travels through context, so react-markdown
 * never sees new component types.
 */
export const COMPONENTS: Components = {
  a: Link,
  img: Image,
  pre: Pre,
  table: Table,
  blockquote: Blockquote,
}
