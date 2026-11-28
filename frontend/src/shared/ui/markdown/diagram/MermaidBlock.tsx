import { Check, Code2, Copy, FileImage, Workflow } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { useIsDark } from '@/shared/ui/theme'
import { CodeBlock } from '../code/CodeBlock'
import { useCopy } from '../copy'
import { drawnDiagram, renderDiagram, svgDataUrl, type Diagram } from './render'

export interface MermaidBlockProps {
  source: string
  /** The fence is closed: before that the source streams as code. */
  complete: boolean
}

type State = { key: string } & ({ status: 'drawn'; diagram: Diagram } | { status: 'failed' })

/**
 * Wait before drawing a source that changes in place (a note being typed):
 * each keystroke would otherwise queue a full render.
 */
const SETTLE_MS = 300

/**
 * A ```mermaid fence drawn as a diagram, with a Diagram / Source switch,
 * copy of the source and of the SVG. A diagram that cannot be drawn falls
 * back to its source as a code block, with a notice.
 */
export function MermaidBlock({ source, complete }: MermaidBlockProps) {
  const { t } = useTranslation()
  const dark = useIsDark()
  const svgCopy = useCopy()
  const sourceCopy = useCopy()
  const [showSource, setShowSource] = useState(false)
  const [state, setState] = useState<State>()
  const key = `${String(dark)}\0${source}`

  const cached = complete ? drawnDiagram(source, dark) : undefined

  useEffect(() => {
    if (!complete || cached !== undefined) {
      return
    }
    const abort = new AbortController()
    // The first drawing of a block starts at once; a redraw waits for the
    // source to settle.
    const timer = setTimeout(
      () => {
        renderDiagram(source, dark, abort.signal).then(
          (diagram) => {
            if (!abort.signal.aborted) {
              setState({ key, status: 'drawn', diagram })
            }
          },
          () => {
            if (!abort.signal.aborted) {
              setState({ key, status: 'failed' })
            }
          },
        )
      },
      state === undefined ? 0 : SETTLE_MS,
    )
    return () => {
      clearTimeout(timer)
      abort.abort()
    }
    // `state` only picks the delay: a new state must not restart the render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [source, dark, complete, key, cached])

  const current: State | undefined =
    cached === undefined ? (state?.key === key ? state : undefined) : { key, status: 'drawn', diagram: cached }
  if (!complete || current?.status === 'failed') {
    return (
      <div className="md-diagram-fallback">
        <CodeBlock code={source} language="mermaid" complete={complete} />
        {current?.status === 'failed' && (
          <p role="note" className="md-diagram-failed" data-md-chrome="">
            {t('markdown.diagram.failed')}
          </p>
        )}
      </div>
    )
  }

  // While a changed source is drawn again, the previous drawing stays.
  const diagram = current?.diagram ?? (state?.status === 'drawn' ? state.diagram : undefined)
  return (
    <figure className="md-diagram" aria-label={t('markdown.diagram.label')}>
      <div className="md-code-header" data-md-chrome="">
        <span className="md-code-language">{t('markdown.diagram.label')}</span>
        <span className="md-code-actions">
          <span role="group" aria-label={t('markdown.diagram.view')} className="md-segmented">
            <button
              type="button"
              aria-pressed={!showSource}
              onClick={() => {
                setShowSource(false)
              }}
            >
              <Workflow aria-hidden className="size-3.5" />
              {t('markdown.diagram.preview')}
            </button>
            <button
              type="button"
              aria-pressed={showSource}
              onClick={() => {
                setShowSource(true)
              }}
            >
              <Code2 aria-hidden className="size-3.5" />
              {t('markdown.diagram.source')}
            </button>
          </span>
          {diagram !== undefined && (
            <button
              type="button"
              className="md-icon-button"
              aria-label={svgCopy.copied ? t('markdown.copied') : t('markdown.diagram.copySvg')}
              onClick={() => {
                svgCopy.copy(diagram.svg)
              }}
            >
              {svgCopy.copied ? (
                <Check aria-hidden className="size-3.5" />
              ) : (
                <FileImage aria-hidden className="size-3.5" />
              )}
            </button>
          )}
          <button
            type="button"
            className="md-icon-button"
            aria-label={sourceCopy.copied ? t('markdown.copied') : t('markdown.diagram.copySource')}
            onClick={() => {
              sourceCopy.copy(source)
            }}
          >
            {sourceCopy.copied ? <Check aria-hidden className="size-3.5" /> : <Copy aria-hidden className="size-3.5" />}
          </button>
        </span>
      </div>
      {showSource ? (
        <pre className="md-code-body">
          <code>{source}</code>
        </pre>
      ) : diagram === undefined ? (
        <p role="status" className="md-diagram-pending" data-md-chrome="">
          {t('markdown.diagram.rendering')}
        </p>
      ) : (
        <div className="md-diagram-canvas">
          <img
            src={svgDataUrl(diagram.svg)}
            alt={diagram.title ?? t('markdown.diagram.label')}
            draggable={false}
            style={diagram.width === undefined ? undefined : { maxWidth: `${String(diagram.width)}px` }}
          />
        </div>
      )}
    </figure>
  )
}
