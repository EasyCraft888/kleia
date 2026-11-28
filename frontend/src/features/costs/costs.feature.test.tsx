import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ComponentType } from 'react'
import { expect, vi } from 'vitest'
import { isLocale, type Locale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'

// The JSON of wails.CostSummary, as the CostService binding returns it.
interface ModelCost {
  provider: string
  model: string
  tokens: number
  cost: number
  unpriced: number
}
interface ConversationCost {
  id: string
  title: string
  deleted: boolean
  incognito?: boolean
  tokens: number
  cost: number
  unpriced: number
  models: ModelCost[]
}
interface CostSummary {
  month: string
  today: string
  currency: string
  tokens: number
  cost: number
  unpriced: number
  budget?: { state: string; limit: number; spent: number; unpriced: number }
  days: { day: string; cost: number; unpriced: number }[]
  providers: { provider: string; tokens: number; cost: number; unpriced: number }[]
  conversations: ConversationCost[]
}

const backend = vi.hoisted(() => {
  const state = {
    months: new Map<string, unknown>(),
    current: '',
    asked: [] as string[],
  }
  return {
    state,
    costs: {
      Summary: (month: string) => {
        state.asked.push(month)
        return Promise.resolve(state.months.get(month === '' ? state.current : month))
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/costservice', () => backend.costs)

// The costs feature is delivered by E7-11: until its index exists, loading
// it fails inside the step that opens the costs, not when this file loads.
interface CostsFeature {
  CostsPanel: ComponentType
}
async function costsFeature(): Promise<CostsFeature> {
  const index = './index'
  try {
    return (await import(/* @vite-ignore */ index)) as CostsFeature
  } catch (cause) {
    throw new Error('features/costs/index.ts with export CostsPanel: not delivered (E7-11)', { cause })
  }
}

const feature = await loadFeature('./costs.feature')

function locale(value: unknown): Locale {
  const text = String(value)
  if (!isLocale(text)) {
    throw new Error(`unknown locale ${text}`)
  }
  return text
}

function month(name: string): string {
  const d = new Date(`1 ${name} UTC`)
  return `${String(d.getUTCFullYear())}-${String(d.getUTCMonth() + 1).padStart(2, '0')}`
}

function days(m: string): CostSummary['days'] {
  const [year, mon] = m.split('-').map(Number) as [number, number]
  const count = new Date(Date.UTC(year, mon, 0)).getUTCDate()
  return Array.from({ length: count }, (_, i) => ({
    day: `${m}-${String(i + 1).padStart(2, '0')}`,
    cost: 0,
    unpriced: 0,
  }))
}

function summary(m: string, today: string): CostSummary {
  return {
    month: m,
    today,
    currency: 'EUR',
    tokens: 0,
    cost: 0,
    unpriced: 0,
    days: days(m),
    providers: [],
    conversations: [],
  }
}

/** "anthropic claude-haiku-5" → its model entry. */
function model(text: string, tokens: number, cost: number, unpriced = 0): ModelCost {
  const [provider = '', name = ''] = text.split(' ')
  return { provider, model: name, tokens, cost, unpriced }
}

const text = (el: Element) => el.textContent.replace(/\s+/g, ' ').trim()

describeFeature(feature, ({ Background, Scenario, ScenarioOutline }) => {
  let today = ''
  const current = () => backend.state.months.get(backend.state.current) as CostSummary

  const open = async (_ctx: unknown, lng: string) => {
    const { CostsPanel } = await costsFeature()
    renderInLocale(<CostsPanel />, locale(lng))
  }
  const panelShows = async (_ctx: unknown, heading: string, total: string) => {
    expect(await screen.findByText(heading)).toBeVisible()
    expect(screen.getByText(total)).toBeVisible()
  }
  const providers = (_ctx: unknown, a: string, aTotal: string, b: string, bTotal: string) => {
    expect(text(screen.getByRole('region', { name: a }))).toContain(aTotal)
    expect(text(screen.getByRole('region', { name: b }))).toContain(bTotal)
  }
  const disabled = (_ctx: unknown, name: string) => {
    expect(screen.getByRole('button', { name })).toBeDisabled()
  }
  const noBanner = () => {
    expect(screen.queryByRole('alert')).toBeNull()
  }
  const setBudget = (_ctx: unknown, limit: string, state: string, spent: string) => {
    current().budget = { state, limit: Number(limit), spent: Number(spent), unpriced: 0 }
  }

  // Usage recorded in incognito: the backend has counted it in the month,
  // day and provider totals and sends it as one flagged line without an id.
  const incognitoUsage = (_ctx: unknown, cost: number, tokens: number, used: string) => {
    const s = current()
    s.conversations.push({
      id: '',
      title: '',
      deleted: false,
      incognito: true,
      tokens,
      cost,
      unpriced: 0,
      models: [model(used, tokens, cost)],
    })
    s.tokens += tokens
    s.cost += cost
    const provider = s.providers.find((p) => p.provider === used.split(' ')[0])
    if (provider !== undefined) {
      provider.cost += cost
      provider.tokens += tokens
    }
  }
  const plainLine = (_ctx: unknown, label: string) => {
    const row = screen.getByRole('row', { name: new RegExp(label) })
    expect(within(row).queryByRole('link')).toBeNull()
    expect(within(row).queryByRole('button')).toBeNull()
    expect(text(row)).not.toMatch(/Deleted conversation|Conversation supprimée|New conversation|Nouvelle conversation/)
  }
  const conversationRows = (_ctx: unknown, table: Record<string, string>[]) => {
    const rows = within(screen.getByRole('table')).getAllByRole('row').slice(1).map(text)
    expect(rows).toHaveLength(table.length)
    rows.forEach((row, i) => {
      const want = table[i] ?? {}
      for (const key of ['conversation', 'model', 'others', 'tokens', 'cost']) {
        expect(row).toContain(String(want[key]))
      }
      if (want['others'] === '') {
        expect(row).not.toMatch(/\+\d/)
      }
    })
  }

  Background(({ Given, And }) => {
    Given(
      'the backend says today is {int}-{int}-{int} and the currency is EUR',
      (_ctx, y: number, m: number, d: number) => {
        backend.state.months.clear()
        backend.state.asked = []
        today = `${String(y)}-${String(m).padStart(2, '0')}-${String(d).padStart(2, '0')}`
        backend.state.current = today.slice(0, 7)
        backend.state.months.set(backend.state.current, summary(backend.state.current, today))
      },
    )
    And(
      'the monthly budget of {number} EUR is {string} with {number} EUR spent',
      (_ctx, limit: number, state: string, spent: number) => {
        current().budget = { state, limit, spent, unpriced: 0 }
      },
    )
    And(
      'November 2026 cost {number} EUR: Anthropic {number} EUR, OpenRouter {number} EUR',
      (_ctx, total: number, anthropic: number, openrouter: number) => {
        const s = current()
        s.cost = total
        s.providers = [
          { provider: 'anthropic', tokens: 0, cost: anthropic, unpriced: 0 },
          { provider: 'openrouter', tokens: 0, cost: openrouter, unpriced: 0 },
        ]
        const todayBar = s.days.find((d) => d.day === today)
        if (todayBar !== undefined) {
          todayBar.cost = 2
        }
      },
    )
    And('these conversations used November 2026:', (_ctx, table: Record<string, string>[]) => {
      const s = current()
      s.conversations = table.map((row) => {
        const tokens = Number(row['tokens'])
        const cost = Number(row['cost'])
        const models = String(row['models'])
          .split(', ')
          .map((m, i) => (i === 0 ? model(m, tokens, cost) : model(m, 0, 0)))
        const title = String(row['conversation'])
        return { id: title.toLowerCase(), title, deleted: false, tokens, cost, unpriced: 0, models }
      })
      s.tokens = s.conversations.reduce((n, c) => n + c.tokens, 0)
    })
    And('October 2026 has no usage', () => {
      backend.state.months.set(month('October 2026'), summary(month('October 2026'), today))
    })
  })

  Scenario('the current month shows its total, its providers and one row per conversation', ({ When, Then, And }) => {
    When('I open the costs in {string}', open)
    Then('the costs show {string} with the total {string}', panelShows)
    And('the provider {string} totals {string} and the provider {string} totals {string}', providers)
    And('the conversation rows read, in this order:', (_ctx, table: Record<string, string>[]) => {
      const rows = within(screen.getByRole('table')).getAllByRole('row').slice(1).map(text)
      expect(rows).toHaveLength(table.length)
      rows.forEach((row, i) => {
        const want = table[i] ?? {}
        for (const key of ['conversation', 'model', 'others', 'tokens', 'cost']) {
          expect(row).toContain(String(want[key]))
        }
        if (want['others'] === '') {
          expect(row).not.toMatch(/\+\d/)
        }
      })
    })
    And('no budget banner is shown', noBanner)
    And('{string} is disabled', disabled)
  })

  Scenario('the histogram marks the current day', ({ When, Then, And }) => {
    When('I open the costs in {string}', open)
    Then('the histogram {string} has a bar for each of the {int} days', async (_ctx, name: string, n: number) => {
      const chart = await screen.findByRole('figure', { name })
      expect(within(chart).getAllByLabelText(/^November \d+\b/)).toHaveLength(n)
    })
    And('the bar {string} is marked as the current day', (_ctx, day: string) => {
      const chart = screen.getByRole('figure', { name: 'Daily costs' })
      const bars = within(chart).getAllByLabelText(/^November \d+\b/)
      const marked = bars.filter((b) => b.getAttribute('aria-current') === 'date')
      expect(marked).toHaveLength(1)
      expect(marked[0]?.getAttribute('aria-label')).toMatch(new RegExp(`^${day}\\b`))
    })
  })

  ScenarioOutline('the budget banner on the current month', ({ Given, When, Then }, variables) => {
    Given('the monthly budget of <limit> EUR is "<state>" with 16.00 EUR spent', () => {
      setBudget(undefined, String(variables['limit']), String(variables['state']), '16.00')
    })
    When('I open the costs in "<locale>"', async () => {
      await open(undefined, String(variables['locale']))
    })
    Then('the budget banner reads "<banner>"', async () => {
      const banner = await screen.findByRole('alert')
      expect(text(banner)).toContain(String(variables['banner']))
    })
  })

  Scenario('a past month without usage', ({ Given, When, And, Then }) => {
    Given(
      'the monthly budget of {number} EUR is {string} with {number} EUR spent',
      (_ctx, limit: number, state: string, spent: number) => {
        setBudget(undefined, String(limit), state, String(spent))
      },
    )
    When('I open the costs in {string}', open)
    And('I go to {string}', async (_ctx, name: string) => {
      await userEvent.click(await screen.findByRole('button', { name }))
    })
    Then('the backend is asked for the month {string}', async (_ctx, m: string) => {
      await waitFor(() => {
        expect(backend.state.asked.at(-1)).toBe(m)
      })
    })
    And('the costs show {string} and {string}', async (_ctx, heading: string, empty: string) => {
      expect(await screen.findByText(heading)).toBeVisible()
      expect(screen.getByText(empty)).toBeVisible()
    })
    And('no budget banner is shown', noBanner)
    And('{string} is enabled', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toBeEnabled()
    })
  })

  Scenario('a conversation that no longer exists, and usage with an unknown cost', ({ Given, And, When, Then }) => {
    Given(
      'a conversation that no longer exists used {int} tokens of {string} for {number} EUR',
      (_ctx, tokens: number, used: string, cost: number) => {
        const s = current()
        s.conversations.push({
          id: 'gone',
          title: '',
          deleted: true,
          tokens,
          cost,
          unpriced: 0,
          models: [model(used, tokens, cost)],
        })
        s.tokens += tokens
        s.cost += cost
      },
    )
    And(
      'the conversation {string} used {int} tokens of {string} at an unknown cost',
      (_ctx, title: string, tokens: number, used: string) => {
        const s = current()
        s.conversations.push({
          id: 'drafts',
          title,
          deleted: false,
          tokens,
          cost: 0,
          unpriced: 1,
          models: [model(used, tokens, 0, 1)],
        })
        s.tokens += tokens
        s.unpriced += 1
      },
    )
    When('I open the costs in {string}', open)
    const reads = async (_ctx: unknown, name: string, a: string, b: string, c: string) => {
      const row = await screen.findByRole('row', { name: new RegExp(name) })
      for (const part of [a, b, c]) {
        expect(text(row)).toContain(part)
      }
    }
    Then('the row {string} reads {string}, {string} and {string}', reads)
    And('the row {string} reads {string}, {string} and {string}', reads)
    And('the month total reads {string}', (_ctx, note: string) => {
      expect(screen.getByText(note)).toBeVisible()
    })
  })

  Scenario('the costs follow the locale', ({ When, Then, And }) => {
    When('I open the costs in {string}', open)
    Then('the costs show {string} with the total {string}', panelShows)
    And('the provider {string} totals {string} and the provider {string} totals {string}', providers)
    And('{string} is disabled', disabled)
  })

  Scenario(
    'incognito usage is counted in the totals and shown as one line without title or link',
    ({ Given, When, Then, And }) => {
      Given('incognito usage of {number} EUR used {int} tokens of {string} this month', incognitoUsage)
      When('I open the costs in {string}', open)
      Then('the costs show {string} with the total {string}', panelShows)
      And('the provider {string} totals {string} and the provider {string} totals {string}', providers)
      And('the conversation rows read, in this order:', conversationRows)
      And('the {string} row shows no title, is not a link and is not marked as deleted', plainLine)
    },
  )

  Scenario('the incognito line follows the locale', ({ Given, When, Then, And }) => {
    Given('incognito usage of {number} EUR used {int} tokens of {string} this month', incognitoUsage)
    When('I open the costs in {string}', open)
    Then(
      'the row {string} reads {string}, {string} and {string}',
      async (_ctx, name: string, a: string, b: string, c: string) => {
        const row = await screen.findByRole('row', { name: new RegExp(name) })
        for (const part of [a, b, c]) {
          expect(text(row)).toContain(part)
        }
      },
    )
    And('the {string} row shows no title, is not a link and is not marked as deleted', plainLine)
  })
})
