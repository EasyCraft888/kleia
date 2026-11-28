import type { MouseEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import { openExternal } from '../api/openExternal'
import { safeHttpUrl, type WebSearchResult } from '../model/results'
import { logger } from '@/shared/logging'

export interface WebSearchResultsProps {
  results: WebSearchResult[]
  /** The query of the search, for the empty state. */
  query: string
}

function ResultCard({ result }: { result: WebSearchResult }) {
  // External content: plain React text only, and only a web link is clickable.
  const url = safeHttpUrl(result.url)
  const open = (event: MouseEvent<HTMLAnchorElement>, href: string) => {
    event.preventDefault()
    openExternal(href).catch((error: unknown) => {
      logger.error('websearch: opening the link failed', error)
    })
  }
  return (
    <li className="flex flex-col gap-0.5 rounded-md border px-2.5 py-2">
      {url === null ? (
        <span className="font-medium">{result.title}</span>
      ) : (
        <a
          href={url.href}
          title={url.href}
          onClick={(event) => {
            open(event, url.href)
          }}
          className="font-medium text-primary hover:underline"
        >
          {result.title}
        </a>
      )}
      {url !== null && <span className="text-[12px] text-muted-foreground">{url.hostname}</span>}
      <p className="m-0 line-clamp-3 text-muted-foreground">{result.snippet}</p>
    </li>
  )
}

/** Result cards of a web search: title link, source host, snippet. */
export function WebSearchResults({ results, query }: WebSearchResultsProps) {
  const { t } = useTranslation()
  if (results.length === 0) {
    return <p className="m-0 font-sans text-muted-foreground">{t('webSearch.noResults', { query })}</p>
  }
  return (
    <ul aria-label={t('webSearch.results')} className="m-0 flex list-none flex-col gap-2 p-0 font-sans text-[13px]">
      {results.map((result, i) => (
        // Results have no identity of their own; their order is fixed.
        <ResultCard key={i} result={result} />
      ))}
    </ul>
  )
}
