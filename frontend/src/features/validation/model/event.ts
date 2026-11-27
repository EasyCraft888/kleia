/** What a calendar write applies to, from the approval details (E29-5, ADR 0080). */
export interface EventChange {
  /** The tool's action: calendar.create, calendar.update or calendar.delete. */
  action: 'create' | 'update' | 'delete'
  title: string
  /** The start, as the user's locale writes it; a day for an all-day event. */
  start: string
  /** The calendar's name, empty for the account's default one. */
  calendar: string
  /** The whole series, one occurrence of a series, or a single event. */
  scope: 'series' | 'occurrence' | 'single'
}

const ACTIONS = { 'calendar.create': 'create', 'calendar.update': 'update', 'calendar.delete': 'delete' } as const

function isAction(tool: string): tool is keyof typeof ACTIONS {
  return tool in ACTIONS
}

/**
 * The event a calendar write applies to, from the details Prepare set
 * (eventTitle, eventStart, eventAllDay, eventCalendar, eventRecurring,
 * apply), or undefined for another tool. A start that does not parse is
 * shown as given.
 */
export function eventChangeOf(
  tool: string,
  details: Readonly<Record<string, string | undefined>> | null | undefined,
  locale: string,
): EventChange | undefined {
  if (!isAction(tool)) {
    return undefined
  }
  const d = details ?? {}
  const raw = d['eventStart'] ?? ''
  const allDay = d['eventAllDay'] === 'true'
  const at = new Date(raw)
  const start =
    raw === '' || Number.isNaN(at.getTime())
      ? raw
      : new Intl.DateTimeFormat(
          locale,
          allDay ? { dateStyle: 'full', timeZone: 'UTC' } : { dateStyle: 'full', timeStyle: 'short' },
        ).format(at)
  const recurring = d['eventRecurring'] === 'true'
  const scope = !recurring ? 'single' : d['apply'] === 'series' ? 'series' : 'occurrence'
  return {
    action: ACTIONS[tool],
    title: d['eventTitle'] ?? '',
    start,
    calendar: d['eventCalendar'] ?? '',
    scope,
  }
}

/** The locale key of the plain sentence telling what the write does. */
export function eventSentenceKey(change: EventChange): string {
  if (change.action === 'create' || change.scope === 'single') {
    return `validation.calendar.${change.action}`
  }
  return `validation.calendar.${change.action}${change.scope === 'series' ? 'Series' : 'Occurrence'}`
}
