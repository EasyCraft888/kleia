import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor } from '@testing-library/react'
import { expect, vi } from 'vitest'
import { changeLanguage, resolveLanguage, systemLanguages } from '@/shared/i18n'
import { App } from './App'

const preferences = vi.hoisted(() => ({ Language: vi.fn<() => Promise<string>>(), SetLanguage: vi.fn() }))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => preferences)

const feature = await loadFeature('./language.feature')

async function systemLanguage(tag: string) {
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue([tag])
  // The application instance starts in the system language.
  await changeLanguage(resolveLanguage('', systemLanguages()))
}

async function helpContentsLabelled(label: string) {
  await waitFor(() => {
    expect(screen.getByRole('navigation', { name: label })).toBeInTheDocument()
  })
}

describeFeature(feature, ({ BeforeEachScenario, AfterEachScenario, Scenario }) => {
  BeforeEachScenario(() => {
    preferences.Language.mockReset()
  })
  AfterEachScenario(async () => {
    vi.restoreAllMocks()
    await changeLanguage(resolveLanguage('', systemLanguages()))
  })

  Scenario('the interface follows the system language', ({ Given, And, When, Then }) => {
    Given('the system language is {string}', (_ctx, tag: string) => systemLanguage(tag))
    And('no language is set in the settings', () => {
      preferences.Language.mockResolvedValue('')
    })
    When('the application starts', () => {
      render(<App />)
    })
    Then('the help contents are labelled {string}', (_ctx, label: string) => helpContentsLabelled(label))
  })

  Scenario('the settings override the system language', ({ Given, And, When, Then }) => {
    Given('the system language is {string}', (_ctx, tag: string) => systemLanguage(tag))
    And('the language {string} is set in the settings', (_ctx, language: string) => {
      preferences.Language.mockResolvedValue(language)
    })
    When('the application starts', () => {
      render(<App />)
    })
    Then('the help contents are labelled {string}', (_ctx, label: string) => helpContentsLabelled(label))
  })

  Scenario('an unsupported system language falls back to English', ({ Given, And, When, Then }) => {
    Given('the system language is {string}', (_ctx, tag: string) => systemLanguage(tag))
    And('no language is set in the settings', () => {
      preferences.Language.mockResolvedValue('')
    })
    When('the application starts', () => {
      render(<App />)
    })
    Then('the help contents are labelled {string}', (_ctx, label: string) => helpContentsLabelled(label))
  })
})
