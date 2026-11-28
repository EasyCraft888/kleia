import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { isLocale, type Locale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { App } from './App'
import { Sidebar } from './shell/Sidebar'

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))

// Costs of the current month (E7-11): the binding never answers unless a
// scenario sets them.
const costs = vi.hoisted((): { summary: unknown } => ({ summary: undefined }))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/costservice', () => ({
  Summary: () => (costs.summary === undefined ? new Promise(() => undefined) : Promise.resolve(costs.summary)),
}))

// Web search history (E9-5): the WebSearchService binding answers with the
// searches a scenario sets, none otherwise.
const webSearch = vi.hoisted((): { entries: unknown[] } => ({ entries: [] }))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/websearchservice', () => ({
  History: () => Promise.resolve({ enabled: true, entries: webSearch.entries }),
}))

const feature = await loadFeature('./shell.feature')

const sidebar = () => screen.getByRole('navigation', { name: 'Sidebar' })
const sidePanel = () => screen.queryByRole('complementary')

function locale(value: unknown): Locale {
  const text = String(value)
  if (!isLocale(text)) {
    throw new Error(`unknown locale ${text}`)
  }
  return text
}

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    costs.summary = undefined
    webSearch.entries = []
    vi.restoreAllMocks()
    document.documentElement.classList.remove('dark')
  })

  Scenario('the shell shows the sidebar, the conversation and the side panel', ({ Given, Then, And }) => {
    Given('the application has started', () => {
      render(<App />)
    })
    Then('the sidebar is shown', () => {
      expect(sidebar()).toBeVisible()
    })
    And('the conversation area is shown', () => {
      expect(screen.getByRole('main')).toBeVisible()
    })
    And('the side panel shows the help', () => {
      const panel = screen.getByRole('complementary', { name: 'Help' })
      expect(within(panel).getByRole('navigation', { name: 'Help contents' })).toBeVisible()
    })
  })

  Scenario('the side panel closes and reopens from the conversation header', ({ Given, When, Then }) => {
    Given('the application has started', () => {
      render(<App />)
    })
    When('I close the side panel', async () => {
      await user.click(screen.getByRole('button', { name: 'Close panel' }))
    })
    Then('no side panel is shown', () => {
      expect(sidePanel()).toBeNull()
    })
    When('I reopen it with the "Side panel" button', async () => {
      await user.click(screen.getByRole('button', { name: 'Side panel' }))
    })
    Then('the side panel shows the help', () => {
      expect(screen.getByRole('complementary', { name: 'Help' })).toBeVisible()
    })
  })

  Scenario('a module opens in the side panel', ({ Given, When, Then, And }) => {
    Given('the application has started', () => {
      render(<App />)
    })
    When('I open the module {string} from the sidebar', async (_ctx, name: string) => {
      await user.click(within(sidebar()).getByRole('button', { name }))
    })
    Then('the side panel is titled {string}', (_ctx, title: string) => {
      expect(screen.getByRole('complementary', { name: title })).toBeVisible()
    })
    And('{string} is the current item of the sidebar', (_ctx, name: string) => {
      expect(within(sidebar()).getByRole('button', { name })).toHaveAttribute('aria-current', 'page')
    })
  })

  Scenario('the whole shell is usable from the keyboard', ({ Given, When, And, Then }) => {
    Given('the application has started', () => {
      render(<App />)
    })
    When('I move the focus with Tab until {string}', async (_ctx, name: string) => {
      const target = screen.getByRole('button', { name })
      for (let i = 0; i < 60 && document.activeElement !== target; i++) {
        await user.tab()
      }
      expect(target).toHaveFocus()
    })
    And('I press Enter', async () => {
      await user.keyboard('{Enter}')
    })
    Then('no side panel is shown', () => {
      expect(sidePanel()).toBeNull()
    })
    And('the "Side panel" button can be reached with Tab', async () => {
      const target = screen.getByRole('button', { name: 'Side panel' })
      for (let i = 0; i < 60 && document.activeElement !== target; i++) {
        await user.tab()
      }
      expect(target).toHaveFocus()
    })
  })

  Scenario('the theme follows the system', ({ Given, When, Then }) => {
    Given('the system uses the dark theme', () => {
      vi.spyOn(window, 'matchMedia').mockImplementation(
        (query) =>
          ({
            matches: query === '(prefers-color-scheme: dark)',
            media: query,
            addEventListener: () => undefined,
            removeEventListener: () => undefined,
          }) as unknown as MediaQueryList,
      )
    })
    When('the application has started', () => {
      render(<App />)
    })
    Then('the dark theme is applied', () => {
      expect(document.documentElement).toHaveClass('dark')
    })
  })

  Scenario('the bell announces the pending validations', ({ Given, When, Then }) => {
    let pending = 0
    Given('{int} validations are pending', (_ctx, n: number) => {
      pending = n
    })
    When('the sidebar is shown in {string}', (_ctx, lng: string) => {
      renderInLocale(
        <Sidebar
          pendingValidations={pending}
          onNewConversation={vi.fn()}
          onOpenNotifications={vi.fn()}
          onOpen={vi.fn()}
        />,
        locale(lng),
      )
    })
    Then('the bell is labelled {string}', (_ctx, label: string) => {
      expect(screen.getByRole('button', { name: label })).toBeVisible()
    })
  })

  ScenarioOutline('the shell text comes from the locales', ({ Given, Then }, variables) => {
    Given('the application has started in "<locale>"', () => {
      renderInLocale(<App />, locale(variables['locale']))
    })
    Then('the sidebar shows "<new>" and "<settings>"', () => {
      const nav = screen.getByRole('navigation', { name: /Sidebar|Barre latérale/ })
      expect(within(nav).getByRole('button', { name: String(variables['new']) })).toBeVisible()
      expect(within(nav).getByRole('button', { name: String(variables['settings']) })).toBeVisible()
    })
  })

  const monthCost = (_ctx: unknown, cost: number) => {
    costs.summary = {
      month: '2026-11',
      today: '2026-11-21',
      currency: 'EUR',
      tokens: 1200,
      cost,
      unpriced: 0,
      days: [],
      providers: [],
      conversations: [],
    }
  }
  const sidebarItemShows = async (_ctx: unknown, name: string, amount: string) => {
    const nav = screen.getByRole('navigation', { name: /Sidebar|Barre latérale/ })
    await waitFor(() => {
      const item = within(nav).getByRole('button', { name: new RegExp(`^${name}`) })
      expect(item.textContent.replace(/\s+/g, ' ')).toContain(amount)
    })
  }

  Scenario('the sidebar shows the cost of the current month', ({ Given, When, Then }) => {
    Given('the backend says the current month is November 2026 and cost {number} EUR', monthCost)
    When('the application has started in {string}', (_ctx, lng: string) => {
      renderInLocale(<App />, locale(lng))
    })
    Then('the sidebar item {string} shows {string}', sidebarItemShows)
  })

  Scenario('the month cost of the sidebar follows the locale', ({ Given, When, Then }) => {
    Given('the backend says the current month is November 2026 and cost {number} EUR', monthCost)
    When('the application has started in {string}', (_ctx, lng: string) => {
      renderInLocale(<App />, locale(lng))
    })
    Then('the sidebar item {string} shows {string}', sidebarItemShows)
  })

  Scenario('the costs open in the side panel', ({ Given, And, When, Then }) => {
    Given('the backend says the current month is November 2026 and cost {number} EUR', monthCost)
    And('the application has started', () => {
      renderInLocale(<App />, 'en')
    })
    When('I open {string} from the sidebar', async (_ctx, name: string) => {
      await user.click(within(sidebar()).getByRole('button', { name: new RegExp(`^${name}`) }))
    })
    Then('the side panel {string} shows {string}', async (_ctx, title: string, heading: string) => {
      const panel = screen.getByRole('complementary', { name: title })
      expect(await within(panel).findByText(heading)).toBeVisible()
    })
  })
  Scenario('the Web search module opens the search history in the side panel', ({ Given, And, When, Then }) => {
    Given(
      "Kleia's web search history holds the search {string} of the conversation {string}",
      (_ctx, query: string, title: string) => {
        webSearch.entries = [
          {
            conversationId: 'trip-lyon',
            conversationTitle: title,
            callId: 'call-1',
            query,
            at: '2026-11-21T09:00:00Z',
            data: { results: [] },
          },
        ]
      },
    )
    And('the application has started', () => {
      renderInLocale(<App />, 'en')
    })
    When('I open the module {string} from the sidebar', async (_ctx, name: string) => {
      await user.click(within(sidebar()).getByRole('button', { name }))
    })
    Then(
      'the side panel {string} lists the search {string} of the conversation {string}',
      async (_ctx, title: string, query: string, conversation: string) => {
        const panel = within(screen.getByRole('complementary', { name: title }))
        const item = (await panel.findByText(query)).closest('li')
        expect(item).not.toBeNull()
        if (item !== null) {
          const entry = within(item)
          expect(
            entry.queryByRole('link', { name: conversation }) ?? entry.getByRole('button', { name: conversation }),
          ).toBeVisible()
        }
      },
    )
  })
})
