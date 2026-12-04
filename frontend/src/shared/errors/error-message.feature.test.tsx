import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi, type MockInstance } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { ErrorLinksProvider, type ErrorLinks } from './errorLinks'
import { ErrorMessage } from './ErrorMessage'

const feature = await loadFeature('./error-message.feature')

// A failed binding call, as the Wails runtime rejects it.
function rejection(code: string, params: Record<string, string> = {}): Error {
  return new Error(code, { cause: { code, params } })
}

function show(error: unknown, locale: string, links?: ErrorLinks) {
  if (!isLocale(locale)) {
    throw new Error(`unknown locale ${locale}`)
  }
  const message = <ErrorMessage error={error} />
  renderInLocale(
    links === undefined ? message : <ErrorLinksProvider value={links}>{message}</ErrorLinksProvider>,
    locale,
  )
}

describeFeature(feature, ({ ScenarioOutline, Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let error: unknown
  let log: MockInstance
  // Each step is a test: mock calls do not survive from one step to the next.
  let logged: unknown[][] = []

  BeforeEachScenario(() => {
    log = vi.spyOn(console, 'error').mockImplementation(() => undefined)
  })
  AfterEachScenario(() => {
    log.mockRestore()
  })

  ScenarioOutline('a known code is shown in the active locale', ({ Given, When, Then }, variables) => {
    Given('the backend rejects a call with the code "agent.turn_limit" and "max" = "3"', () => {
      error = rejection('agent.turn_limit', { max: '3' })
    })
    When('the error is shown in "<locale>"', () => {
      show(error, String(variables['locale']))
    })
    Then('the message is "<message>"', () => {
      expect(screen.getByRole('alert')).toHaveTextContent(String(variables['message']))
    })
  })

  Scenario('an unknown code shows a generic message and is logged', ({ Given, When, Then, And }) => {
    Given('the backend rejects a call with the code {string}', (_ctx, code: string) => {
      error = rejection(code)
    })
    When('the error is shown in {string}', (_ctx, locale: string) => {
      show(error, locale)
      logged = [...log.mock.calls]
    })
    Then('the message is {string}', (_ctx, message: string) => {
      expect(screen.getByRole('alert')).toHaveTextContent(message)
    })
    And('the unknown code is logged', () => {
      expect(logged).toContainEqual([expect.stringContaining('module.exploded'), {}])
    })
  })

  Scenario(
    "an outdated toolkit's message links to its settings and to the update guide",
    ({ Given, And, When, Then }) => {
      const opened: string[] = []
      let links: ErrorLinks | undefined
      Given('the backend rejects a call with the code {string}', (_ctx, code: string) => {
        error = rejection(code, { id: 'kleia_toolkit', required: '2', found: '1' })
      })
      And('the app can open the settings and the user guide', () => {
        links = {
          openSettings: (section) => {
            opened.push(`settings:${section}`)
          },
          openGuide: (target) => {
            opened.push(`guide:${target}`)
          },
        }
      })
      When('the error is shown in {string}', (_ctx, locale: string) => {
        show(error, locale, links)
      })
      Then('the message is {string}', (_ctx, message: string) => {
        expect(screen.getByRole('alert')).toHaveTextContent(message)
      })
      When('the user follows "Open Settings › Kleia toolkit"', async () => {
        await userEvent.click(screen.getByRole('button', { name: 'Open Settings › Kleia toolkit' }))
      })
      Then('the settings open at {string}', (_ctx, section: string) => {
        expect(opened).toEqual([`settings:${section}`])
      })
      When('the user follows "How to update the toolkit"', async () => {
        await userEvent.click(screen.getByRole('button', { name: 'How to update the toolkit' }))
      })
      Then('the user guide opens at {string}', (_ctx, target: string) => {
        expect(opened).toEqual(['settings:toolkit', `guide:${target}`])
      })
    },
  )

  Scenario('with no model configured, the message links to the provider settings', ({ Given, And, When, Then }) => {
    const opened: string[] = []
    let links: ErrorLinks | undefined
    Given('the backend rejects a call with the code {string}', (_ctx, code: string) => {
      error = rejection(code)
    })
    And('the app can open the settings and the user guide', () => {
      links = {
        openSettings: (section) => {
          opened.push(`settings:${section}`)
        },
        openGuide: (target) => {
          opened.push(`guide:${target}`)
        },
      }
    })
    And('the error is shown in {string}', (_ctx, locale: string) => {
      show(error, locale, links)
    })
    When('the user follows {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('the message is {string}', (_ctx, message: string) => {
      expect(screen.getByRole('alert')).toHaveTextContent(message)
    })
    And('the settings open at {string}', (_ctx, section: string) => {
      expect(opened).toEqual([`settings:${section}`])
    })
    And('the message offers no link to the user guide', () => {
      // The settings link is the only one.
      expect(screen.getAllByRole('button')).toHaveLength(1)
    })
  })

  Scenario("without the app's links, the message stands alone", ({ Given, When, Then }) => {
    Given('the backend rejects a call with the code {string}', (_ctx, code: string) => {
      error = rejection(code, { id: 'kleia_toolkit', required: '2', found: '1' })
    })
    When('the error is shown in {string}', (_ctx, locale: string) => {
      show(error, locale)
    })
    Then('the message offers no link', () => {
      expect(screen.getByRole('alert')).toBeInTheDocument()
      expect(screen.queryByRole('button')).toBeNull()
    })
  })
})
