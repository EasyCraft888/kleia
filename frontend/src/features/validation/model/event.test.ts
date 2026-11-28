import { describe, expect, it } from 'vitest'
import { eventChangeOf, eventSentenceKey } from './event'

const created = {
  eventTitle: 'Lunch',
  eventStart: '2026-12-01T12:00:00+01:00',
  eventAllDay: 'false',
  eventCalendar: 'Work',
}
const prepared = {
  account: 'work',
  calendar: 'work:main',
  title: 'Lunch',
  start: '2026-12-01T12:00:00+01:00',
  end: '2026-12-01T13:00:00+01:00',
}

describe('eventChangeOf', () => {
  it('shows a creation as prepared while the form is untouched', () => {
    const change = eventChangeOf('calendar.create', created, 'en', { prepared, current: prepared })
    expect(change).toMatchObject({ title: 'Lunch', calendar: 'Work' })
    expect(change?.start).toContain('December 1, 2026')
  })

  it('shows the title, start and calendar of a creation as edited in the form', () => {
    const current = { ...prepared, title: 'Team lunch', start: '2026-12-03', end: '2026-12-04', calendar: 'work:team' }
    const change = eventChangeOf('calendar.create', created, 'en', { prepared, current })
    expect(change).toMatchObject({ title: 'Team lunch', start: 'Thursday, December 3, 2026', calendar: 'work:team' })
  })

  it('shows the default calendar once the calendar is removed from the form', () => {
    const current: Record<string, unknown> = { ...prepared }
    delete current['calendar']
    expect(eventChangeOf('calendar.create', created, 'en', { prepared, current })?.calendar).toBe('')
  })

  it('keeps the prepared event of an update, whatever the form holds', () => {
    const details = {
      eventTitle: 'Sync',
      eventStart: 'soon',
      eventCalendar: 'Work',
      eventRecurring: 'true',
      apply: 'series',
    }
    const args = { id: 'work:s', apply: 'series', patch: { title: 'Sync 2' } }
    const change = eventChangeOf('calendar.update', details, 'en', { prepared: args, current: { ...args, title: 'x' } })
    expect(change).toMatchObject({ title: 'Sync', start: 'soon', movesSeriesTime: false })
    expect(change && eventSentenceKey(change)).toBe('validation.calendar.updateSeries')
  })

  it('says a series moved in time keeps its first date', () => {
    const details = { eventTitle: 'Sync', eventRecurring: 'true', apply: 'series' }
    const args = {
      id: 'work:s',
      apply: 'series',
      patch: { start: '2026-11-30T09:00:00+01:00', end: '2026-11-30T09:30:00+01:00' },
    }
    const change = eventChangeOf('calendar.update', details, 'en', { prepared: args, current: args })
    expect(change?.movesSeriesTime).toBe(true)
    expect(change && eventSentenceKey(change)).toBe('validation.calendar.updateSeriesTime')
  })

  it('ignores another tool', () => {
    expect(eventChangeOf('files.delete', {}, 'en')).toBeUndefined()
  })
})
