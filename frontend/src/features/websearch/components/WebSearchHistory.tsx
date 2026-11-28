import { ChevronDown } from 'lucide-react'
import { useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/shared/ui/collapsible'
import { cn } from '@/shared/lib/cn'
import type { WebSearchEntry } from '../api/history'
import { formatSearchedAt } from '../model/date'
import { parseWebSearchResults } from '../model/results'
import { useWebSearchHistory } from '../model/useWebSearchHistory'
import { WebSearchResults } from './WebSearchResults'

export interface WebSearchHistoryProps {
  /** Opens a conversation in the centre; the panel stays open. */
  onOpenConversation: (id: string) => void
  /** Opens the settings, where the module is turned on. */
  onOpenSettings: () => void
}

function Entry({ entry, onOpenConversation }: { entry: WebSearchEntry; onOpenConversation: (id: string) => void }) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  // External content, validated as in the chat (ADR 0011): unexpected data
  // leaves the entry without results.
  const results = parseWebSearchResults(entry.data)
  const query = <span className="min-w-0 flex-1 break-words font-medium">{entry.query}</span>
  return (
    <li className="px-3 py-2">
      <Collapsible open={open} onOpenChange={setOpen} className="flex flex-col gap-1">
        {results === null ? (
          <div className="flex items-start gap-2">{query}</div>
        ) : (
          <CollapsibleTrigger className="flex w-full cursor-pointer items-start gap-2 rounded-md text-left hover:bg-accent">
            {query}
            <ChevronDown
              aria-hidden
              className={cn('mt-0.5 size-3.5 flex-none transition-transform', open && 'rotate-180')}
            />
          </CollapsibleTrigger>
        )}
        <div className="flex flex-wrap items-center gap-x-2 text-[12px] text-muted-foreground">
          <Button
            variant="link"
            size="sm"
            className="min-w-0 truncate"
            onClick={() => {
              onOpenConversation(entry.conversationId)
            }}
          >
            {entry.conversationTitle === '' ? t('conversations.untitled') : entry.conversationTitle}
          </Button>
          {entry.at !== undefined && (
            <time dateTime={entry.at.toISOString()}>{formatSearchedAt(entry.at, i18n.language)}</time>
          )}
        </div>
        {results !== null && (
          <CollapsibleContent className="pt-1">
            <WebSearchResults results={results} query={entry.query} />
          </CollapsibleContent>
        )}
      </Collapsible>
    </li>
  )
}

/**
 * The "Web search" side panel: the most recent successful web searches
 * across the conversations, newest first, each with its conversation and
 * its results, collapsed. With the module off, a notice points to the
 * settings.
 */
export function WebSearchHistory({ onOpenConversation, onOpenSettings }: WebSearchHistoryProps) {
  const { t } = useTranslation()
  const { history, error } = useWebSearchHistory()
  if (error !== undefined) {
    return (
      <p className="p-4 text-primary">
        <ErrorMessage error={error} />
      </p>
    )
  }
  if (history === undefined) {
    return null
  }
  return (
    <div className="flex flex-col gap-3 p-3">
      {!history.enabled && (
        <div className="flex flex-col items-start gap-2 rounded-md border px-3 py-2">
          <p className="m-0 text-muted-foreground">
            {t('webSearch.history.off', { path: t('webSearch.history.path') })}
          </p>
          <Button size="sm" onClick={onOpenSettings}>
            {t('webSearch.history.openSettings')}
          </Button>
        </div>
      )}
      {history.enabled && history.entries.length === 0 && (
        <p className="m-0 text-muted-foreground">{t('webSearch.history.empty')}</p>
      )}
      {history.entries.length > 0 && (
        <ul
          aria-label={t('webSearch.history.list')}
          className="m-0 flex list-none flex-col divide-y rounded-md border p-0"
        >
          {history.entries.map((e, i) => (
            // Call ids repeat within a conversation; the list is fixed once loaded.
            <Entry
              key={`${String(i)}/${e.conversationId}/${e.callId}`}
              entry={e}
              onOpenConversation={onOpenConversation}
            />
          ))}
        </ul>
      )}
    </div>
  )
}
