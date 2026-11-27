import { describe, expect, it } from 'vitest'
import type { CalendarAgendaPage, CalendarEventItem } from '../api/calendar'
import { datedEnds, formatTime, groupByDay, usableZone } from './agenda'

function event(start: string, end: string, title = 'e'): CalendarEventItem {
  return {
    ref: title,
    start,
    end,
    timeZone: 'Europe/Paris',
    allDay: start.length === 10,
    title,
    location: '',
    calendar: '',
    account: 'a',
    availability: 'busy',
  }
}

function page(events: CalendarEventItem[]): CalendarAgendaPage {
  return {
    from: '2026-11-27T00:00:00+01:00',
    to: '2026-12-04T00:00:00+01:00',
    now: '2026-11-27T10:30:00+01:00',
    zone: 'Europe/Paris',
    events,
    errors: [],
    truncated: false,
  }
}

describe('groupByDay', () => {
  it('places an all-day event by its dates, never clamped to today', () => {
    expect(groupByDay(page([event('2026-11-20', '2026-11-21')]))).toEqual([])
    expect(groupByDay(page([event('2026-12-04', '2026-12-05')]))).toEqual([])
  })

  it('repeats a multi-day all-day event on each covered day of the window', () => {
    const days = groupByDay(page([event('2026-11-26', '2026-11-29'), event('2026-12-03', '2026-12-10')]))
    expect(days.map((d) => d.date)).toEqual(['2026-11-27', '2026-11-28', '2026-12-03'])
  })

  it('keeps an all-day event with no end on its start day', () => {
    expect(groupByDay(page([event('2026-11-28', '2026-11-28')])).map((d) => d.date)).toEqual(['2026-11-28'])
  })

  it('shows a timed event that started before the window on its first day', () => {
    const days = groupByDay(page([event('2026-11-26T20:00:00+01:00', '2026-11-27T09:00:00+01:00')]))
    expect(days.map((d) => d.date)).toEqual(['2026-11-27'])
  })

  it('ends the window on the day of a non-midnight end', () => {
    const p = { ...page([event('2026-12-04', '2026-12-05')]), to: '2026-12-04T12:00:00+01:00' }
    expect(groupByDay(p).map((d) => d.date)).toEqual(['2026-12-04'])
  })
})

describe('datedEnds', () => {
  it('dates the start of an event that began before the day and the end of one ending after it', () => {
    expect(datedEnds(event('2026-11-26T20:00:00+01:00', '2026-11-27T09:00:00+01:00'), '2026-11-27')).toEqual({
      start: true,
      end: false,
    })
    expect(datedEnds(event('2026-11-27T22:00:00+01:00', '2026-11-28T02:00:00+01:00'), '2026-11-27')).toEqual({
      start: false,
      end: true,
    })
  })

  it('keeps an event ending at midnight on its day', () => {
    expect(datedEnds(event('2026-11-27T22:00:00+01:00', '2026-11-28T00:00:00+01:00'), '2026-11-27')).toEqual({
      start: false,
      end: false,
    })
  })
})

describe('usableZone', () => {
  it('keeps a zone Intl supports', () => {
    expect(usableZone('Europe/Paris')).toBe('Europe/Paris')
  })

  it('falls back to UTC for a zone Intl does not support', () => {
    expect(usableZone('Not/AZone')).toBe('UTC')
    expect(formatTime('2026-11-27T14:00:00Z', 'Not/AZone', 'en').replace(/\s+/g, ' ')).toBe('2:00 PM')
  })
})
