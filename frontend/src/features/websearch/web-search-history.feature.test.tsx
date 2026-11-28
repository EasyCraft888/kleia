import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import type { ComponentType } from 'react'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'

// Time arrives as data: the dates of the history are RFC 3339 instants, and
// this file reads them in UTC, whatever the zone of the machine.
vi.stubEnv('TZ', 'UTC')

// A result, as websearch.search gives it to its view (ADR 0011).
interface ResultView {
  title: string
  url: string
  snippet: string
}

// An entry as the WebSearchService binding returns it: the JSON of
// wails.WebSearchEntry. "at" is absent when the time is unknown.
interface EntryView {
  conversationId: string
  conversationTitle: string
  callId: string
  query: string
  at?: string
  data: unknown
}

// The results of a search of this feature: a search with n results returns
// the first n.
const RESULTS: ResultView[] = [
  {
    title: 'Hexagonal architecture (software)',
    url: 'https://en.wikipedia.org/wiki/Hexagonal_architecture_(software)',
    snippet: 'The hexagonal architecture is an architectural pattern.',
  },
  {
    title: 'Ports & Adapters Architecture',
    url: 'https://alistair.cockburn.us/hexagonal-architecture/',
    snippet: 'Allow an application to equally be driven by users, programs, automated test or batch scripts.',
  },
  {
    title: 'Hexagonal Architecture in Go',
    url: 'https://example.org/go-hexagonal',
    snippet: 'A practical guide to ports and adapters with Go interfaces.',
  },
]

// Kleia's side: the WebSearchService binding (History). Each step is a test
// and mock calls are cleared between tests: the state is kept here.
const backend = vi.hoisted(() => {
  const state = {
    enabled: true,
    entries: [] as unknown[],
    failure: undefined as string | undefined,
  }
  return {
    state,
    service: {
      History: () => {
        const code = state.failure
        if (code !== undefined) {
          return Promise.reject(new Error(code, { cause: { code, params: {} } }))
        }
        return Promise.resolve({ enabled: state.enabled, entries: structuredClone(state.entries) })
      },
    },
  }
})
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/websearchservice', () => backend.service)

// The system browser: the feature's api/openExternal wrapper of
// Browser.OpenURL (E9-3). No window opens in the tests.
const browser = vi.hoisted(() => {
  const opened: string[] = []
  return {
    opened,
    openExternal: (url: string) => {
      opened.push(url)
      return Promise.resolve()
    },
  }
})
vi.mock('./api/openExternal', () => browser)

// What the side panel asked the application: open a conversation, open the
// settings.
const app = {
  conversations: [] as string[],
  settings: 0,
}

interface WebSearchHistoryProps {
  onOpenConversation: (id: string) => void
  onOpenSettings: () => void
}

// The history is delivered by E9-5: until index.ts exports it, loading it
// fails inside the step that opens the panel, not when this file loads.
async function webSearchHistory(): Promise<ComponentType<WebSearchHistoryProps>> {
  const index = './index'
  const loaded = (await import(/* @vite-ignore */ index)) as Record<string, unknown>
  const component = loaded['WebSearchHistory']
  if (typeof component !== 'function') {
    throw new Error('features/websearch/index.ts does not export WebSearchHistory: not delivered (E9-5)')
  }
  return component as ComponentType<WebSearchHistoryProps>
}

const feature = await loadFeature('./web-search-history.feature')

function cell(row: Record<string, string>, column: string): string {
  const value = row[column]
  if (value === undefined) {
    throw new Error(`the table has no column ${column}`)
  }
  return value
}

function holds(_ctx: unknown, rows: Record<string, string>[]) {
  backend.state.entries = rows.map((r, i): EntryView => {
    const at = cell(r, 'at')
    const entry: EntryView = {
      conversationId: cell(r, 'conversation id'),
      conversationTitle: cell(r, 'conversation title'),
      callId: `call-${String(i + 1)}`,
      query: cell(r, 'query'),
      data: { results: RESULTS.slice(0, Number(cell(r, 'results'))) },
    }
    if (at !== '') {
      entry.at = at
    }
    return entry
  })
}

function holdsSearch(_ctx: unknown, query: string, title: string, rows: Record<string, string>[]) {
  const entry: EntryView = {
    conversationId: 'hexagonal',
    conversationTitle: title,
    callId: 'call-1',
    query,
    at: '2026-11-20T12:00:00Z',
    data: { results: rows.map((r) => ({ title: cell(r, 'title'), url: cell(r, 'url'), snippet: cell(r, 'snippet') })) },
  }
  backend.state.entries = [entry]
}

async function open() {
  const WebSearchHistory = await webSearchHistory()
  renderInLocale(
    <WebSearchHistory
      onOpenConversation={(id) => {
        app.conversations.push(id)
      }}
      onOpenSettings={() => {
        app.settings++
      }}
    />,
    'en',
  )
}

/** The entry of the history showing this query: the list item around it. */
async function entry(query: string): Promise<HTMLElement> {
  const found = (await screen.findByText(query)).closest('li')
  if (found === null) {
    throw new Error(`the query ${query} is not shown in an entry (a list item) of the history`)
  }
  return found
}

/** The conversation of an entry: a link, or a button that looks like one. */
function conversationOf(item: HTMLElement, title: string): HTMLElement {
  const scope = within(item)
  return scope.queryByRole('link', { name: title }) ?? scope.getByRole('button', { name: title })
}

function text(element: Element): string {
  return element.textContent.replace(/\s+/g, ' ')
}

/** The notice about the module, by the settings path it names. */
function notice(path: string): HTMLElement | null {
  return screen.queryByText((_content, element) => {
    if (element === null || !text(element).includes(path)) {
      return false
    }
    // The innermost element naming the whole path.
    return Array.from(element.children).every((child) => !text(child).includes(path))
  })
}

const SETTINGS_PATH = 'Settings › Modules and plugins › Web search'

describeFeature(feature, ({ BeforeEachScenario, Scenario }) => {
  let user: UserEvent
  let navigated = true

  BeforeEachScenario(() => {
    backend.state.enabled = true
    backend.state.entries = []
    backend.state.failure = undefined
    browser.opened.length = 0
    app.conversations = []
    app.settings = 0
    navigated = true
    user = userEvent.setup()
  })

  const expand = async (_ctx: unknown, query: string) => {
    await user.click(within(await entry(query)).getByRole('button', { expanded: false }))
  }
  const openThenExpand = async (ctx: unknown, query: string) => {
    await open()
    await expand(ctx, query)
  }
  const shows = async (_ctx: unknown, rows: Record<string, string>[]) => {
    const items: HTMLElement[] = []
    for (const r of rows) {
      const item = await entry(cell(r, 'query'))
      items.push(item)
      expect(conversationOf(item, cell(r, 'conversation'))).toBeVisible()
      const date = cell(r, 'date')
      const time = cell(r, 'time')
      if (date === '' && time === '') {
        // No time known: no date at all, rather than a made-up one.
        expect(text(item)).not.toMatch(/\b20\d\d\b|\d{1,2}:\d\d/)
      } else {
        expect(text(item)).toContain(date)
        expect(text(item)).toContain(time)
      }
    }
    // In this order, and no other entry.
    for (let i = 1; i < items.length; i++) {
      const before = items[i - 1]
      const after = items[i]
      if (before !== undefined && after !== undefined) {
        expect(before.compareDocumentPosition(after) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0)
      }
    }
    expect(new Set(items).size).toBe(rows.length)
  }

  Scenario(
    'each entry shows its query, when it ran and its conversation, its results collapsed',
    ({ Given, When, Then, And }) => {
      Given("Kleia's web search history holds", holds)
      When('the user opens the web search history', open)
      Then('the history shows, in order', shows)
      And('no result of any search is shown', () => {
        expect(screen.queryByRole('list', { name: 'Web search results' })).toBeNull()
        for (const r of RESULTS) {
          expect(screen.queryByRole('link', { name: r.title })).toBeNull()
        }
      })
    },
  )

  Scenario('clicking the conversation of an entry opens that conversation', ({ Given, When, Then, And }) => {
    Given("Kleia's web search history holds", holds)
    And('the user opened the web search history', open)
    When(
      'the user clicks the conversation {string} of the search {string}',
      async (_ctx, title: string, query: string) => {
        await user.click(conversationOf(await entry(query), title))
      },
    )
    Then('Kleia is asked to open the conversation {string} only', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(app.conversations).toEqual([id])
      })
    })
  })

  Scenario('expanding an entry shows its results as cards, only web links clickable', ({ Given, When, Then, And }) => {
    Given(
      "Kleia's web search history holds the search {string} of the conversation {string}, with the results",
      holdsSearch,
    )
    And('the user opened the web search history', open)
    When('the user expands the search {string}', expand)
    Then(
      'the search {string} shows the results, in order',
      async (_ctx, query: string, rows: Record<string, string>[]) => {
        const results = within(await entry(query)).getByRole('list', { name: 'Web search results' })
        const cards = within(results).getAllByRole('listitem')
        expect(cards).toHaveLength(rows.length)
        cards.forEach((shownCard, i) => {
          const row = rows[i] ?? {}
          const card = within(shownCard)
          expect(card.getByText(cell(row, 'title'))).toBeVisible()
          const host = cell(row, 'host')
          if (host !== '') {
            expect(card.getByText(host)).toBeVisible()
          }
          expect(card.getByText(cell(row, 'snippet'))).toBeVisible()
        })
      },
    )
    And('{string} is shown as plain text, not as a link', (_ctx, title: string) => {
      expect(screen.getByText(title)).toBeVisible()
      expect(screen.queryByRole('link', { name: title })).toBeNull()
      expect(document.querySelector('[href^="javascript:"]')).toBeNull()
    })
  })

  Scenario('clicking the title of a result opens its page in the system browser', ({ Given, When, Then, And }) => {
    Given(
      "Kleia's web search history holds the search {string} of the conversation {string}, with the results",
      holdsSearch,
    )
    And('the user expanded the search {string} in the web search history', openThenExpand)
    When('the user clicks the title {string}', async (_ctx, title: string) => {
      // fireEvent.click returns false when the default navigation was prevented.
      navigated = fireEvent.click(await screen.findByRole('link', { name: title }))
    })
    Then('the system browser opens {string}', (_ctx, url: string) => {
      expect(browser.opened).toEqual([url])
    })
    And('Kleia itself does not navigate away', () => {
      expect(navigated).toBe(false)
    })
  })

  Scenario(
    'with the module off, a notice at the top points to the settings and the searches stay listed',
    ({ Given, When, Then, And }) => {
      Given('the web search module is off', () => {
        backend.state.enabled = false
      })
      And("Kleia's web search history holds", holds)
      When('the user opens the web search history', open)
      Then('a notice above the searches names {string}', async (_ctx, path: string) => {
        await waitFor(() => {
          expect(notice(path)).not.toBeNull()
        })
        const shown = notice(path)
        expect(shown).toBeVisible()
        const first = screen.getAllByRole('listitem')[0]
        expect(first).toBeDefined()
        if (shown !== null && first !== undefined) {
          expect(shown.compareDocumentPosition(first) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0)
        }
      })
      And('the history shows, in order', shows)
    },
  )

  Scenario('the Settings button of the notice opens the settings', ({ Given, When, Then, And }) => {
    Given('the web search module is off', () => {
      backend.state.enabled = false
    })
    And("Kleia's web search history holds no search", () => {
      backend.state.entries = []
    })
    And('the user opened the web search history', open)
    When('the user clicks {string} in the notice', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(notice(SETTINGS_PATH)).not.toBeNull()
      })
      await user.click(screen.getByRole('button', { name: new RegExp(name) }))
    })
    Then('Kleia is asked to open the settings', () => {
      expect(app.settings).toBe(1)
      expect(app.conversations).toEqual([])
    })
  })

  Scenario('without any search, the panel says so', ({ Given, When, Then, And }) => {
    Given("Kleia's web search history holds no search", () => {
      backend.state.entries = []
    })
    When('the user opens the web search history', open)
    Then('the panel shows {string}', async (_ctx, message: string) => {
      expect(await screen.findByText(message, { exact: false })).toBeVisible()
      expect(screen.queryByRole('listitem')).toBeNull()
    })
    And('no notice about the module is shown', () => {
      expect(notice(SETTINGS_PATH)).toBeNull()
    })
  })

  Scenario('a history that cannot be loaded shows the generic error', ({ Given, When, Then }) => {
    Given('loading the web search history fails with the code {string}', (_ctx, code: string) => {
      backend.state.failure = code
    })
    When('the user opens the web search history', open)
    Then('the error {string} is shown', async (_ctx, message: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(message)
    })
  })
})
