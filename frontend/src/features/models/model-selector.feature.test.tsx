import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { ModelHeader } from './components/ModelHeader'

interface Entry {
  provider: string
  model: string
  local: boolean
}

const backend = vi.hoisted(() => {
  const state = {
    models: [] as Entry[],
    current: null as Entry | null,
    usage: { tokens: 0, cost: 0, currency: 'EUR', unpriced: 0 },
    switched: [] as string[],
  }
  return {
    state,
    service: {
      List: () => Promise.resolve(state.models),
      Selection: () => Promise.resolve(state.current),
      SetModel: (id: string, provider: string, model: string) => {
        state.switched.push(`${id} ${provider} ${model}`)
        return Promise.resolve()
      },
      Usage: () => Promise.resolve(state.usage),
    },
  }
})
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.service)

const feature = await loadFeature('./model-selector.feature')

const header = <ModelHeader conversationId="c1" createConversation={() => Promise.resolve('c1')} />
const use = (model: string) => {
  backend.state.current = backend.state.models.find((m) => m.model === model) ?? null
}
const selectorShows = async (model: string, tag: string) => {
  const button = await screen.findByRole('button', { name: new RegExp(`^Model: ${model}`) })
  expect(within(button).getByText(model)).toBeVisible()
  expect(within(button).getByText(tag)).toBeVisible()
}

describeFeature(feature, ({ Background, Scenario, ScenarioOutline }) => {
  Background(({ Given }) => {
    Given(
      'the remote model {string} and the local model {string}',
      (_ctx, remote: string, local: string) => {
        const entry = (id: string, isLocal: boolean): Entry => {
          const [provider = '', model = ''] = id.split('/')
          return { provider, model, local: isLocal }
        }
        backend.state.models = [entry(remote, false), entry(local, true)]
        backend.state.switched.length = 0
        backend.state.usage = { tokens: 0, cost: 0, currency: 'EUR', unpriced: 0 }
      },
    )
  })

  Scenario('change the model of a conversation', ({ Given, When, Then, And }) => {
    Given('the conversation uses {string}', (_ctx, model: string) => {
      use(model)
      render(header)
    })
    When('I choose {string} in the model selector', async (_ctx, model: string) => {
      await userEvent.click(await screen.findByRole('button', { name: /^Model:/ }))
      await userEvent.click(await screen.findByRole('option', { name: new RegExp(`^${model}`) }))
    })
    Then('the conversation is switched to {string} / {string}', async (_ctx, provider: string, model: string) => {
      await waitFor(() => {
        expect(backend.state.switched).toEqual([`c1 ${provider} ${model}`])
      })
    })
    And('the selector shows {string} with the tag {string}', (_ctx, model: string, tag: string) =>
      selectorShows(model, tag),
    )
  })

  Scenario('a remote model is tagged as such', ({ Given, Then }) => {
    Given('the conversation uses {string}', (_ctx, model: string) => {
      use(model)
      render(header)
    })
    Then('the selector shows {string} with the tag {string}', (_ctx, model: string, tag: string) =>
      selectorShows(model, tag),
    )
  })

  ScenarioOutline('the usage is formatted for the active locale', ({ Given, When, Then }, variables) => {
    Given('the conversation uses "claude-sonnet-5-5" and has used <tokens> tokens for <cost> EUR', () => {
      use('claude-sonnet-5-5')
      backend.state.usage = {
        tokens: Number(variables['tokens']),
        cost: Number(variables['cost']),
        currency: 'EUR',
        unpriced: 0,
      }
    })
    When('the header is shown in "<locale>"', () => {
      const locale = String(variables['locale'])
      if (!isLocale(locale)) {
        throw new Error(locale)
      }
      renderInLocale(header, locale)
    })
    Then('the usage reads "<tokensText>" and "<costText>"', async () => {
      const usage = await screen.findByRole('group', { name: /usage|Consommation/i })
      // Intl uses non-breaking spaces: compare with plain spaces.
      const text = () => usage.textContent.replace(/\s/g, ' ')
      await waitFor(() => {
        expect(text()).toContain(String(variables['tokensText']))
      })
      expect(text()).toContain(String(variables['costText']))
    })
  })
})
