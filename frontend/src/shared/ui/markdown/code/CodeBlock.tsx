import { Check, ChevronDown, ChevronUp, Copy, WrapText } from 'lucide-react'
import { useEffect, useState, type CSSProperties, type ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { useCopy } from '../copy'
import { highlight, highlighted, type Token } from './highlight'

export interface CodeBlockProps {
  code: string
  /** Info string of the fence (`ts`, `python`…); empty: plain text. */
  language?: string
  /**
   * The fence is closed. While it streams the block stays plain text, is
   * never collapsed, and is highlighted once complete.
   */
  complete?: boolean
  /** Extra buttons of the header, before Copy (diagram toggle…). */
  actions?: ReactNode
}

/** Above this many lines a finished block is collapsed. */
const COLLAPSE_LINES = 30
/** From this many lines the block shows line numbers. */
const NUMBER_LINES = 8

function useHighlight(code: string, language: string, enabled: boolean): Token[][] | undefined {
  const key = `${language}\0${code}`
  const [result, setResult] = useState<{ key: string; lines: Token[][] | undefined }>()
  // A block that remounts with code already highlighted shows it at once.
  const ready = enabled && language !== '' ? highlighted(code, language) : undefined
  useEffect(() => {
    if (!enabled || language === '' || ready !== undefined) {
      return
    }
    let live = true
    highlight(code, language).then(
      (lines) => {
        if (live) {
          setResult({ key, lines })
        }
      },
      () => {
        // An unknown grammar or a failed chunk: the plain text stays.
      },
    )
    return () => {
      live = false
    }
  }, [code, language, enabled, key, ready])
  return ready ?? (enabled && result?.key === key ? result.lines : undefined)
}

/** Diff line kinds, from their first character. */
function diffKind(line: string): string | undefined {
  if (line.startsWith('+++') || line.startsWith('---')) {
    return 'meta'
  }
  if (line.startsWith('@@')) {
    return 'hunk'
  }
  if (line.startsWith('+')) {
    return 'add'
  }
  if (line.startsWith('-')) {
    return 'del'
  }
  return undefined
}

function TokenSpan({ token }: { token: Token }) {
  if (token.light === undefined) {
    return <>{token.content}</>
  }
  // Colours through the CSSOM (never a style attribute in markup), so a
  // strict style-src CSP still applies them.
  const style = { color: token.light, '--shiki-dark': token.dark } as CSSProperties
  return <span style={style}>{token.content}</span>
}

/**
 * A fenced code block as the best assistants show it: language, Copy,
 * line wrap, highlighting in the theme, line numbers when long, diff
 * colours, and a collapsed view past 30 lines.
 */
export function CodeBlock({ code, language = '', complete = true, actions }: CodeBlockProps) {
  const { t } = useTranslation()
  const { copied, copy } = useCopy()
  const [wrap, setWrap] = useState(false)
  const [expanded, setExpanded] = useState(false)
  const source = code.endsWith('\n') ? code.slice(0, -1) : code
  const tokens = useHighlight(source, language, complete)
  const lines = source.split('\n')
  const isDiff = language === 'diff' || language === 'patch'
  const collapsible = complete && lines.length > COLLAPSE_LINES
  const collapsed = collapsible && !expanded
  const numbered = lines.length >= NUMBER_LINES

  return (
    <div className="md-code" data-language={language || undefined}>
      <div className="md-code-header" data-md-chrome="">
        <span className="md-code-language">{language || t('markdown.code.plain')}</span>
        <span className="md-code-actions">
          {actions}
          <button
            type="button"
            className="md-icon-button"
            aria-label={t('markdown.code.wrap')}
            aria-pressed={wrap}
            onClick={() => {
              setWrap((w) => !w)
            }}
          >
            <WrapText aria-hidden className="size-3.5" />
          </button>
          <button
            type="button"
            className="md-icon-button md-copy"
            aria-label={copied ? t('markdown.copied') : t('markdown.code.copy')}
            onClick={() => {
              copy(source)
            }}
          >
            {copied ? <Check aria-hidden className="size-3.5" /> : <Copy aria-hidden className="size-3.5" />}
            <span>{copied ? t('markdown.copied') : t('markdown.code.copy')}</span>
          </button>
        </span>
      </div>
      <pre
        className={cn(
          'md-code-body',
          wrap && 'md-code-wrap',
          numbered && 'md-code-numbered',
          collapsed && 'md-code-collapsed',
        )}
        data-highlighted={tokens === undefined ? undefined : ''}
      >
        <code>
          {lines.map((line, index) => (
            // Lines have no identity of their own: their position is it.
            <span key={index} className="md-code-line" data-diff={isDiff ? diffKind(line) : undefined}>
              {tokens?.[index] === undefined
                ? line
                : tokens[index].map((token, at) => <TokenSpan key={at} token={token} />)}
              {'\n'}
            </span>
          ))}
        </code>
      </pre>
      {collapsible && (
        <button
          type="button"
          className="md-code-toggle"
          data-md-chrome=""
          aria-expanded={expanded}
          onClick={() => {
            setExpanded((e) => !e)
          }}
        >
          {expanded ? <ChevronUp aria-hidden className="size-3.5" /> : <ChevronDown aria-hidden className="size-3.5" />}
          {expanded ? t('markdown.code.collapse') : t('markdown.code.showAll', { count: lines.length })}
        </button>
      )}
    </div>
  )
}
