import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen } from '@testing-library/react'
import { expect, vi, type MockInstance } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { ErrorMessage } from './ErrorMessage'

const feature = await loadFeature('./error-message.feature')

// A failed binding call, as the Wails runtime rejects it.
function rejection(code: string, params: Record<string, string> = {}): Error {
  return new Error(code, { cause: { code, params } })
}

function show(error: unknown, locale: string) {
  if (!isLocale(locale)) {
    throw new Error(`unknown locale ${locale}`)
  }
  renderInLocale(<ErrorMessage error={error} />, locale)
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
      expect(logged).toContainEqual([expect.stringContaining('plugin.exploded'), {}])
    })
  })
})
