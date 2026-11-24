import { Search } from 'lucide-react'
import { useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { FindBar } from './find/FindBar'
import { useDomScan, useFind } from './find/useFind'
import { Markdown, type MarkdownProps } from './Markdown'

export interface Heading {
  id: string
  text: string
  level: number
}

/** Below this many headings a document has no table of contents. */
const TOC_MIN = 3

/** The headings of a rendered document (h1–h3 with an id), in order. */
export function headingsOf(root: HTMLElement): Heading[] {
  return Array.from(root.querySelectorAll<HTMLHeadingElement>('h1[id], h2[id], h3[id]')).map((h) => ({
    id: h.id,
    text: h.textContent,
    level: Number(h.tagName.slice(1)),
  }))
}

function sameHeadings(a: readonly Heading[], b: readonly Heading[]): boolean {
  return a.length === b.length && a.every((h, i) => h.id === b[i]?.id && h.text === b[i].text)
}

export type MarkdownDocumentProps = Omit<MarkdownProps, 'headingIds' | 'streaming' | 'ref'> & {
  className?: string
}

/**
 * A Markdown document to read rather than an answer: the reader with a find
 * bar (the button or Cmd/Ctrl+F) and, when wide enough and long enough, a
 * table of contents beside the text.
 */
export function MarkdownDocument({ className, children, ...props }: MarkdownDocumentProps) {
  const { t } = useTranslation()
  const body = useRef<HTMLDivElement>(null)
  const container = useRef<HTMLDivElement>(null)
  const [finding, setFinding] = useState(false)
  const [query, setQuery] = useState('')
  const [headings, setHeadings] = useState<Heading[]>([])
  const find = useFind(body, finding ? query : '')
  useDomScan(
    body,
    (element) => {
      const next = headingsOf(element)
      setHeadings((prev) => (sameHeadings(prev, next) ? prev : next))
    },
    [],
  )

  const onKeyDown = (event: KeyboardEvent) => {
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'f') {
      event.preventDefault()
      setFinding(true)
    }
  }
  const goTo = (id: string) => {
    body.current?.querySelector(`[id="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'start', behavior: 'smooth' })
  }
  const toc = headings.length >= TOC_MIN

  return (
    // The shortcut works wherever the focus is inside the document; a click
    // in the text focuses the document itself (tabIndex -1), so it works
    // there too.
    <div ref={container} tabIndex={-1} className={cn('md-document', className)} onKeyDown={onKeyDown}>
      <div className="md-document-toolbar">
        {finding ? (
          <FindBar
            query={query}
            onQuery={setQuery}
            find={find}
            onClose={() => {
              setFinding(false)
              // The field goes away: the focus stays in the document, so
              // Cmd/Ctrl+F opens the bar again.
              container.current?.focus({ preventScroll: true })
            }}
          />
        ) : (
          <button
            type="button"
            className="md-icon-button"
            aria-label={t('markdown.find.open')}
            onClick={() => {
              setFinding(true)
            }}
          >
            <Search aria-hidden className="size-3.5" />
          </button>
        )}
      </div>
      <div className={cn('md-document-layout', toc && 'md-document-with-toc')}>
        <Markdown ref={body} headingIds {...props}>
          {children}
        </Markdown>
        {toc && (
          <nav aria-label={t('markdown.toc')} className="md-toc">
            <p className="md-toc-title">{t('markdown.toc')}</p>
            <ul>
              {headings.map((h) => (
                <li key={h.id} data-level={h.level}>
                  <a
                    href={`#${h.id}`}
                    onClick={(event) => {
                      event.preventDefault()
                      goTo(h.id)
                    }}
                  >
                    {h.text}
                  </a>
                </li>
              ))}
            </ul>
          </nav>
        )}
      </div>
    </div>
  )
}
