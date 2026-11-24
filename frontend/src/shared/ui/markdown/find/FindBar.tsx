import { ChevronDown, ChevronUp, X } from 'lucide-react'
import { useEffect, useRef, type KeyboardEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import type { FindState } from './useFind'

export interface FindBarProps {
  query: string
  onQuery: (query: string) => void
  find: FindState
  onClose: () => void
}

/** The find field of a document: count, previous / next, Enter / Shift+Enter, Esc. */
export function FindBar({ query, onQuery, find, onClose }: FindBarProps) {
  const { t } = useTranslation()
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => {
    input.current?.focus()
    input.current?.select()
  }, [])
  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Enter') {
      event.preventDefault()
      if (event.shiftKey) {
        find.previous()
      } else {
        find.next()
      }
    }
  }
  // Escape closes the bar from the field or any of its buttons.
  const onBarKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      onClose()
    }
  }
  return (
    <div role="search" className="md-find" onKeyDown={onBarKeyDown}>
      <input
        ref={input}
        type="search"
        value={query}
        aria-label={t('markdown.find.field')}
        placeholder={t('markdown.find.placeholder')}
        onChange={(event) => {
          onQuery(event.target.value)
        }}
        onKeyDown={onKeyDown}
      />
      <span className="md-find-count" aria-live="polite">
        {query === ''
          ? ''
          : find.total === 0
            ? t('markdown.find.none')
            : t('markdown.find.count', { current: find.current + 1, total: find.total })}
      </span>
      <button
        type="button"
        className="md-icon-button"
        aria-label={t('markdown.find.previous')}
        disabled={find.total === 0}
        onClick={find.previous}
      >
        <ChevronUp aria-hidden className="size-3.5" />
      </button>
      <button
        type="button"
        className="md-icon-button"
        aria-label={t('markdown.find.next')}
        disabled={find.total === 0}
        onClick={find.next}
      >
        <ChevronDown aria-hidden className="size-3.5" />
      </button>
      <button type="button" className="md-icon-button" aria-label={t('markdown.find.close')} onClick={onClose}>
        <X aria-hidden className="size-3.5" />
      </button>
    </div>
  )
}
