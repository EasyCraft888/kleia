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
  /** An update of a whole series that moves its time: the series keeps its first date. */
  movesSeriesTime: boolean
}

/** The arguments the write was prepared with, and the current ones (possibly edited in the form). */
export interface EventArgs {
  prepared: Readonly<Record<string, unknown>>
  current: unknown
}

const ACTIONS = { 'calendar.create': 'create', 'calendar.update': 'update', 'calendar.delete': 'delete' } as const

function isAction(tool: string): tool is keyof typeof ACTIONS {
  return tool in ACTIONS
}

const DATE_ONLY = /^\d{4}-\d{2}-\d{2}$/

function record(value: unknown): Readonly<Record<string, unknown>> {
  return typeof value === 'object' && value !== null && !Array.isArray(value) ? (value as Record<string, unknown>) : {}
}

function text(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

/** A start as the user's locale writes it; a day for an all-day one; as given when it does not parse. */
function formatStart(raw: string, allDay: boolean, locale: string): string {
  const at = new Date(allDay && DATE_ONLY.test(raw) ? `${raw}T00:00:00Z` : raw)
  if (raw === '' || Number.isNaN(at.getTime())) {
    return raw
  }
  return new Intl.DateTimeFormat(
    locale,
    allDay ? { dateStyle: 'full', timeZone: 'UTC' } : { dateStyle: 'full', timeStyle: 'short' },
  ).format(at)
}

/**
 * The event a calendar write applies to, from the details Prepare set
 * (eventTitle, eventStart, eventAllDay, eventCalendar, eventRecurring,
 * apply), or undefined for another tool. A start that does not parse is
 * shown as given. For a creation, a title, start or calendar edited in the
 * form since Prepare is shown as edited, not as prepared.
 */
export function eventChangeOf(
  tool: string,
  details: Readonly<Record<string, string | undefined>> | null | undefined,
  locale: string,
  args?: EventArgs,
): EventChange | undefined {
  if (!isAction(tool)) {
    return undefined
  }
  const d = details ?? {}
  const prepared = args?.prepared ?? {}
  const current = args === undefined ? prepared : record(args.current)
  const action = ACTIONS[tool]
  let title = d['eventTitle'] ?? ''
  let start = formatStart(d['eventStart'] ?? '', d['eventAllDay'] === 'true', locale)
  let calendar = d['eventCalendar'] ?? ''
  if (action === 'create') {
    if (current['title'] !== prepared['title']) {
      title = text(current['title'])
    }
    if (current['start'] !== prepared['start']) {
      const raw = text(current['start'])
      start = formatStart(raw, DATE_ONLY.test(raw), locale)
    }
    if (current['calendar'] !== prepared['calendar']) {
      // An edited calendar is shown by its id: Prepare read only the one asked.
      calendar = text(current['calendar'])
    }
  }
  const recurring = d['eventRecurring'] === 'true'
  const scope = !recurring ? 'single' : d['apply'] === 'series' ? 'series' : 'occurrence'
  const patch = record(current['patch'])
  return {
    action,
    title,
    start,
    calendar,
    scope,
    movesSeriesTime: action === 'update' && scope === 'series' && patch['start'] !== undefined,
  }
}

/** The locale key of the plain sentence telling what the write does. */
export function eventSentenceKey(change: EventChange): string {
  if (change.action === 'create' || change.scope === 'single') {
    return `validation.calendar.${change.action}`
  }
  if (change.movesSeriesTime) {
    return 'validation.calendar.updateSeriesTime'
  }
  return `validation.calendar.${change.action}${change.scope === 'series' ? 'Series' : 'Occurrence'}`
}
