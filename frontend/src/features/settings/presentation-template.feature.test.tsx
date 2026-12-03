import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { changeLanguage } from '@/shared/i18n'
import { SettingsView } from './components/SettingsView'

// The default presentation template in Settings › Allowed folders (F7-10):
// the settings service is a double that keeps the saved template, picks
// what the scenario says from the native file dialog and refuses the paths
// the scenario names, as the backend does, with an error code and the path.

const backend = vi.hoisted(() => {
  const state = {
    allowedFolders: [] as string[],
    artifactsFolder: '',
    template: '',
    picked: '',
    refusals: new Map<string, string>(),
    saved: [] as string[],
  }
  return {
    state,
    settings: {
      Get: () =>
        Promise.resolve({
          providers: [],
          defaultModel: '',
          permissions: [],
          allowedFolders: state.allowedFolders,
          artifactsFolder: state.artifactsFolder,
          presentationTemplate: state.template,
          notifications: { native: true, sources: {} },
          budget: { monthlyLimit: 0, currency: 'EUR' },
          language: '',
          safeMode: false,
          incognito: { auditLog: true, history: true, logs: true },
        }),
      Modules: () => Promise.resolve([]),
      PickFolder: () => Promise.resolve(''),
      PickPresentationTemplate: () => Promise.resolve(state.picked),
      SavePresentationTemplate: (path: string) => {
        const code = state.refusals.get(path)
        if (code !== undefined) {
          return Promise.reject(new Error(code, { cause: { code, params: { path } } }))
        }
        state.saved.push(path)
        state.template = path
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => ({
  List: () => Promise.resolve([]),
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))

const feature = await loadFeature('./presentation-template.feature')

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(async () => {
    await changeLanguage('en')
    backend.state.template = ''
    backend.state.picked = ''
    backend.state.refusals = new Map()
    backend.state.saved = []
  })

  Background(({ Given, And }) => {
    Given('the allowed folder {string}', (_ctx, folder: string) => {
      backend.state.allowedFolders = [folder]
    })
    And('the artifacts folder {string}', (_ctx, folder: string) => {
      backend.state.artifactsFolder = folder
    })
  })

  const noTemplate = () => {
    backend.state.template = ''
  }
  const template = (_ctx: unknown, path: string) => {
    backend.state.template = path
  }
  const dialogReturns = (_ctx: unknown, path: string) => {
    backend.state.picked = path
  }
  const openSection = async (_ctx: unknown, name: string) => {
    render(<SettingsView />)
    const navigation = await screen.findByRole('navigation', { name: 'Settings sections' })
    await userEvent.click(within(navigation).getByRole('button', { name }))
    await screen.findByRole('heading', { level: 2, name })
  }
  const clickInRow = async (_ctx: unknown, button: string, row: string) => {
    const region = await screen.findByRole('region', { name: row })
    await userEvent.click(within(region).getByRole('button', { name: button }))
  }
  const rowShows = async (_ctx: unknown, row: string, path: string) => {
    await waitFor(() => {
      expect(screen.getByRole('region', { name: row })).toHaveTextContent(path)
    })
  }

  Scenario('the user chooses a template with the file dialog', ({ Given, And, When, Then }) => {
    Given('no presentation template is set', noTemplate)
    And('the file dialog returns {string}', dialogReturns)
    And('I opened the section {string}', openSection)
    When('I click {string} in the row {string}', clickInRow)
    Then('the presentation template {string} is saved', async (_ctx, path: string) => {
      await waitFor(() => {
        expect(backend.state.saved).toEqual([path])
      })
    })
    And('the row {string} shows {string}', rowShows)
  })

  Scenario('a cancelled file dialog saves nothing', ({ Given, And, When, Then }) => {
    Given('no presentation template is set', noTemplate)
    And('the file dialog is cancelled', () => {
      backend.state.picked = ''
    })
    And('I opened the section {string}', openSection)
    When('I click {string} in the row {string}', clickInRow)
    Then('no presentation template is saved', async () => {
      // The dialog answers at once: a save would follow on the next ticks.
      await new Promise((resolve) => setTimeout(resolve, 50))
      expect(backend.state.saved).toEqual([])
    })
  })

  Scenario('the user clears the template', ({ Given, And, When, Then }) => {
    Given('the presentation template {string}', template)
    And('I opened the section {string}', openSection)
    When('I click {string} in the row {string}', clickInRow)
    Then('the presentation template is saved empty', async () => {
      await waitFor(() => {
        expect(backend.state.saved).toEqual([''])
      })
    })
    And('the row {string} no longer shows {string}', async (_ctx, row: string, path: string) => {
      await waitFor(() => {
        expect(screen.getByRole('region', { name: row })).not.toHaveTextContent(path)
      })
    })
  })

  Scenario(
    'a template outside the allowed folders is refused, and the reason is shown',
    ({ Given, And, When, Then }) => {
      Given('the presentation template {string}', template)
      And('the file dialog returns {string}', dialogReturns)
      And('the settings refuse {string} with the error code {string}', (_ctx, path: string, code: string) => {
        backend.state.refusals.set(path, code)
      })
      And('I opened the section {string}', openSection)
      When('I click {string} in the row {string}', clickInRow)
      Then('the error {string} is shown', async (_ctx, message: string) => {
        expect(await screen.findByText(message)).toBeVisible()
      })
      And('the row {string} shows {string}', rowShows)
    },
  )
})
