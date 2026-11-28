import { CalendarDays } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { eventSentenceKey, type EventChange } from '../model/event'

export interface CalendarViewProps {
  change: EventChange
}

/**
 * A calendar write (E29-5): what it does in one plain sentence — the whole
 * series, one occurrence, or a single event — then the event as the
 * backend read it before asking: its start and its calendar.
 */
export function CalendarView({ change }: CalendarViewProps) {
  const { t } = useTranslation()
  const tr = t as unknown as (key: string, params: Record<string, string>) => string
  return (
    <section
      className="flex flex-col gap-2 rounded-md border bg-background p-3 text-[13px]"
      aria-label={t('validation.calendar.title')}
    >
      <p className="m-0 flex gap-2 font-medium">
        <CalendarDays aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
        {tr(eventSentenceKey(change), { title: change.title })}
      </p>
      <dl className="m-0 grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1">
        {change.start !== '' && (
          <>
            <dt className="text-muted-foreground">{t('validation.calendar.start')}</dt>
            <dd className="m-0">{change.start}</dd>
          </>
        )}
        <dt className="text-muted-foreground">{t('validation.calendar.calendar')}</dt>
        <dd className="m-0">{change.calendar !== '' ? change.calendar : t('validation.calendar.defaultCalendar')}</dd>
      </dl>
      <p className="m-0 text-[12px] text-muted-foreground">{t('validation.calendar.notify')}</p>
    </section>
  )
}
