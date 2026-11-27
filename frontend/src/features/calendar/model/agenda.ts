import type { CalendarAgendaPage, CalendarEventItem } from '../api/calendar'

/** The events of one day of the agenda, in the user's zone. */
export interface AgendaDay {
  /** YYYY-MM-DD in the user's zone. */
  date: string
  events: CalendarEventItem[]
}

/**
 * The day an event shows under: the date of its start in the user's zone
 * (a timed start is RFC 3339 in that zone, an all-day one a date), or the
 * first day of the window for an event that started before it.
 */
function dayOf(event: CalendarEventItem, first: string): string {
  const date = event.start.slice(0, 10)
  return date < first ? first : date
}

/** The events of the page grouped by day, the days in order, each day's events as the backend sorted them. */
export function groupByDay(page: CalendarAgendaPage): AgendaDay[] {
  const first = page.from.slice(0, 10)
  const days: AgendaDay[] = []
  for (const event of page.events ?? []) {
    const date = dayOf(event, first)
    let day = days.find((d) => d.date === date)
    if (day === undefined) {
      day = { date, events: [] }
      days.push(day)
    }
    day.events.push(event)
  }
  return days.sort((a, b) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0))
}

/** The number of days from a to b, both YYYY-MM-DD. */
export function daysBetween(a: string, b: string): number {
  return Math.round((Date.parse(`${b}T00:00:00Z`) - Date.parse(`${a}T00:00:00Z`)) / 86_400_000)
}

/** A day as the locale writes it in full ("Saturday, November 28"). */
export function formatDay(date: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(
    new Date(`${date}T00:00:00Z`),
  )
}

/** A time of day in the user's zone, as the locale writes it ("3:00 PM", "15:00"). */
export function formatTime(instant: string, zone: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { hour: 'numeric', minute: '2-digit', timeZone: zone }).format(new Date(instant))
}
