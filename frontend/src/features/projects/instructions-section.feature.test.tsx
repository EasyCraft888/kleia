import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ProjectPage, SECTIONS } from './index'

// Kleia's side: the project (wails.ProjectService) and the models offered
// in the settings (wails.ModelService.List).
const backend = vi.hoisted(() => {
  const state = {
    instructions: '',
    provider: '',
    model: '',
    models: [] as { provider: string; model: string; local: boolean }[],
    calls: [] as string[],
  }
  return {
    state,
    // The Background, which sets the models, runs before BeforeEachScenario.
    reset() {
      state.instructions = ''
      state.provider = ''
      state.model = ''
      state.calls = []
    },
    projects: {
      Get: (id: string) =>
        Promise.resolve({
          id,
          name: 'Acme',
          archived: false,
          scope: '',
          folders: [],
          instructions: state.instructions,
          provider: state.provider,
          model: state.model,
          createdAt: '2026-11-27T09:00:00Z',
          updatedAt: '2026-11-27T09:00:00Z',
        }),
      SetInstructions: (id: string, text: string) => {
        state.calls.push(`instructions ${id} ${text}`)
        state.instructions = text
        return Promise.resolve()
      },
      SetModel: (id: string, provider: string, model: string) => {
        state.calls.push(`model ${id} ${provider} ${model}`)
        state.provider = provider
        state.model = model
        return Promise.resolve()
      },
    },
    models: {
      List: () =>
        Promise.resolve(
          state.models.map((m) => ({ ...m, capabilities: { reads: [], maxImageBytes: 0, maxImages: 0 } })),
        ),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.projects)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@wailsio/runtime')>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./instructions-section.feature')

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.reset()
    user = userEvent.setup()
  })

  const picker = () => screen.findByRole('combobox', { name: 'Model of the project' })
  const openSection = async () => {
    const section = SECTIONS.filter((s) => s.id === 'instructions')
    render(<ProjectPage projectId="p1" sections={section} />)
    expect(await screen.findByRole('region', { name: 'Instructions and model' })).toBeVisible()
  }
  const shows = async (_ctx: unknown, text: string) => {
    expect(await screen.findByText(text)).toBeVisible()
  }
  const modelSaved = async (_ctx: unknown, model: string) => {
    await waitFor(() => {
      expect(backend.state.calls.at(-1)).toBe(`model p1 ${model}`)
    })
  }

  Background(({ Given, And }) => {
    Given('the project "Acme"', () => undefined)
    And('the models {string} and {string} of Anthropic are offered', (_ctx, a: string, b: string) => {
      backend.state.models = [
        { provider: 'anthropic', model: a, local: false },
        { provider: 'anthropic', model: b, local: false },
      ]
    })
  })

  Scenario("write the project's instructions", ({ When, And, Then }) => {
    When('I open the Instructions and model section of the project', openSection)
    And("I type {string} as the project's instructions", async (_ctx, text: string) => {
      await user.type(screen.getByRole('textbox', { name: 'Instructions for this project' }), text)
    })
    And('I click {string}', async (_ctx, name: string) => {
      await user.click(screen.getByRole('button', { name }))
    })
    Then('the instructions of the project are saved as {string}', async (_ctx, text: string) => {
      await waitFor(() => {
        expect(backend.state.calls).toEqual([`instructions p1 ${text}`])
      })
    })
    And('the section shows {string}', shows)
  })

  Scenario("choose the project's model, then go back to the default", ({ When, Then }) => {
    When('I open the Instructions and model section of the project', openSection)
    Then(
      'the project model picker offers {string}, {string} and {string}',
      async (_ctx: unknown, ...names: string[]) => {
        await waitFor(async () => {
          expect(
            within(await picker())
              .getAllByRole('option')
              .map((o) => o.textContent),
          ).toEqual(names)
        })
      },
    )
    When('I pick the project model {string}', async (_ctx, name: string) => {
      await user.selectOptions(await picker(), name)
    })
    Then('the model of the project is saved as {string}', modelSaved)
    When('I pick the project model "Use the default model"', async () => {
      await waitFor(async () => {
        expect(await picker()).toHaveValue('anthropic/claude-opus-5-5')
      })
      await user.selectOptions(await picker(), 'Use the default model')
    })
    Then('the model of the project is saved as " "', async () => {
      await modelSaved(undefined, ' ')
    })
  })

  Scenario('a project model no longer offered is reported', ({ Given, When, Then, And }) => {
    Given("the project's model {string} of OpenAI is no longer offered", (_ctx, model: string) => {
      backend.state.provider = 'openai'
      backend.state.model = model
    })
    When('I open the Instructions and model section of the project', openSection)
    Then('the section shows {string}', shows)
    And('the project model picker shows {string}', async (_ctx, name: string) => {
      await waitFor(async () => {
        const select = (await picker()) as HTMLSelectElement
        expect(select.selectedOptions[0]?.textContent).toBe(name)
      })
    })
  })
})
