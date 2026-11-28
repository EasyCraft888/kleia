import { CalendarDays, RefreshCw, TriangleAlert } from 'lucide-react'
import { ErrorMessage, toAppError, useErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Alert, AlertDescription } from '@/shared/ui/alert'
import { Button } from '@/shared/ui/button'
import type { AccountFailure, CalendarAgendaPage, CalendarEventItem } from '../api/calendar'
import { datedEnds, daysBetween, formatDay, formatShortDay, formatTime, groupByDay } from '../model/agenda'
import { useAgenda } from '../model/useAgenda'

export interface AgendaPanelProps {
  /** Opens Settings › Calendar, where the sources are turned on. */
  onOpenSettings?: () => void
}

/** No calendar source is turned on: they are in Settings › Calendar. */
function NoSource({ onOpenSettings }: AgendaPanelProps) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col items-center gap-2 p-6 text-center">
      <CalendarDays aria-hidden className="size-6 text-muted-foreground" />
      <p className="font-medium">{t('calendar.agenda.noSource')}</p>
      <p className="text-[12px] text-muted-foreground">{t('calendar.agenda.noSourceHint')}</p>
      {onOpenSettings !== undefined && (
        <Button variant="link" onClick={onOpenSettings}>
          {t('calendar.agenda.openSettings')}
        </Button>
      )}
    </div>
  )
}

/** The sources that did not answer, each by its error, beside the others' events. */
function Failures({ failures, all }: { failures: AccountFailure[]; all: boolean }) {
  const { t } = useTranslation()
  const message = useErrorMessage()
  return (
    <Alert role="alert">
      <TriangleAlert aria-hidden className="text-primary" />
      <AlertDescription>
        <p className="font-medium">{all ? t('calendar.agenda.allFailed') : t('calendar.agenda.someFailed')}</p>
        {failures.map((f) => (
          <p key={f.account} className="text-[12px] text-muted-foreground">
            {toAppError(f.error).params['account'] === f.account
              ? message(f.error)
              : t('calendar.agenda.accountFailure', { account: f.account, error: message(f.error) })}
          </p>
        ))}
      </AlertDescription>
    </Alert>
  )
}

/**
 * An event, in plain text: its time or "All day", title, location, calendar
 * and account. A timed event that started before the day or ends on another
 * one shows the date beside that time.
 */
function EventRow({ event, day, zone }: { event: CalendarEventItem; day: string; zone: string }) {
  const { t, i18n } = useTranslation()
  const at = (instant: string, dated: boolean) => {
    const time = formatTime(instant, zone, i18n.language)
    return dated
      ? t('calendar.agenda.dateTime', { date: formatShortDay(instant.slice(0, 10), i18n.language), time })
      : time
  }
  const dated = datedEnds(event, day)
  const when = event.allDay
    ? t('calendar.agenda.allDay')
    : t('calendar.agenda.time', { start: at(event.start, dated.start), end: at(event.end, dated.end) })
  const source =
    event.calendar === ''
      ? event.account
      : t('calendar.agenda.source', { calendar: event.calendar, account: event.account })
  return (
    <li className="flex gap-3 px-4 py-2">
      <span className="w-28 flex-none text-[12px] text-muted-foreground tabular-nums">{when}</span>
      <div className="min-w-0 flex-1">
        <p className="font-medium break-words">{event.title === '' ? t('calendar.agenda.untitled') : event.title}</p>
        {event.location !== '' && <p className="text-[12px] break-words text-muted-foreground">{event.location}</p>}
        <p className="text-[12px] text-muted-foreground">{source}</p>
      </div>
    </li>
  )
}

/** The events grouped by day, each day headed by its date. */
function Days({ page }: { page: CalendarAgendaPage }) {
  const { t, i18n } = useTranslation()
  const today = page.now.slice(0, 10)
  return (
    <>
      {groupByDay(page).map((day) => {
        const date = formatDay(day.date, i18n.language)
        const offset = daysBetween(today, day.date)
        const heading =
          offset === 0
            ? t('calendar.agenda.today', { date })
            : offset === 1
              ? t('calendar.agenda.tomorrow', { date })
              : date
        const id = `agenda-day-${day.date}`
        return (
          <section key={day.date} aria-labelledby={id}>
            <h3 id={id} className="border-b bg-muted/40 px-4 py-1.5 text-[12px] font-semibold first-letter:uppercase">
              {heading}
            </h3>
            <ul className="flex flex-col divide-y">
              {day.events.map((event) => (
                <EventRow key={event.ref} event={event} day={day.date} zone={page.zone} />
              ))}
            </ul>
          </section>
        )
      })}
    </>
  )
}

/**
 * The agenda panel (E29-7): the events of every enabled calendar source,
 * today to seven days later, grouped by day. Read-only and in plain text:
 * no detail view, no editing, nothing brought into a conversation.
 */
export function AgendaPanel({ onOpenSettings }: AgendaPanelProps = {}) {
  const { t } = useTranslation()
  const { page, failure, loading, refresh } = useAgenda()
  let content
  if (failure !== undefined) {
    content =
      toAppError(failure).code === 'calendar.no_account' ? (
        <NoSource {...(onOpenSettings === undefined ? {} : { onOpenSettings })} />
      ) : (
        <div className="p-4">
          <ErrorMessage error={failure} />
        </div>
      )
  } else if (page !== undefined) {
    const failures = page.errors ?? []
    const events = page.events ?? []
    content = (
      <>
        {failures.length > 0 && (
          <div className="p-4 pb-2">
            <Failures failures={failures} all={events.length === 0} />
          </div>
        )}
        {events.length > 0 ? (
          <Days page={page} />
        ) : (
          failures.length === 0 && <p className="p-4 text-muted-foreground">{t('calendar.agenda.empty')}</p>
        )}
        {page.truncated && <p className="p-4 text-[12px] text-muted-foreground">{t('calendar.agenda.truncated')}</p>}
      </>
    )
  }
  return (
    <div className="flex flex-col">
      <div className="flex justify-end px-4 pt-2">
        <Button variant="ghost" size="sm" onClick={refresh}>
          <RefreshCw aria-hidden className={loading ? 'animate-spin' : undefined} />
          {t('calendar.agenda.refresh')}
        </Button>
      </div>
      {content}
    </div>
  )
}
