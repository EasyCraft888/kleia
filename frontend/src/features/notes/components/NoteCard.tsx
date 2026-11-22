import { FileText } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { formatDate } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import { excerpt, type NoteSummary } from '../model/data'

export interface NoteCardProps {
  note: NoteSummary & { body?: string }
  /** Opens the note in the side panel. */
  onOpen: (id: string) => void
}

/** A note of a tool call, in the thread: title, start of the body, update date, "Open". */
export function NoteCard({ note, onOpen }: NoteCardProps) {
  const { t, i18n } = useTranslation()
  const start = note.body === undefined ? '' : excerpt(note.body)
  return (
    <article aria-label={note.title} className="flex items-start gap-2.5 px-3 py-2">
      <FileText aria-hidden className="mt-0.5 size-3.5 flex-none text-muted-foreground" />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate font-medium">{note.title}</span>
        {start !== '' && <span className="line-clamp-2 text-[12px] text-muted-foreground">{start}</span>}
        <span className="text-[12px] text-muted-foreground">
          {t('notes.updated', { date: formatDate(new Date(note.updated), i18n.language) })}
        </span>
      </div>
      <Button
        size="sm"
        onClick={() => {
          onOpen(note.id)
        }}
      >
        {t('notes.openNote')}
      </Button>
    </article>
  )
}
