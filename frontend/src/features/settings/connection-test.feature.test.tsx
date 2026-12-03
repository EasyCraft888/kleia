import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ErrorLinksProvider } from '@/shared/errors'
import { renderInLocale } from '@/shared/i18n/testing'
import { Toaster } from '@/shared/ui/sonner'
import { SettingsView } from './components/SettingsView'

// The connection test of a model provider (F1-4) on the settings screen,
// over a fake of the SettingsService: a test answers what the scenario
// planned, records its result into the settings the fake returns, and
// waits until a step lets it answer.

interface FakeTest {
  ok: boolean
  testedAt: string
  models: string[]
  error?: { code: string; params: Record<string, string> }
}

interface FakeProvider {
  id: string
  kind: string
  baseUrl?: string
  local: boolean
  models: string[]
  configured: boolean
  keyRequired: boolean
  keyMasked?: string
  lastTest?: FakeTest
}

/** Every test of these scenarios runs at 10:42, local time. */
const TESTED_AT = new Date(2026, 11, 3, 10, 42).toISOString()

const backend = vi.hoisted(() => {
  const state = {
    providers: [] as FakeProvider[],
    next: {} as Record<string, FakeTest>,
    calls: [] as unknown[][],
    // The tests waiting for a step to let them answer.
    pending: [] as (() => void)[],
  }
  const provider = (id: string) => {
    const found = state.providers.find((p) => p.id === id)
    if (found === undefined) throw new Error(`no provider ${id}`)
    return found
  }
  const result = (id: string): FakeTest => state.next[id] ?? { ok: true, testedAt: '', models: [] }
  return {
    state,
    provider,
    settings: {
      Get: () =>
        Promise.resolve(
          structuredClone({
            providers: state.providers,
            defaultModel: '',
            permissions: [],
            allowedFolders: [],
            notifications: { native: true, sources: {} },
            budget: { monthlyLimit: 0, currency: 'EUR' },
            subAgents: { maxParallel: 3 },
            language: '',
            explainCommands: true,
            safeMode: false,
          }),
        ),
      Modules: () => Promise.resolve([]),
      TestProvider: async (id: string) => {
        state.calls.push(['test', id])
        await new Promise<void>((resolve) => state.pending.push(resolve))
        const test = result(id)
        provider(id).lastTest = test
        return test
      },
      SaveProviderKey: (id: string, key: string) => {
        state.calls.push(['saveKey', id, key])
        const saved = provider(id)
        saved.configured = true
        saved.keyMasked = `${key.slice(0, 8)}••••${key.slice(-4)}`
        saved.lastTest = result(id)
        return Promise.resolve(saved.lastTest)
      },
      RemoveProviderKey: (id: string) => {
        state.calls.push(['removeKey', id])
        const removed = provider(id)
        delete removed.keyMasked
        delete removed.lastTest
        return Promise.resolve()
      },
      SaveProviderModels: () => Promise.resolve(),
      SaveProviderURL: () => Promise.resolve(),
      SaveDefaultModel: () => Promise.resolve(),
    },
    models: { List: () => Promise.resolve([]) },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)

const feature = await loadFeature('./connection-test.feature')

const list = (text: string) => text.split(',').map((model) => model.trim())
const calls = (name: string) => backend.state.calls.filter(([call]) => call === name).map(([, ...args]) => args)
const card = (name: string) => screen.getByRole('region', { name })

// The app gives the error messages their links to the settings (App.tsx).
const openedSettings: string[] = []

const open = async (language: 'en' | 'fr') => {
  renderInLocale(
    <ErrorLinksProvider value={{ openSettings: (section) => openedSettings.push(section) }}>
      <SettingsView initialSection="providers" />
      <Toaster />
    </ErrorLinksProvider>,
    language,
  )
  await screen.findByRole('region', { name: 'Anthropic' })
}

/** Lets the tests waiting for an answer answer. */
const answer = async () => {
  await waitFor(() => {
    expect(backend.state.pending.length).toBeGreaterThan(0)
  })
  for (const resolve of backend.state.pending.splice(0)) {
    resolve()
  }
}

const lists = (_ctx: unknown, id: string, models: string) => {
  backend.state.next[id] = { ok: true, testedAt: TESTED_AT, models: list(models) }
}
const fails = (_ctx: unknown, id: string, code: string) => {
  backend.state.next[id] = { ok: false, testedAt: TESTED_AT, models: [], error: { code, params: { provider: id } } }
}
const listed = (_ctx: unknown, id: string, models: string) => {
  backend.provider(id).lastTest = { ok: true, testedAt: TESTED_AT, models: list(models) }
}
const shows = async (_ctx: unknown, name: string, status: string, time: string, cause: string) => {
  await answer()
  await waitFor(() => {
    expect(within(card(name)).getByText(status)).toBeVisible()
  })
  expect(within(card(name)).getByText(time)).toBeVisible()
  expect(within(card(name)).getByText(cause)).toBeVisible()
}
const testedOnce = (_ctx: unknown, id: string) => {
  expect(calls('test')).toEqual([[id]])
}
const saveKey = async (_ctx: unknown, key: string, name: string) => {
  await userEvent.type(within(card(name)).getByLabelText(`API key of ${name}`), key)
  await userEvent.click(within(card(name)).getByRole('button', { name: 'Save to keychain' }))
}
const keySaved = async (_ctx: unknown, key: string, id: string) => {
  await waitFor(() => {
    expect(calls('saveKey')).toEqual([[id, key]])
  })
}
const notified = async (_ctx: unknown, text: string) => {
  expect(await screen.findByText(text)).toBeVisible()
}
const inDialog = async (_ctx: unknown, button: string, title: string, opener: string, name: string) => {
  await userEvent.click(within(card(name)).getByRole('button', { name: opener }))
  const dialog = await screen.findByRole('alertdialog', { name: title })
  await userEvent.click(within(dialog).getByRole('button', { name: button }))
}

describeFeature(feature, ({ Background, Scenario, ScenarioOutline }) => {
  Background(({ Given }) => {
    Given('the settings with the Anthropic key {string}, never tested', (_ctx, masked: string) => {
      backend.state.next = {}
      backend.state.calls = []
      backend.state.pending = []
      openedSettings.length = 0
      backend.state.providers = [
        {
          id: 'anthropic',
          kind: 'anthropic',
          local: false,
          models: [],
          configured: true,
          keyRequired: true,
          keyMasked: masked,
        },
        {
          id: 'openai',
          kind: 'openai',
          baseUrl: 'https://api.openai.com/v1',
          local: false,
          models: [],
          configured: false,
          keyRequired: true,
        },
      ]
    })
  })

  ScenarioOutline('a provider never tested is tested when its card opens', ({ Given, When, Then, And }, variables) => {
    const value = (name: string) => String(variables[name])
    Given('the test of "anthropic" lists "<models>"', () => {
      lists(undefined, 'anthropic', value('models'))
    })
    When('I open the providers and models in "<language>"', async () => {
      await open(value('language') === 'fr' ? 'fr' : 'en')
    })
    Then('the card "Anthropic" shows "<testing>" until the test answers, then "<status>" and "<result>"', async () => {
      expect(await within(card('Anthropic')).findByText(value('testing'))).toBeVisible()
      await answer()
      await waitFor(() => {
        expect(within(card('Anthropic')).getByText(value('status'))).toBeVisible()
      })
      expect(within(card('Anthropic')).getByText(value('result'))).toBeVisible()
    })
    And('the card "Anthropic" never says "Connected"', () => {
      expect(within(card('Anthropic')).queryByText(/connected/i)).toBeNull()
    })
    And('the settings service tested "anthropic" once', () => {
      testedOnce(undefined, 'anthropic')
    })
  })

  Scenario('a failed test says why, without a link to the settings the user is in', ({ Given, When, Then, And }) => {
    Given('the test of {string} fails with {string}', fails)
    When('I open the providers and models in {string}', async () => {
      await open('en')
    })
    Then('the card {string} shows {string}, {string} and {string}', shows)
    And('the card {string} offers no link {string}', (_ctx, name: string, link: string) => {
      expect(within(card(name)).queryByRole('button', { name: link })).toBeNull()
    })
  })

  Scenario('the Test button tests the provider again', ({ Given, And, When, Then }) => {
    Given('the last test of {string} listed {string}', listed)
    And('the test of {string} fails with {string}', fails)
    When('I click {string} in the card {string}', async (_ctx, button: string, name: string) => {
      await open('en')
      await userEvent.click(within(card(name)).getByRole('button', { name: button }))
    })
    Then('the card {string} shows {string}, {string} and {string}', shows)
    And('the settings service tested {string} once', testedOnce)
  })

  Scenario('saving a key the provider accepts confirms the save', ({ Given, When, Then, And }) => {
    Given('the test of {string} lists {string}', lists)
    When('I save the key {string} for {string}', async (ctx, key: string, name: string) => {
      await open('en')
      await saveKey(ctx, key, name)
    })
    Then('the key {string} is saved for {string}', keySaved)
    And('a notification says {string}', notified)
  })

  Scenario('saving a key the provider refuses says the test failed', ({ Given, When, Then, And }) => {
    Given('the test of {string} fails with {string}', fails)
    When('I save the key {string} for {string}', async (ctx, key: string, name: string) => {
      await open('en')
      await saveKey(ctx, key, name)
    })
    Then('the key {string} is saved for {string}', keySaved)
    And('a notification says {string}', notified)
  })

  Scenario('cancelling the removal of a key keeps it', ({ Given, When, Then, And }) => {
    Given('the last test of {string} listed {string}', listed)
    When(
      'I click {string} in the dialog {string} opened by {string} in the card {string}',
      async (ctx, button: string, title: string, opener: string, name: string) => {
        await open('en')
        await inDialog(ctx, button, title, opener, name)
      },
    )
    Then('no key is removed', async () => {
      await waitFor(() => {
        expect(screen.queryByRole('alertdialog')).toBeNull()
      })
      expect(calls('removeKey')).toEqual([])
    })
    And('the card {string} shows {string}', (_ctx, name: string, text: string) => {
      expect(within(card(name)).getByText(text)).toBeVisible()
    })
  })

  Scenario('confirming the removal of a key removes it', ({ Given, When, Then, And }) => {
    Given('the last test of {string} listed {string}', listed)
    When(
      'I click {string} in the dialog {string} opened by {string} in the card {string}',
      async (ctx, button: string, title: string, opener: string, name: string) => {
        await open('en')
        await inDialog(ctx, button, title, opener, name)
      },
    )
    Then('the key of {string} is removed once', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(calls('removeKey')).toEqual([[id]])
      })
    })
    And('the card {string} shows its API key field', async (_ctx, name: string) => {
      expect(await within(card(name)).findByLabelText(`API key of ${name}`)).toBeVisible()
    })
  })
})
