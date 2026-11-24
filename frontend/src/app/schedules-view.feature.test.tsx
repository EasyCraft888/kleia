import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { afterAll, beforeAll, expect, vi } from 'vitest'
import { App } from './App'

// The schedules behind the SchedulesService binding, the notification
// centre behind its binding, and the Wails events (notifications:opened,
// schedules:changed). The fake holds no state machine: List returns what
// the background scripted.
const backend = vi.hoisted(() => {
  interface Entry {
    id: string
    source: string
    code: string
    params?: Record<string, string>
    conversation?: string
    view?: string
    at: string
    read: boolean
  }
  const state = {
    schedules: [] as Record<string, unknown>[],
    entries: [] as Entry[],
  }
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>()
  return {
    state,
    listeners,
    emit(name: string, data?: unknown) {
      listeners.get(name)?.forEach((l) => {
        l({ data })
      })
    },
    reset() {
      state.schedules = []
      state.entries = []
      listeners.clear()
    },
    conversations: {
      List: () => Promise.resolve([]),
      Search: () => Promise.resolve([]),
    },
    notifications: {
      List: () => Promise.resolve(state.entries.map((e) => ({ ...e }))),
      MarkRead: () => Promise.resolve(),
      MarkAllRead: () => Promise.resolve(),
      ShowNative: () => Promise.resolve(),
    },
    schedules: {
      List: () => Promise.resolve(state.schedules.map((s) => ({ ...s }))),
      CreateReminderAt: () => Promise.resolve(),
      CreateReminderCron: () => Promise.resolve(),
      Cancel: () => Promise.resolve(),
      Dismiss: () => Promise.resolve(),
      Run: () => Promise.resolve(),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice', () => backend.conversations)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/notificationcenter', () => backend.notifications)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/schedulesservice', () => backend.schedules)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      const set = backend.listeners.get(name) ?? new Set()
      set.add(listener)
      backend.listeners.set(name, set)
      return () => set.delete(listener)
    },
  },
}))

const feature = await loadFeature('./schedules-view.feature')

/** A local wall time (YYYY-MM-DDTHH:MM) in RFC 3339 with the local offset, as Go formats it. */
function localRfc3339(wall: string): string {
  const [day = '', time = ''] = wall.split('T')
  const [y = 0, m = 1, d = 1] = day.split('-').map(Number)
  const [h = 0, min = 0] = time.split(':').map(Number)
  const offset = -new Date(y, m - 1, d, h, min).getTimezoneOffset()
  if (offset === 0) {
    return `${wall}:00Z`
  }
  const abs = Math.abs(offset)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${wall}:00${offset > 0 ? '+' : '-'}${pad(Math.floor(abs / 60))}:${pad(abs % 60)}`
}

function cell(row: Record<string, string>, column: string): string {
  const value = row[column]
  if (value === undefined) {
    throw new Error(`the table has no column ${column}`)
  }
  return value
}

// A reminder notification names its schedule, never its text (D12).
const reminder = (schedule: string) => ({
  id: `n-${schedule}`,
  source: 'schedules',
  code: 'schedule.due',
  params: { schedule },
  view: 'schedules',
  at: new Date().toISOString(),
  read: false,
})
const missed = () => ({
  id: 'n-missed',
  source: 'schedules',
  code: 'schedule.missed',
  view: 'schedules',
  at: new Date().toISOString(),
  read: false,
})

const panel = (name = 'Schedules') => screen.findByRole('complementary', { name })
const lines = async () => within(await within(await panel()).findByRole('list', { name: 'Schedules' })).findAllByRole('listitem')

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  // Each step is a test and mock calls are cleared between tests: the
  // scrolls are recorded here.
  let scrolled: { target: Element; options: unknown }[] = []
  // Today is Monday November 23, 2026, 09:00: only the date is fixed, the
  // timers run.
  beforeAll(() => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date(2026, 10, 23, 9, 0) })
  })
  afterAll(() => {
    vi.useRealTimers()
  })
  // The background runs before the scenario's own hook: it resets the
  // backend, the hook the user and the scroll spy.
  BeforeEachScenario(() => {
    user = userEvent.setup()
    scrolled = []
    vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(function (this: Element, options?: unknown) {
      scrolled.push({ target: this, options })
    })
  })
  AfterEachScenario(() => {
    vi.restoreAllMocks()
  })

  const start = async () => {
    render(<App />)
    await screen.findByRole('navigation', { name: 'Sidebar' })
  }
  const clickNative = async (entry: object) => {
    await start()
    await waitFor(() => {
      expect(backend.listeners.get('notifications:opened')?.size ?? 0).toBeGreaterThan(0)
    })
    act(() => {
      backend.emit('notifications:opened', entry)
    })
  }
  const clickNativeReminder = (_ctx: unknown, id: string) => clickNative(reminder(id))
  const listsBoth = async (_ctx: unknown, name: string, a: string, b: string) => {
    await panel(name)
    await waitFor(async () => {
      expect((await lines()).map((li) => li.getAttribute('aria-label')).sort()).toEqual([a, b].sort())
    })
  }
  const noneCurrent = async () => {
    await waitFor(async () => {
      expect((await lines()).filter((li) => li.getAttribute('aria-current') === 'true')).toEqual([])
    })
  }
  const markedCurrent = async (_ctx: unknown, text: string) => {
    const item = within(await panel()).getByRole('listitem', { name: text })
    await waitFor(() => {
      expect(item).toHaveAttribute('aria-current', 'true')
      expect(item).toHaveFocus()
    })
    const others = (await lines()).filter((li) => li !== item)
    expect(others.filter((li) => li.getAttribute('aria-current') === 'true')).toEqual([])
    expect(scrolled).toContainEqual({ target: item, options: { block: 'nearest' } })
  }

  Background(({ Given, And }) => {
    Given('Kleia holds the schedules:', (_ctx, rows: Record<string, string>[]) => {
      backend.reset()
      backend.state.schedules = rows.map((r) => ({
        id: cell(r, 'id'),
        kind: 'reminder',
        text: cell(r, 'text'),
        nextDue: localRfc3339(cell(r, 'due')),
        phase: cell(r, 'phase'),
      }))
    })
    And('the notification centre holds the reminder of {string}', (_ctx, id: string) => {
      backend.state.entries = [reminder(id)]
    })
  })

  Scenario('the Schedules panel opens from the sidebar', ({ When, Then, And }) => {
    When('I open {string} in the sidebar', async (_ctx, name: string) => {
      await start()
      const nav = screen.getByRole('navigation', { name: 'Sidebar' })
      await user.click(within(nav).getByRole('button', { name: new RegExp(`^${name}`) }))
    })
    Then('the side panel {string} lists {string} and {string}', listsBoth)
    And('no line is marked current', noneCurrent)
  })

  Scenario('clicking the native notification of a reminder opens the panel on its line', ({ When, Then, And }) => {
    When('the native notification of the reminder of {string} is clicked', clickNativeReminder)
    Then('the side panel {string} lists {string} and {string}', listsBoth)
    And('the line {string} is marked current, focused and scrolled into view', markedCurrent)
  })

  Scenario('opening a reminder from the notification centre opens the panel on its line', ({ When, Then, And }) => {
    When(
      'I click {string} on the notification {string} in the notification centre',
      async (_ctx, action: string, title: string) => {
        await start()
        await user.click(screen.getByRole('button', { name: /^Notifications/ }))
        const centre = await screen.findByRole('dialog')
        const item = within(centre).getByText(title).closest('li') as HTMLElement
        await user.click(within(item).getByRole('button', { name: action }))
      },
    )
    Then('the side panel {string} lists {string} and {string}', listsBoth)
    And('the line {string} is marked current, focused and scrolled into view', markedCurrent)
  })

  Scenario('the mark goes away at the next key press in the panel', ({ Given, When, Then }) => {
    Given('the native notification of the reminder of {string} was clicked', async (_ctx, id: string) => {
      await clickNativeReminder(_ctx, id)
      await waitFor(async () => {
        expect((await lines()).some((li) => li.getAttribute('aria-current') === 'true')).toBe(true)
      })
    })
    When('I press a key in the side panel {string}', async (_ctx, name: string) => {
      await panel(name)
      await user.keyboard('{ArrowDown}')
    })
    Then('no line is marked current', noneCurrent)
  })

  Scenario('a reminder of a schedule that no longer exists opens the list', ({ When, Then, And }) => {
    When('the native notification of the reminder of {string} is clicked', clickNativeReminder)
    Then('the side panel {string} lists {string} and {string}', listsBoth)
    And('no line is marked current', noneCurrent)
  })

  Scenario('the notice of missed schedules opens the list', ({ When, Then, And }) => {
    When('the native notification of the missed schedules is clicked', () => clickNative(missed()))
    Then('the side panel {string} lists {string} and {string}', listsBoth)
    And('no line is marked current', noneCurrent)
  })
})
