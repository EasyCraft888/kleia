import { Paperclip } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { formatListDate } from '@/shared/lib/format'
import { Badge } from '@/shared/ui/badge'
import type { InboxItem } from '../api/email'

export interface InboxListProps {
  messages: InboxItem[]
  onOpen: (id: string) => void
}

/** The merged inbox, newest first: account, sender, subject, date, unread. */
export function InboxList({ messages, onOpen }: InboxListProps) {
  const { t, i18n } = useTranslation()
  const now = new Date()
  return (
    <ul className="flex flex-col">
      {messages.map((m) => (
        <li key={m.id} className="border-b border-border last:border-b-0">
          <button
            type="button"
            className="flex w-full cursor-pointer flex-col gap-0.5 px-4 py-2 text-left hover:bg-accent"
            onClick={() => {
              onOpen(m.id)
            }}
          >
            <span className="flex items-center gap-2 text-[12px] text-muted-foreground">
              <span className="truncate">{m.from.name === '' ? m.from.email : m.from.name}</span>
              <span className="ml-auto shrink-0">{formatListDate(new Date(m.date), now, i18n.language)}</span>
            </span>
            <span className={m.seen ? 'truncate' : 'truncate font-semibold'}>{m.subject}</span>
            <span className="flex items-center gap-1.5">
              <Badge variant="outline">{m.account}</Badge>
              {!m.seen && <Badge variant="accent">{t('email.unread')}</Badge>}
              {m.hasAttachments && (
                <Paperclip aria-label={t('email.hasAttachments')} className="size-3.5 text-muted-foreground" />
              )}
            </span>
          </button>
        </li>
      ))}
    </ul>
  )
}
