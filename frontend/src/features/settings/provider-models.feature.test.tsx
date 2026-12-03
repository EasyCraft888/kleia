import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactElement } from 'react'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { testProvider, type ProviderView } from './api/settings'
import { ProvidersSection } from './components/ProvidersSection'

// The models are those the provider's last connection test listed (F1-4):
// TestProvider answers what the server of the scenario offers.
const backend = vi.hoisted(() => {
  const state = {
    offered: {} as Record<string, string[] | 'unreachable'>,
    asked: [] as string[],
  }
  return {
    state,
    settings: {
      TestProvider: (id: string) => {
        state.asked.push(id)
        const offer = state.offered[id]
        const testedAt = '2026-12-03T10:42:00Z'
        if (offer === 'unreachable') {
          return Promise.resolve({
            ok: false,
            testedAt,
            models: [],
            error: { code: 'model.unreachable', params: { provider: id } },
          })
        }
        return Promise.resolve({ ok: true, testedAt, models: offer ?? [] })
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)

const feature = await loadFeature('./provider-models.feature')

const list = (text: string) => text.split(',').map((m) => m.trim())

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let providers: ProviderView[] = []
  let saves: [string, string[]][] = []

  BeforeEachScenario(() => {
    backend.state.offered = {}
    backend.state.asked = []
    saves = []
    providers = [
      {
        id: 'anthropic',
        kind: 'anthropic',
        local: false,
        models: [],
        configured: true,
        keyRequired: true,
        keyMasked: 'sk-ant-••••7f3a',
      },
      {
        id: 'ollama',
        kind: 'openai',
        baseUrl: 'http://localhost:11434/v1',
        local: true,
        models: [],
        configured: true,
        keyRequired: false,
      },
    ]
  })

  const provider = (id: string) => {
    const p = providers.find((x) => x.id === id)
    if (p === undefined) throw new Error(`no provider ${id}`)
    return p
  }
  const offers = (_ctx: unknown, id: string, models: string) => {
    backend.state.offered[id] = list(models)
  }
  // The section over providers that hold their last test, as the settings
  // reload them after a test.
  let rerender: ((ui: ReactElement) => void) | undefined
  const section = (): ReactElement => (
    <ProvidersSection
      providers={structuredClone(providers)}
      models={[]}
      defaultModel=""
      onDefaultModel={() => undefined}
      onSaveKey={() => Promise.resolve(undefined)}
      onRemoveKey={() => Promise.resolve(true)}
      onTest={async (id) => {
        provider(id).lastTest = await testProvider(id)
        rerender?.(section())
        return true
      }}
      onSaveModels={(id, models) => {
        saves.push([id, models])
        return Promise.resolve(true)
      }}
      onSaveAddress={() => Promise.resolve(true)}
    />
  )
  const open = () => {
    rerender = renderInLocale(section(), 'en').rerender
  }
  const card = (name: string) => screen.getByRole('region', { name })
  const lists = async (_ctx: unknown, name: string, models: string) => {
    await waitFor(() => {
      const labels = within(card(name))
        .getAllByRole('checkbox')
        .map((c) => c.id.replace(/^model-[^-]+-/, ''))
      expect(labels).toEqual(list(models))
    })
  }
  const savedAs = (_ctx: unknown, id: string, models: string) => {
    expect(saves.at(-1)).toEqual([id, list(models)])
  }
  const shows = async (_ctx: unknown, name: string, text: string) => {
    expect(await within(card(name)).findByText(text)).toBeVisible()
  }

  Scenario('the models of the server are listed and a ticked one is saved', ({ Given, When, Then, And }) => {
    Given('the server of {string} offers {string}', offers)
    When('I open the providers and models', open)
    Then('the card {string} lists {string}', lists)
    And('there is no field to type a model name in {string}', (_ctx, name: string) => {
      const models = within(card(name)).getByRole('group', { name: 'Enabled models' })
      expect(within(models).queryByRole('textbox')).toBeNull()
    })
    When('I tick {string} in {string}', async (_ctx, model: string, name: string) => {
      await userEvent.click(within(card(name)).getByRole('checkbox', { name: model }))
    })
    Then('the models of {string} are saved as {string}', savedAs)
  })

  Scenario('a saved model the server no longer offers is flagged and can be unticked', ({ Given, And, When, Then }) => {
    Given('the server of {string} offers {string}', offers)
    And('{string} has the saved models {string}', (_ctx, id: string, models: string) => {
      provider(id).models = list(models)
    })
    When('I open the providers and models', open)
    Then('{string} is flagged {string} in {string}', async (_ctx, model: string, flag: string, name: string) => {
      const item = await waitFor(() => {
        const row = within(card(name)).getByRole('checkbox', { name: model }).closest('li')
        expect(row).not.toBeNull()
        return row as HTMLElement
      })
      expect(await within(item).findByText(flag)).toBeVisible()
    })
    When('I untick {string} in {string}', async (_ctx, model: string, name: string) => {
      await userEvent.click(within(card(name)).getByRole('checkbox', { name: model }))
    })
    Then('the models of {string} are saved as {string}', savedAs)
  })

  Scenario('a server out of reach says why and can be asked again', ({ Given, When, Then }) => {
    Given('the server of {string} is out of reach', (_ctx, id: string) => {
      backend.state.offered[id] = 'unreachable'
    })
    When('I open the providers and models', open)
    Then('the card {string} shows {string}', shows)
    Given('the server of {string} offers {string}', offers)
    When('I test {string} again', async (_ctx, name: string) => {
      await userEvent.click(within(card(name)).getByRole('button', { name: 'Test' }))
    })
    Then('the card {string} lists {string}', lists)
  })

  Scenario('a provider without a key is not asked', ({ Given, When, Then, And }) => {
    Given('{string} has no key', (_ctx, id: string) => {
      provider(id).keyMasked = ''
    })
    When('I open the providers and models', open)
    Then('the card {string} shows {string}', shows)
    And('the server of {string} was not asked', (_ctx, id: string) => {
      expect(backend.state.asked).not.toContain(id)
    })
  })
})
