import { FileText } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { formatBytes, formatDate } from '@/shared/lib/format'
import { folderOf, type FileMatch } from '../model/data'

export interface SearchResultsProps {
  matches: readonly FileMatch[]
  /** Opens the preview of a file (side panel). */
  onOpen: (path: string) => void
}

/**
 * Files found by files.search: name, folder, size, modification date, and
 * the matching line of a content search. A click opens the preview.
 */
export function SearchResults({ matches, onOpen }: SearchResultsProps) {
  const { t, i18n } = useTranslation()
  if (matches.length === 0) {
    return <p className="px-3 py-2 text-muted-foreground">{t('files.noResults')}</p>
  }
  return (
    <ul aria-label={t('files.results', { count: matches.length })} className="flex flex-col py-1">
      {matches.map((m, i) => (
        <li key={`${m.path}:${String(m.line ?? 0)}:${String(i)}`} aria-label={m.name}>
          <button
            type="button"
            aria-label={t('files.open', { name: m.name })}
            className="flex w-full cursor-pointer items-start gap-2.5 px-3 py-1.5 text-left hover:bg-accent"
            onClick={() => {
              onOpen(m.path)
            }}
          >
            <FileText aria-hidden className="mt-0.5 size-3.5 flex-none text-muted-foreground" />
            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="flex items-baseline gap-2">
                <span className="truncate font-medium">{m.name}</span>
                <span className="min-w-0 flex-1 truncate text-[12px] text-muted-foreground">{folderOf(m.path)}</span>
              </span>
              {m.snippet !== undefined && (
                <span className="flex items-baseline gap-2 text-[12px]">
                  {m.line !== undefined && (
                    <span className="flex-none text-muted-foreground">{t('files.line', { line: m.line })}</span>
                  )}
                  <span className="min-w-0 truncate font-mono">{m.snippet}</span>
                </span>
              )}
            </span>
            <span className="flex flex-none flex-col items-end gap-0.5 text-[12px] text-muted-foreground">
              <span>{formatBytes(m.size, i18n.language)}</span>
              {m.modified !== undefined && <span>{formatDate(m.modified, i18n.language)}</span>}
            </span>
          </button>
        </li>
      ))}
    </ul>
  )
}
