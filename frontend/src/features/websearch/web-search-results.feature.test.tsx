import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { expect, vi } from 'vitest'
import { WebSearchResults, parseWebSearchResults } from './index'

// The system browser: the feature's api/openExternal wrapper of
// Browser.OpenURL. No window opens in the tests.
const browser = vi.hoisted(() => {
  // Each step is a test and mock calls are cleared between tests: the
  // opened pages are recorded here.
  const opened: string[] = []
  return {
    opened,
    openExternal: vi.fn((url: string) => {
      opened.push(url)
      return Promise.resolve()
    }),
  }
})
vi.mock('./api/openExternal', () => browser)

const feature = await loadFeature('./web-search-results.feature')

// The search of the scenario: its query and the "data" of the finished
// websearch.search call, as the backend sends it (wails.ToolCallEvent.data).
let query = ''
let data: unknown = null
let navigated = true

function cell(row: Record<string, string>, column: string): string {
  const value = row[column]
  if (value === undefined) {
    throw new Error(`the table has no column ${column}`)
  }
  return value
}

function returned(q: string, rows: Record<string, string>[]) {
  query = q
  data = {
    results: rows.map((r) => ({ title: cell(r, 'title'), url: cell(r, 'url'), snippet: cell(r, 'snippet') })),
  }
}

function showResults() {
  const results = parseWebSearchResults(data)
  expect(results, `parseWebSearchResults rejected ${JSON.stringify(data)}`).not.toBeNull()
  if (results !== null) {
    render(<WebSearchResults results={results} query={query} />)
  }
}

function cards() {
  return within(screen.getByRole('list')).getAllByRole('listitem')
}

describeFeature(feature, ({ BeforeEachScenario, Scenario }) => {
  BeforeEachScenario(() => {
    browser.opened.length = 0
    query = ''
    data = null
    navigated = true
  })

  Scenario('each result shows its title, the host of its source and its snippet', ({ Given, When, Then }) => {
    Given('the search for {string} returned the results', (_ctx, q: string, rows: Record<string, string>[]) => {
      returned(q, rows)
    })
    When('the user looks at the results', showResults)
    Then('the results show, in order', (_ctx, rows: Record<string, string>[]) => {
      const shown = cards()
      expect(shown).toHaveLength(rows.length)
      shown.forEach((shownCard, i) => {
        const row = rows[i] ?? {}
        const card = within(shownCard)
        expect(card.getByRole('link', { name: cell(row, 'title') })).toBeVisible()
        expect(card.getByText(cell(row, 'host'))).toBeVisible()
        expect(card.getByText(cell(row, 'snippet'))).toBeVisible()
      })
    })
  })

  Scenario('clicking a title opens its page in the system browser', ({ Given, When, Then, And }) => {
    Given('the search for {string} returned the results', (_ctx, q: string, rows: Record<string, string>[]) => {
      returned(q, rows)
      showResults()
    })
    When('the user clicks the title {string}', (_ctx, title: string) => {
      // fireEvent.click returns false when the default navigation was prevented.
      navigated = fireEvent.click(screen.getByRole('link', { name: title }))
    })
    Then('the system browser opens {string}', (_ctx, url: string) => {
      expect(browser.opened).toEqual([url])
    })
    And('Kleia itself does not navigate away', () => {
      expect(navigated).toBe(false)
    })
  })

  Scenario('a result whose link is not a web link is shown as plain text', ({ Given, When, Then, And }) => {
    Given('the search for {string} returned the results', (_ctx, q: string, rows: Record<string, string>[]) => {
      returned(q, rows)
    })
    When('the user looks at the results', showResults)
    Then('{string} is shown as plain text, not as a link', (_ctx, title: string) => {
      expect(screen.getByText(title)).toBeVisible()
      expect(screen.queryByRole('link', { name: title })).toBeNull()
      expect(document.querySelector('[href^="javascript:"]')).toBeNull()
    })
    And('{string} is a link', (_ctx, title: string) => {
      expect(screen.getByRole('link', { name: title })).toBeVisible()
    })
  })

  Scenario('a search without results says so', ({ Given, When, Then }) => {
    Given('the search for {string} returned no results', (_ctx, q: string) => {
      query = q
      data = { results: [] }
    })
    When('the user looks at the results', showResults)
    Then('the results show {string}', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
      expect(screen.queryByRole('listitem')).toBeNull()
    })
  })
})
