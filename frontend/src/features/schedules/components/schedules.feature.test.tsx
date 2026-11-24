import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import type { ComponentType } from 'react'
import { afterAll, beforeAll, expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import type { Locale } from '@/shared/i18n/language'

// A line as the SchedulesService binding returns it: the JSON of
// wails.ScheduleView (nextDue in RFC 3339, local time with its offset).
interface ScheduleView {
  id: string
  kind: string
  text: string
  cron?: string
  nextDue: string
  phase: string
  conversation?: string
}

// Kleia's side: the SchedulesService binding and the schedules:changed
// event. No state machine: List returns what a step scripted, an action
// records its call, swaps in the list a step scripted for after it, and
// signals the change as the backend does.
const backend = vi.hoisted(() => {
  const state = {
    rows: [] as ScheduleView[],
    after: undefined as ScheduleView[] | undefined,
    failures: new Map<string, string>(),
    calls: [] as string[],
    listed: 0,
  }
  const listeners = new Set<() => void>()
  const changed = () => {
    listeners.forEach((l) => {
      l()
    })
  }
  const act = (call: string, failure: string) => {
    state.calls.push(call)
    const code = state.failures.get(failure)
    if (code !== undefined) {
      return Promise.reject(new Error(code, { cause: { code, params: {} } }))
    }
    if (state.after !== undefined) {
      state.rows = state.after
      state.after = undefined
    }
    queueMicrotask(changed)
    return Promise.resolve()
  }
  return {
    state,
    listeners,
    reset() {
      state.rows = []
      state.after = undefined
      state.failures.clear()
      state.calls.length = 0
      state.listed = 0
      listeners.clear()
    },
    service: {
      List: () => {
        state.listed++
        return Promise.resolve(state.rows.map((r) => ({ ...r })))
      },
      CreateReminderAt: (text: string, at: string) => act(`at ${text} | ${at}`, 'at'),
      CreateReminderCron: (text: string, cron: string) => act(`cron ${text} | ${cron}`, 'cron'),
      Cancel: (id: string) => act(`cancel ${id}`, `cancel ${id}`),
      Dismiss: (id: string) => act(`dismiss ${id}`, `dismiss ${id}`),
      Run: (id: string) => act(`run ${id}`, `run ${id}`),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/schedulesservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: () => void) => {
      if (name !== 'schedules:changed') {
        return () => undefined
      }
      backend.listeners.add(listener)
      return () => backend.listeners.delete(listener)
    },
  },
}))

// The schedules feature is delivered by E22-2: until its panel exists,
// loading it fails inside the step that opens the panel, not when this
// file loads.
interface SchedulesPanelProps {
  request?: { id: string; seq: number }
  onOpenConversation: (id: string) => void
}
async function schedulesPanel(): Promise<ComponentType<SchedulesPanelProps>> {
  const path = './SchedulesPanel'
  try {
    const mod = (await import(/* @vite-ignore */ path)) as { SchedulesPanel: ComponentType<SchedulesPanelProps> }
    return mod.SchedulesPanel
  } catch (cause) {
    throw new Error('features/schedules/components/SchedulesPanel.tsx with export SchedulesPanel: not delivered (E22-2)', {
      cause,
    })
  }
}

const feature = await loadFeature('./schedules.feature')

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

const list = () => screen.findByRole('list', { name: 'Schedules' })
const line = async (text: string) => within(await list()).findByRole('listitem', { name: text })
// The actions of a line, by their visible names, in no particular order.
const actionsOf = (item: HTMLElement) =>
  [...within(item).queryAllByRole('button'), ...within(item).queryAllByRole('link')]
    .map((b) => b.textContent.trim())
    .filter((name) => name !== '')
    .sort()
const names = (list: string) => list.split(', ').sort()

describeFeature(feature, ({ Background, Scenario, ScenarioOutline, BeforeEachScenario }) => {
  let user: UserEvent
  let opened: string[] = []
  // Today is Monday November 23, 2026, 09:00: only the date is fixed, the
  // timers run.
  beforeAll(() => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date(2026, 10, 23, 9, 0) })
  })
  afterAll(() => {
    vi.useRealTimers()
  })
  // The background runs before the scenario's own hook: it resets the
  // backend, the hook only the user.
  BeforeEachScenario(() => {
    user = userEvent.setup()
    opened = []
  })

  const open = async (locale: Locale = 'en') => {
    const SchedulesPanel = await schedulesPanel()
    renderInLocale(
      <SchedulesPanel
        onOpenConversation={(id) => {
          opened.push(id)
        }}
      />,
      locale,
    )
    await waitFor(() => {
      expect(backend.state.listed).toBeGreaterThan(0)
    })
  }
  const openEn = () => open('en')
  const clickOn = async (_ctx: unknown, name: string, text: string) => {
    const item = await line(text)
    const target = within(item).queryByRole('button', { name }) ?? within(item).getByRole('link', { name })
    await user.click(target)
  }
  const called = async (call: string) => {
    await waitFor(() => {
      expect(backend.state.calls).toContain(call)
    })
  }
  // jsdom does no layout: fields are focused as a click would, then typed
  // into. A native datetime-local is set as the browser sets it.
  const typeIn = async (field: HTMLElement, text: string) => {
    field.focus()
    await user.keyboard(text.replace(/[{[]/g, '$&$&'))
  }
  const textField = () => screen.getByRole('textbox', { name: 'Reminder' })
  const add = () => user.click(screen.getByRole('button', { name: 'Add the reminder' }))
  const stateShown = async (_ctx: unknown, text: string, state: string) => {
    const item = await line(text)
    await waitFor(() => {
      expect(within(item).getByText(state)).toBeVisible()
    })
  }
  const scriptAfter = (rows: ScheduleView[]) => {
    backend.state.after = rows
  }

  Background(({ Given }) => {
    Given('Kleia holds the schedules:', (_ctx, rows: Record<string, string>[]) => {
      backend.reset()
      backend.state.rows = rows.map((r) => ({
        id: cell(r, 'id'),
        kind: cell(r, 'kind'),
        text: cell(r, 'text'),
        nextDue: localRfc3339(cell(r, 'due')),
        phase: cell(r, 'phase'),
        ...(cell(r, 'cron') === '' ? {} : { cron: cell(r, 'cron') }),
        ...(cell(r, 'conversation') === '' ? {} : { conversation: cell(r, 'conversation') }),
      }))
    })
  })

  Scenario('each line shows its state and only the actions its state allows', ({ When, Then, And }) => {
    When('the user opens the schedules panel', openEn)
    Then('the panel lists, in this order:', async (_ctx, rows: Record<string, string>[]) => {
      const items = within(await list()).getAllByRole('listitem')
      expect(items.map((li) => li.getAttribute('aria-label'))).toEqual(rows.map((r) => cell(r, 'text')))
      for (const [i, item] of items.entries()) {
        const r = rows[i] ?? {}
        const state = cell(r, 'state')
        for (const label of ['Missed', 'Delivered']) {
          if (label === state) {
            expect(within(item).getByText(label)).toBeVisible()
          } else {
            expect(within(item).queryByText(label)).toBeNull()
          }
        }
        expect(actionsOf(item)).toEqual(names(cell(r, 'actions')))
      }
    })
    And(
      '{string} shows its due time {string} at {string}',
      async (_ctx, text: string, date: string, time: string) => {
        const item = within(await line(text))
        expect(item.getByText(date, { exact: false })).toBeVisible()
        expect(item.getByText(time, { exact: false })).toBeVisible()
      },
    )
    And(
      '{string} shows the cron {string} and its next time {string} at {string}',
      async (_ctx, text: string, cron: string, date: string, time: string) => {
        const item = await line(text)
        const expr = within(item).getByText(cron)
        expect(expr).toBeVisible()
        expect(expr.closest('code')).not.toBeNull()
        const next = within(item).getByText(/^next: /)
        expect(next).toHaveTextContent(date)
        expect(next).toHaveTextContent(time)
      },
    )
    And('only {string} carries the badge {string}', async (_ctx, text: string, badge: string) => {
      const items = within(await list()).getAllByRole('listitem')
      const carrying = items.filter((li) => within(li).queryByText(badge) !== null).map((li) => li.getAttribute('aria-label'))
      expect(carrying).toEqual([text])
    })
  })

  Scenario('an agent line leads to its conversation', ({ Given, When, Then }) => {
    Given('the user opened the schedules panel', openEn)
    When('the user clicks {string} on {string}', clickOn)
    Then('the conversation {string} is opened', (_ctx, id: string) => {
      expect(opened).toEqual([id])
    })
  })

  Scenario('without any schedule, the panel says so', ({ Given, When, Then }) => {
    Given('Kleia holds no schedule', () => {
      backend.state.rows = []
    })
    When('the user opens the schedules panel', openEn)
    Then('the panel shows {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
      expect(screen.queryByRole('listitem')).toBeNull()
    })
  })

  Scenario('a reminder created once sends the local time as typed', ({ Given, When, Then }) => {
    Given('the user opened the schedules panel', openEn)
    When('the user adds the reminder {string} once at {string}', async (_ctx, text: string, at: string) => {
      await typeIn(textField(), text)
      await user.click(screen.getByRole('radio', { name: 'Once' }))
      fireEvent.change(screen.getByLabelText('Date and time'), { target: { value: at } })
      await add()
    })
    Then('Kleia was asked to create the reminder {string} at {string}', (_ctx, text: string, at: string) =>
      called(`at ${text} | ${at}`),
    )
  })

  Scenario('a repeating reminder sends the cron expression as typed', ({ Given, When, Then }) => {
    Given('the user opened the schedules panel', openEn)
    When('the user adds the reminder {string} repeating on {string}', async (_ctx, text: string, cron: string) => {
      await typeIn(textField(), text)
      await user.click(screen.getByRole('radio', { name: 'Repeat' }))
      await typeIn(screen.getByRole('textbox', { name: 'Cron expression' }), cron)
      await add()
    })
    Then('Kleia was asked to create the reminder {string} with the cron {string}', (_ctx, text: string, cron: string) =>
      called(`cron ${text} | ${cron}`),
    )
  })

  Scenario('an invalid cron expression is refused with its translated message', ({ Given, And, When, Then }) => {
    Given('creating a repeating reminder fails with the code {string}', (_ctx, code: string) => {
      backend.state.failures.set('cron', code)
    })
    And('the user opened the schedules panel', openEn)
    When('the user adds the reminder {string} repeating on {string}', async (_ctx, text: string, cron: string) => {
      await typeIn(textField(), text)
      await user.click(screen.getByRole('radio', { name: 'Repeat' }))
      await typeIn(screen.getByRole('textbox', { name: 'Cron expression' }), cron)
      await add()
    })
    Then('the form shows the error {string}', async (_ctx, message: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(message)
    })
  })

  Scenario(
    'running a missed reminder shows it delivered once Kleia signals the change',
    ({ Given, And, When, Then }) => {
      Given('the user opened the schedules panel', openEn)
      And('after the next action Kleia lists {string} as delivered', (_ctx, text: string) => {
        scriptAfter(backend.state.rows.map((r) => (r.text === text ? { ...r, phase: 'fired' } : r)))
      })
      When('the user clicks {string} on {string}', clickOn)
      Then('Kleia was asked to run {string}', (_ctx, id: string) => called(`run ${id}`))
      And('{string} shows the state {string}', stateShown)
    },
  )

  ScenarioOutline(
    'cancelling or dismissing a line removes it once Kleia signals the change',
    ({ Given, And, When, Then }, variables) => {
      const text = String(variables['text'])
      Given('the user opened the schedules panel', openEn)
      And('after the next action Kleia no longer lists "<text>"', () => {
        scriptAfter(backend.state.rows.filter((r) => r.text !== text))
      })
      When('the user clicks "<action>" on "<text>"', async () => {
        await clickOn(undefined, String(variables['action']), text)
      })
      Then('Kleia was asked to <verb> "<id>"', () => called(`${String(variables['verb'])} ${String(variables['id'])}`))
      And('"<text>" is no longer listed', async () => {
        const shown = await list()
        await waitFor(() => {
          expect(within(shown).queryByRole('listitem', { name: text })).toBeNull()
        })
        expect(within(shown).getAllByRole('listitem').length).toBeGreaterThan(0)
      })
    },
  )

  Scenario('a refused action is reported, then the list is read again', ({ Given, And, When, Then }) => {
    Given('running {string} fails with the code {string}', (_ctx, id: string, code: string) => {
      backend.state.failures.set(`run ${id}`, code)
    })
    And('the user opened the schedules panel', openEn)
    When('the user clicks {string} on {string}', async (_ctx, name: string, text: string) => {
      await line(text)
      backend.state.listed = 0
      await clickOn(_ctx, name, text)
    })
    Then('the panel shows an error', async () => {
      expect(await screen.findByRole('alert')).not.toBeEmptyDOMElement()
    })
    And('the list was read again from Kleia', async () => {
      await waitFor(() => {
        expect(backend.state.listed).toBeGreaterThanOrEqual(1)
      })
    })
  })

  Scenario('the panel is translated', ({ When, Then }) => {
    When('the user opens the schedules panel in {string}', async (_ctx, locale: string) => {
      await open(locale as Locale)
    })
    Then(
      '{string} shows the state {string} with the actions {string}',
      async (_ctx, text: string, state: string, actions: string) => {
        const item = await screen.findByRole('listitem', { name: text })
        expect(within(item).getByText(state)).toBeVisible()
        expect(actionsOf(item)).toEqual(names(actions))
      },
    )
  })
})
