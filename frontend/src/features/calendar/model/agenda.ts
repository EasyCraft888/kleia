import type { CalendarAgendaPage, CalendarEventItem } from '../api/calendar'

/** The events of one day of the agenda, in the user's zone. */
export interface AgendaDay {
  /** YYYY-MM-DD in the user's zone. */
  date: string
  events: CalendarEventItem[]
}

/** The day after a YYYY-MM-DD date. */
function nextDay(date: string): string {
  return new Date(Date.parse(`${date}T00:00:00Z`) + 86_400_000).toISOString().slice(0, 10)
}

/** The day before a YYYY-MM-DD date. */
function previousDay(date: string): string {
  return new Date(Date.parse(`${date}T00:00:00Z`) - 86_400_000).toISOString().slice(0, 10)
}

/**
 * The last day of a window whose end is an RFC 3339 instant in the user's
 * zone: the end is exclusive, so a window ending at midnight stops the day before.
 */
function lastDayOf(to: string): string {
  const date = to.slice(0, 10)
  return to.slice(11, 19) === '00:00:00' ? previousDay(date) : date
}

/**
 * The last day a timed event covers, in the user's zone: the date of its end,
 * or the day before when it ends at midnight (a 22:00–00:00 event stays on its day).
 */
function endDayOf(event: CalendarEventItem): string {
  const start = event.start.slice(0, 10)
  const end = event.end.slice(0, 10)
  if (end > start && event.end.slice(11, 19) === '00:00:00') {
    return previousDay(end)
  }
  return end < start ? start : end
}

/**
 * The days an event shows under, within the window [first, last]:
 * - an all-day event, every day it covers (its end date is exclusive), by its
 *   dates and never moved; none when its dates fall outside the window;
 * - a timed event, the day of its start in the user's zone (a timed start is
 *   RFC 3339 in that zone), or the first day of the window when it started before.
 */
function daysOf(event: CalendarEventItem, first: string, last: string): string[] {
  const start = event.start.slice(0, 10)
  if (!event.allDay) {
    return [start < first ? first : start]
  }
  const end = event.end.slice(0, 10)
  const days: string[] = []
  let day = start
  do {
    if (day >= first && day <= last) {
      days.push(day)
    }
    day = nextDay(day)
  } while (day < end && day <= last)
  return days
}

/** The events of the page grouped by day, the days in order, each day's events as the backend sorted them. */
export function groupByDay(page: CalendarAgendaPage): AgendaDay[] {
  const first = page.from.slice(0, 10)
  const last = lastDayOf(page.to)
  const days: AgendaDay[] = []
  for (const event of page.events ?? []) {
    for (const date of daysOf(event, first, last)) {
      let day = days.find((d) => d.date === date)
      if (day === undefined) {
        day = { date, events: [] }
        days.push(day)
      }
      day.events.push(event)
    }
  }
  return days.sort((a, b) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0))
}

/**
 * Which ends of a timed event shown under a day need their date beside the
 * time: the start when it is not that day (it started before the window),
 * the end when the event ends on another day.
 */
export function datedEnds(event: CalendarEventItem, day: string): { start: boolean; end: boolean } {
  return { start: event.start.slice(0, 10) !== day, end: endDayOf(event) !== day }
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

/** A day as the locale writes it in short ("Sat, Nov 28"). */
export function formatShortDay(date: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { weekday: 'short', day: 'numeric', month: 'short', timeZone: 'UTC' }).format(
    new Date(`${date}T00:00:00Z`),
  )
}

/**
 * The zone to format in: the backend's when this runtime knows it, else UTC,
 * so a zone name Intl does not support never breaks the panel.
 */
export function usableZone(zone: string): string {
  try {
    new Intl.DateTimeFormat('en', { timeZone: zone }).format(0)
    return zone
  } catch {
    return 'UTC'
  }
}

/** A time of day in the user's zone, as the locale writes it ("3:00 PM", "15:00"). */
export function formatTime(instant: string, zone: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { hour: 'numeric', minute: '2-digit', timeZone: usableZone(zone) }).format(
    new Date(instant),
  )
}
