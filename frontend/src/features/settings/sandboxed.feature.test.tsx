import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { changeLanguage, isLocale, resolveLanguage, systemLanguages } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { SettingsView } from './components/SettingsView'

const backend = vi.hoisted(() => {
  const state = {
    view: {} as Record<string, unknown>,
    saved: [] as unknown[][],
    refusal: undefined as string | undefined,
  }
  return {
    state,
    settings: {
      Get: () => Promise.resolve(state.view),
      SaveSandboxedModel: (...args: unknown[]) => {
        if (state.refusal !== undefined) {
          return Promise.reject(new Error(state.refusal, { cause: { code: state.refusal } }))
        }
        state.saved.push(args)
        return Promise.resolve()
      },
      Modules: () => Promise.resolve([]),
    },
    models: { List: () => Promise.resolve([]) },
    preferences: { Language: () => new Promise(() => undefined), SetLanguage: () => Promise.resolve() },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => backend.preferences)

const feature = await loadFeature('./sandboxed.feature')

const card = (name: string) => screen.getByRole('region', { name })

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario, AfterEachScenario }) => {
  BeforeEachScenario(async () => {
    await changeLanguage('en')
  })
  AfterEachScenario(async () => {
    await changeLanguage(resolveLanguage('', systemLanguages()))
  })

  Background(({ Given }) => {
    Given(
      'the settings with the sandboxed provider {string} not configured, LM Studio and Ollama',
      (_ctx, id: string) => {
        backend.state.saved = []
        backend.state.refusal = undefined
        const local = (pid: string, baseUrl: string) => ({
          id: pid,
          kind: 'openai',
          baseUrl,
          local: true,
          models: [],
          configured: false,
          keyRequired: false,
        })
        backend.state.view = {
          providers: [
            { id: 'anthropic', kind: 'anthropic', local: false, models: [], configured: false, keyRequired: true },
            local('lmstudio', 'http://localhost:1234/v1'),
            local('ollama', 'http://localhost:11434/v1'),
            {
              id,
              kind: 'sandboxed',
              local: true,
              models: [],
              configured: false,
              keyRequired: false,
              executablePath: '',
              modelPath: '',
            },
          ],
          defaultModel: '',
          permissions: [],
          allowedFolders: [],
          notifications: { native: true, sources: {} },
          budget: { monthlyLimit: 0, currency: 'EUR' },
          language: '',
          safeMode: false,
        }
      },
    )
  })

  const openSection = async (_ctx: unknown, name: string) => {
    render(<SettingsView />)
    const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
    await userEvent.click(within(nav).getByRole('button', { name }))
    await screen.findByRole('heading', { level: 2, name })
  }
  const cardSays = async (_ctx: unknown, title: string, text: string) => {
    const c = await waitFor(() => card(title))
    expect(within(c).getByText(text)).toBeVisible()
  }
  const cardOffers = (_ctx: unknown, title: string, program: string, model: string) => {
    const c = card(title)
    expect(within(c).getByRole('textbox', { name: program })).toBeVisible()
    expect(within(c).getByRole('textbox', { name: model })).toBeVisible()
  }

  Scenario('the card offers two file choices and no address, key or download', ({ When, Then, And }) => {
    When('I open the section {string}', openSection)
    Then('the card {string} says {string}', cardSays)
    And('the card {string} offers the fields {string} and {string}', cardOffers)
    And('the card {string} has no address, no API key and no download', (_ctx, title: string) => {
      const c = card(title)
      expect(within(c).queryByLabelText(/address|adresse/i)).toBeNull()
      expect(within(c).queryByLabelText(/api key|clé d.api/i)).toBeNull()
      expect(within(c).queryByLabelText(/enabled models|modèles activés/i)).toBeNull()
      expect(within(c).queryByRole('button', { name: /download|télécharg/i })).toBeNull()
    })
  })

  Scenario('the card is translated', ({ When, Then, And }) => {
    When('the section {string} is shown in {string}', async (_ctx, name: string, locale: string) => {
      if (!isLocale(locale)) {
        throw new Error(locale)
      }
      renderInLocale(<SettingsView />, locale)
      const nav = await screen.findByRole('navigation')
      await userEvent.click(within(nav).getByRole('button', { name }))
    })
    Then('the card {string} says {string}', cardSays)
    And('the card {string} offers the fields {string} and {string}', cardOffers)
  })

  const setPaths = async (_ctx: unknown, program: string, model: string) => {
    const c = await waitFor(() => card('Sandboxed local model'))
    const programField = within(c).getByRole('textbox', { name: 'Program' })
    const modelField = within(c).getByRole('textbox', { name: 'Model file (GGUF)' })
    await userEvent.type(programField, program)
    await userEvent.type(modelField, model)
    await userEvent.click(within(c).getByRole('button', { name: 'Save the model' }))
  }

  Scenario('the two paths are saved together', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I set the program of the sandboxed model to {string} and its model file to {string}', setPaths)
    Then(
      'the sandboxed model {string} is saved with the program {string} and the model file {string}',
      async (_ctx, id: string, program: string, model: string) => {
        await waitFor(() => {
          expect(backend.state.saved).toEqual([[id, program, model]])
        })
      },
    )
  })

  Scenario('a refused path is shown from its code and nothing is kept', ({ Given, When, And, Then }) => {
    Given('the backend refuses the paths with the code {string}', (_ctx, code: string) => {
      backend.state.refusal = code
    })
    When('I open the section {string}', openSection)
    And('I set the program of the sandboxed model to {string} and its model file to {string}', setPaths)
    Then('the error {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
      expect(backend.state.saved).toEqual([])
    })
  })

  Scenario('LM Studio and Ollama are labelled as not sandboxed', ({ When, Then, And }) => {
    When('I open the section {string}', openSection)
    Then('the card {string} is labelled {string}', async (_ctx, title: string, label: string) => {
      const c = await waitFor(() => card(title))
      expect(within(c).getByText(label)).toBeVisible()
    })
    And('the card {string} is labelled {string}', (_ctx, title: string, label: string) => {
      expect(within(card(title)).getByText(label)).toBeVisible()
    })
    And('the card {string} is not labelled {string}', (_ctx, title: string, label: string) => {
      expect(within(card(title)).queryByText(label)).toBeNull()
    })
  })
})
