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
  sandboxed: boolean
}

const backend = vi.hoisted(() => {
  const state = {
    models: [] as Entry[],
    current: null as Entry | null,
    switched: [] as string[],
    defaults: [] as string[],
  }
  return {
    state,
    models: {
      List: () => Promise.resolve(state.models),
      Selection: () => Promise.resolve(state.current),
      SetModel: (id: string, provider: string, model: string) => {
        state.switched.push(`${id} ${provider} ${model}`)
        return Promise.resolve()
      },
      Usage: () => Promise.resolve({ tokens: 0, cost: 0, currency: 'EUR', unpriced: 0 }),
    },
    settings: {
      SaveDefaultModel: (name: string) => {
        state.defaults.push(name)
        return Promise.resolve()
      },
    },
  }
})
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)

const feature = await loadFeature('./sandboxed-model.feature')

const header = <ModelHeader conversationId="c1" createConversation={() => Promise.resolve('c1')} />
const SANDBOXED_TAG = 'Sandboxed · no connection of its own'

const use = (model: string) => {
  backend.state.current = backend.state.models.find((m) => m.model === model) ?? null
}
const openSelector = async () => {
  await userEvent.click(await screen.findByRole('button', { name: /^Model:/ }))
}
const choose = async (model: string) => {
  await openSelector()
  await userEvent.click(await screen.findByRole('option', { name: new RegExp(`^${model.replace('.', '\\.')}`) }))
}
const groupOffers = async (_ctx: unknown, heading: string, model: string) => {
  const group = (await screen.findByText(heading)).closest('[cmdk-group]')
  if (!(group instanceof HTMLElement)) {
    throw new Error(`no group "${heading}"`)
  }
  expect(within(group).getByRole('option', { name: new RegExp(`^${model.replace('.', '\\.')}`) })).toBeVisible()
}
const switchedTo = async (_ctx: unknown, provider: string, model: string) => {
  await waitFor(() => {
    expect(backend.state.switched).toEqual([`c1 ${provider} ${model}`])
  })
}
const notSwitched = async () => {
  // The confirmation is up: give a wrong implementation time to switch anyway.
  await screen.findByRole('dialog')
  expect(backend.state.switched).toEqual([])
}
const selectorShows = async (_ctx: unknown, model: string, tag: string) => {
  const button = await screen.findByRole('button', { name: new RegExp(`^(Model|Modèle) ?: ${model.replace('.', '\\.')}`) })
  expect(within(button).getByText(tag)).toBeVisible()
}

describeFeature(feature, ({ Background, Scenario, ScenarioOutline, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.switched = []
    backend.state.defaults = []
  })

  Background(({ Given }) => {
    Given(
      'the models of the sandboxed provider, LM Studio, Ollama, Anthropic, OpenAI and OpenRouter',
      () => {
        const entry = (provider: string, model: string, local: boolean, sandboxed = false): Entry => ({
          provider,
          model,
          local,
          sandboxed,
        })
        backend.state.models = [
          entry('sandboxed', 'qwen3.gguf', true, true),
          entry('lmstudio', 'qwen3-32b', true),
          entry('ollama', 'llama3.2', true),
          entry('anthropic', 'claude-sonnet-5-5', false),
          entry('openai', 'gpt-5', false),
          entry('openrouter', 'deepseek-chat', false),
        ]
      },
    )
  })

  Scenario('the sandboxed model is offered under its file name and does not change the default', ({ Given, When, Then, And }) => {
    Given('the conversation uses {string}', (_ctx, model: string) => {
      use(model)
      render(header)
    })
    When('I open the model selector', openSelector)
    Then('the group {string} offers {string}', groupOffers)
    When('I choose {string} in the model selector', async (_ctx, model: string) => {
      await userEvent.click(await screen.findByRole('option', { name: new RegExp(`^${model.replace('.', '\\.')}`) }))
    })
    Then('the conversation is switched to {string} / {string}', switchedTo)
    And('the default model is not changed', () => {
      expect(backend.state.defaults).toEqual([])
    })
  })

  ScenarioOutline('the marker of the sandboxed model is neither Local nor Remote', ({ Given, When, Then, And }, variables) => {
    Given('the conversation uses {string}', (_ctx, model: string) => {
      use(model)
    })
    When('the header is shown in "<locale>"', () => {
      const locale = String(variables['locale'])
      if (!isLocale(locale)) {
        throw new Error(locale)
      }
      renderInLocale(header, locale)
    })
    Then('the selector shows {string} with the tag "<tag>"', async (_ctx, model: string) => {
      await selectorShows(undefined, model, String(variables['tag']))
    })
    And(
      'the tag does not say "<local>", "<remote>" or that nothing leaves the machine',
      () => {
        const tag = String(variables['tag'])
        expect(tag).not.toContain(String(variables['local']))
        expect(tag).not.toContain(String(variables['remote']))
        expect(tag).not.toMatch(/nothing leaves|rien ne sort/i)
        expect(screen.queryByText(String(variables['remote']))).toBeNull()
      },
    )
  })

  Scenario('LM Studio and Ollama are labelled as not sandboxed in the selector', ({ Given, When, Then, And }) => {
    Given('the conversation uses {string}', (_ctx, model: string) => {
      use(model)
      render(header)
    })
    When('I open the model selector', openSelector)
    Then('the group {string} offers {string}', groupOffers)
    And('the group {string} offers {string}', groupOffers)
    And('no model other than {string} carries the sandboxed marker', async (_ctx, model: string) => {
      const options = await screen.findAllByRole('option')
      const marked = options.filter((o) => within(o).queryByText(SANDBOXED_TAG) !== null)
      expect(marked).toHaveLength(1)
      expect(marked[0]).toHaveTextContent(model)
    })
  })

  ScenarioOutline('leaving the sandboxed model for a remote one asks for confirmation', ({ Given, When, Then, And }, variables) => {
    Given('the conversation uses {string}', (_ctx, model: string) => {
      use(model)
      render(header)
    })
    When('I choose "<model>" in the model selector', () => choose(String(variables['model'])))
    Then('a confirmation asks to send this conversation to "<provider>"', async () => {
      const dialog = await screen.findByRole('dialog', { name: 'Send this conversation to a remote model?' })
      expect(dialog).toHaveTextContent(String(variables['provider']))
      expect(
        within(dialog).getByRole('button', { name: `Send to ${String(variables['provider'])}` }),
      ).toBeVisible()
    })
    And('the conversation is not switched', notSwitched)
  })

  Scenario('confirming sends the conversation to the remote model, once', ({ Given, And, When, Then }) => {
    Given('the conversation uses {string}', (_ctx, model: string) => {
      use(model)
      render(header)
    })
    And('I chose {string} in the model selector', (_ctx, model: string) => choose(model))
    When('I confirm sending the conversation to {string}', async (_ctx, provider: string) => {
      await userEvent.click(await screen.findByRole('button', { name: `Send to ${provider}` }))
    })
    Then('the conversation is switched to {string} / {string}', switchedTo)
    And('no other confirmation is asked', () => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
  })

  Scenario('cancelling keeps the sandboxed model', ({ Given, And, When, Then }) => {
    Given('the conversation uses {string}', (_ctx, model: string) => {
      use(model)
      render(header)
    })
    And('I chose {string} in the model selector', (_ctx, model: string) => choose(model))
    When('I cancel the confirmation', async () => {
      const dialog = await screen.findByRole('dialog', { name: 'Send this conversation to a remote model?' })
      await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    })
    Then('the conversation is not switched', async () => {
      await waitFor(() => {
        expect(screen.queryByRole('dialog')).toBeNull()
      })
      expect(backend.state.switched).toEqual([])
    })
    And('the selector shows {string} with the tag {string}', selectorShows)
  })

  ScenarioOutline('leaving the sandboxed model for a local one needs no confirmation', ({ Given, When, Then, And }, variables) => {
    Given('the conversation uses {string}', (_ctx, model: string) => {
      use(model)
      render(header)
    })
    When('I choose "<model>" in the model selector', () => choose(String(variables['model'])))
    Then('the conversation is switched to "<provider>" / "<model>"', () =>
      switchedTo(undefined, String(variables['provider']), String(variables['model'])),
    )
    And('no confirmation is asked', () => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
  })
})
