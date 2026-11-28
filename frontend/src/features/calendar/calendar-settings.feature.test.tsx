import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { CalendarSettings } from './index'

// An account as the CalendarService binding returns it: the JSON of
// wails.CalendarAccountView.
interface CalendarAccountView {
  mailAccount: string
  address: string
  kind: string
  on: boolean
}

// Kleia's side: the CalendarService binding (Accounts, TurnOn, TurnOff).
const backend = vi.hoisted(() => {
  const state = {
    accounts: [] as CalendarAccountView[],
    failures: new Map<string, string>(),
    calls: [] as string[],
  }
  const set = (id: string, on: boolean) => {
    state.accounts = state.accounts.map((a) => (a.mailAccount === id ? { ...a, on } : a))
  }
  return {
    state,
    service: {
      Accounts: () => Promise.resolve(state.accounts.map((a) => ({ ...a }))),
      TurnOn: (id: string) => {
        state.calls.push(`on ${id}`)
        const code = state.failures.get(id)
        if (code !== undefined) {
          return Promise.reject(new Error(code, { cause: { code, params: { account: id } } }))
        }
        set(id, true)
        return Promise.resolve()
      },
      TurnOff: (id: string) => {
        state.calls.push(`off ${id}`)
        set(id, false)
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/calendarservice', () => backend.service)

const feature = await loadFeature('./calendar-settings.feature')

function cell(row: Record<string, string>, column: string): string {
  const value = row[column]
  if (value === undefined) {
    throw new Error(`the table has no column ${column}`)
  }
  return value
}

function has(_ctx: unknown, rows: Record<string, string>[]) {
  backend.state.accounts = rows.map((r) => ({
    mailAccount: cell(r, 'account'),
    address: cell(r, 'address'),
    kind: cell(r, 'kind'),
    on: cell(r, 'on') === 'on',
  }))
}

function open() {
  renderInLocale(<CalendarSettings />, 'en')
}

async function toggle(name: string): Promise<HTMLElement> {
  return screen.findByRole('switch', { name })
}

describeFeature(feature, ({ BeforeEachScenario, Scenario }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    backend.state.accounts = []
    backend.state.failures.clear()
    backend.state.calls = []
    user = userEvent.setup()
  })

  const isState = async (_ctx: unknown, name: string, state: string) => {
    await waitFor(async () => {
      expect(await toggle(name)).toHaveAttribute('aria-checked', state === 'on' ? 'true' : 'false')
    })
  }
  const click = async (_ctx: unknown, name: string) => {
    await user.click(await toggle(name))
  }

  Scenario('the connected accounts are listed, their calendar off by default', ({ Given, When, Then, And }) => {
    Given('Kleia has the connected accounts', has)
    When('the user opens Settings › Calendar', open)
    Then('the switch {string} is off', async (ctx, name: string) => isState(ctx, name, 'off'))
    And('the switch {string} is off', async (ctx, name: string) => isState(ctx, name, 'off'))
    And('the row {string} says {string}', async (_ctx, name: string, text: string) => {
      const row = (await toggle(name)).closest('li')
      expect(row).not.toBeNull()
      expect(within(row as HTMLElement).getByText(text)).toBeVisible()
    })
  })

  Scenario('turning a calendar on asks Kleia to sign it in, then shows it on', ({ Given, When, Then, And }) => {
    Given('Kleia has the connected accounts', has)
    And('the user opened Settings › Calendar', open)
    When('the user turns on the switch {string}', click)
    Then('Kleia was asked to turn on the calendar of {string}', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(backend.state.calls).toEqual([`on ${id}`])
      })
    })
    And('the switch {string} is on', async (ctx, name: string) => isState(ctx, name, 'on'))
  })

  Scenario('turning a calendar off asks Kleia to delete it, then shows it off', ({ Given, When, Then, And }) => {
    Given('Kleia has the connected accounts', has)
    And('the user opened Settings › Calendar', open)
    When('the user turns off the switch {string}', click)
    Then('Kleia was asked to turn off the calendar of {string}', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(backend.state.calls).toEqual([`off ${id}`])
      })
    })
    And('the switch {string} is off', async (ctx, name: string) => isState(ctx, name, 'off'))
  })

  Scenario(
    'a calendar sign-in refused shows its own message and the switch stays off',
    ({ Given, When, Then, And }) => {
      Given('Kleia has the connected accounts', has)
      And('turning on the calendar of {string} fails with the code {string}', (_ctx, id: string, code: string) => {
        backend.state.failures.set(id, code)
      })
      And('the user opened Settings › Calendar', open)
      When('the user turns on the switch {string}', click)
      Then('the error {string} is shown', async (_ctx, message: string) => {
        expect(await screen.findByRole('alert')).toHaveTextContent(message)
      })
      And('the switch {string} is off', async (ctx, name: string) => isState(ctx, name, 'off'))
    },
  )

  Scenario('without a connected account, the section says so', ({ Given, When, Then }) => {
    Given('Kleia has no connected Gmail or Outlook account', () => {
      backend.state.accounts = []
    })
    When('the user opens Settings › Calendar', open)
    Then('the section shows {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
  })
})
