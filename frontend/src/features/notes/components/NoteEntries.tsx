import { FileText } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { formatDate } from '@/shared/lib/format'
import type { NoteEntry } from '../model/data'

export interface NoteEntriesProps {
  notes: readonly NoteEntry[]
  /** Accessible name of the list. */
  label: string
  onOpen: (id: string) => void
}

/** Notes as a compact list: title, update date, extract of a search hit. A click opens the note. */
export function NoteEntries({ notes, label, onOpen }: NoteEntriesProps) {
  const { t, i18n } = useTranslation()
  return (
    <ul aria-label={label} className="flex flex-col py-1">
      {notes.map((n) => (
        <li key={n.id} aria-label={n.title}>
          <button
            type="button"
            aria-label={t('notes.open', { title: n.title })}
            className="flex w-full cursor-pointer items-start gap-2.5 px-3 py-1.5 text-left hover:bg-accent"
            onClick={() => {
              onOpen(n.id)
            }}
          >
            <FileText aria-hidden className="mt-0.5 size-3.5 flex-none text-muted-foreground" />
            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="truncate font-medium">{n.title}</span>
              {n.snippet !== undefined && n.snippet !== '' && (
                <span className="truncate text-[12px] text-muted-foreground">{n.snippet}</span>
              )}
            </span>
            <span className="flex-none text-[12px] text-muted-foreground">
              {formatDate(new Date(n.updated), i18n.language)}
            </span>
          </button>
        </li>
      ))}
    </ul>
  )
}
