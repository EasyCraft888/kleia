import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { AgendaPanel } from './index'

// An event as the CalendarService binding returns it: the JSON of
// wails.CalendarEventItem.
interface EventItem {
  ref: string
  start: string
  end: string
  timeZone: string
  allDay: boolean
  title: string
  location: string
  calendar: string
  account: string
  availability: string
}

// Kleia's side: the Events method of the CalendarService binding.
const backend = vi.hoisted(() => {
  const state = {
    now: '',
    zone: '',
    events: [] as EventItem[],
    failures: [] as { account: string; error: { code: string; params: Record<string, string> } }[],
    noSource: false,
    asked: [] as [string, string][],
  }
  return {
    state,
    service: {
      Accounts: () => Promise.resolve([]),
      Events: (from: string, to: string) => {
        state.asked.push([from, to])
        if (state.noSource) {
          const cause = { code: 'calendar.no_account' }
          return Promise.reject(new Error(cause.code, { cause }))
        }
        const day = state.now.slice(0, 10)
        return Promise.resolve({
          from: `${day}T00:00:00+01:00`,
          to: '2026-12-04T00:00:00+01:00',
          now: state.now,
          zone: state.zone,
          events: state.events,
          errors: state.failures,
          truncated: false,
        })
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/calendarservice', () => backend.service)

const feature = await loadFeature('./agenda.feature')

/** Text with every run of spaces (the narrow ones Intl writes included) as one space. */
function plain(text: string | null | undefined): string {
  return (text ?? '').replace(/\s+/g, ' ').trim()
}

function cell(row: Record<string, string>, column: string): string {
  const value = row[column]
  if (value === undefined) {
    throw new Error(`the table has no column ${column}`)
  }
  return value
}

function hold(_ctx: unknown, rows: Record<string, string>[]) {
  backend.state.events = rows.map((r, i) => {
    const start = cell(r, 'start')
    return {
      ref: `${cell(r, 'account')}.0000000000000000:e${String(i)}`,
      start,
      end: cell(r, 'end'),
      timeZone: backend.state.zone,
      allDay: start.length === 10,
      title: cell(r, 'title'),
      location: cell(r, 'location'),
      calendar: cell(r, 'calendar'),
      account: cell(r, 'account'),
      availability: 'busy',
    }
  })
}

let opened = 0

function openPanel(_ctx: unknown, locale: string) {
  if (!isLocale(locale)) {
    throw new Error(`no locale ${locale}`)
  }
  renderInLocale(
    <AgendaPanel
      onOpenSettings={() => {
        opened++
      }}
    />,
    locale,
  )
}

/** The rows of the agenda as the user reads them, under their day. */
async function rows(): Promise<Record<string, string>[]> {
  const sections = await screen.findAllByRole('region')
  return sections.flatMap((section) => {
    const day = plain(within(section).getByRole('heading').textContent)
    return within(section)
      .getAllByRole('listitem')
      .map((li) => {
        const lines = [...li.querySelectorAll('p')].map((p) => plain(p.textContent))
        return {
          day,
          when: plain(li.querySelector('span')?.textContent),
          title: lines[0] ?? '',
          location: lines.length > 2 ? (lines[1] ?? '') : '',
          source: lines[lines.length - 1] ?? '',
        }
      })
  })
}

describeFeature(feature, ({ Background, BeforeEachScenario, Scenario }) => {
  BeforeEachScenario(() => {
    backend.state.events = []
    backend.state.failures = []
    backend.state.noSource = false
    backend.state.asked = []
    opened = 0
  })

  Background(({ Given }) => {
    Given('it is {string} in the zone {string}', (_ctx, now: string, zone: string) => {
      backend.state.now = now
      backend.state.zone = zone
    })
  })

  const shows = async (_ctx: unknown, table: Record<string, string>[]) => {
    await waitFor(async () => {
      expect(await rows()).toEqual(
        table.map((r) => ({
          day: plain(cell(r, 'day')),
          when: plain(cell(r, 'when')),
          title: cell(r, 'title'),
          location: cell(r, 'location'),
          source: cell(r, 'source'),
        })),
      )
    })
    // The window is the backend's: the panel never sends its own clock.
    expect(backend.state.asked).toEqual([['', '']])
  }

  Scenario('the agenda groups the events of two sources by day', ({ Given, When, Then }) => {
    Given('the calendar sources hold:', hold)
    When('the user opens the calendar panel in {string}', openPanel)
    Then('the agenda shows, in order:', shows)
  })

  Scenario('an all-day event shows on each day it covers within the week', ({ Given, When, Then }) => {
    Given('the calendar sources hold:', hold)
    When('the user opens the calendar panel in {string}', openPanel)
    Then('the agenda shows, in order:', shows)
  })

  Scenario('a timed event over two days shows the date of its other end', ({ Given, When, Then }) => {
    Given('the calendar sources hold:', hold)
    When('the user opens the calendar panel in {string}', openPanel)
    Then('the agenda shows, in order:', shows)
  })

  Scenario('a failing source shows its own message while the others still show', ({ Given, And, When, Then }) => {
    Given('the calendar sources hold:', hold)
    And('the source {string} fails with the code {string}', (_ctx, account: string, code: string) => {
      backend.state.failures.push({ account, error: { code, params: { account } } })
    })
    When('the user opens the calendar panel in {string}', openPanel)
    Then('the alert says {string}', async (_ctx, text: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(text)
    })
    And('the alert says {string}', async (_ctx, text: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(text)
    })
    And('the agenda shows the event {string}', async (_ctx, title: string) => {
      expect(await screen.findByText(title)).toBeVisible()
    })
  })

  Scenario('without a calendar source, the panel points to Settings › Calendar', ({ Given, When, Then }) => {
    Given('no calendar source is turned on', () => {
      backend.state.noSource = true
    })
    When('the user opens the calendar panel in {string}', openPanel)
    Then('the panel says {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
    When('the user clicks {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('Settings › Calendar is opened', () => {
      expect(opened).toBe(1)
    })
  })

  Scenario('an empty week says so', ({ Given, When, Then }) => {
    Given('the calendar sources hold no event', () => {
      backend.state.events = []
    })
    When('the user opens the calendar panel in {string}', openPanel)
    Then('the panel says {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
  })

  Scenario('the agenda in French', ({ Given, When, Then }) => {
    Given('the calendar sources hold:', hold)
    When('the user opens the calendar panel in {string}', openPanel)
    Then('the agenda shows, in order:', shows)
  })
})
