import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { changeLanguage, resolveLanguage, systemLanguages } from '@/shared/i18n'
import { SettingsView } from './components/SettingsView'

/**
 * The bindings this feature assumes (E39-3), on the settings service:
 * - Get(): subAgents.agents lists the user's agents after the standard
 *   ones ({ name, description, standard: false, enabled, tools, model,
 *   prompt }, or { name, standard: false, enabled, error: { code, params } }
 *   for a file in error) and subAgents.tools the tools a sub-agent may get
 *   ({ name, description });
 * - CreateSubAgent(profile), UpdateSubAgent(name, profile),
 *   DeleteSubAgent(name), where a profile is { name, description, tools,
 *   model, prompt } and an empty model is the conversation's.
 * The models of the editor are the ones ModelService.List offers.
 */
interface Profile {
  name: string
  description: string
  tools: string[]
  model: string
  prompt: string
}

const backend = vi.hoisted(() => {
  const state = {
    view: {} as Record<string, unknown>,
    models: [] as unknown[],
    calls: [] as [string, unknown][],
    refuseCreate: undefined as { name: string; code: string } | undefined,
  }
  const agents = () => (state.view['subAgents'] as { agents: Record<string, unknown>[] }).agents
  return {
    state,
    settings: {
      Get: () => Promise.resolve(state.view),
      SaveSubAgents: () => Promise.resolve(),
      SetSubAgentEnabled: (name: string, enabled: boolean) => {
        state.calls.push(['enabled', [name, enabled]])
        return Promise.resolve()
      },
      CreateSubAgent: (profile: { name: string }) => {
        const refusal = state.refuseCreate
        if (refusal?.name === profile.name) {
          return Promise.reject(
            new Error(refusal.code, { cause: { code: refusal.code, params: { name: profile.name } } }),
          )
        }
        state.calls.push(['create', profile])
        agents().push({ ...profile, standard: false, enabled: true })
        return Promise.resolve()
      },
      UpdateSubAgent: (name: string, profile: unknown) => {
        state.calls.push(['update', [name, profile]])
        return Promise.resolve()
      },
      DeleteSubAgent: (name: string) => {
        state.calls.push(['delete', name])
        return Promise.resolve()
      },
      TestProvider: () => Promise.resolve({ ok: true, testedAt: '2026-12-03T10:42:00Z', models: [] }),
      Modules: () => Promise.resolve([]),
    },
    models: { List: () => Promise.resolve(state.models) },
    preferences: { Language: () => new Promise(() => undefined), SetLanguage: () => Promise.resolve() },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => backend.preferences)

const feature = await loadFeature('./user-agents.feature')

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, v]) => v)

/** A profile as the scenario writes it: tools as "a, b". */
type ProfileRow = Record<keyof Profile, string>
const profileOf = (row: ProfileRow): Profile => ({
  name: row.name,
  description: row.description,
  tools: row.tools === '' ? [] : row.tools.split(',').map((t) => t.trim()),
  model: row.model,
  prompt: row.prompt,
})
const onlyRow = <T,>(table: T[]): T => {
  const [row] = table
  if (row === undefined || table.length !== 1) {
    throw new Error('expected a table of one row')
  }
  return row
}

const CONVERSATION_MODEL = "The conversation's model"

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario, AfterEachScenario }) => {
  BeforeEachScenario(async () => {
    await changeLanguage('en')
  })
  AfterEachScenario(async () => {
    await changeLanguage(resolveLanguage('', systemLanguages()))
    vi.restoreAllMocks()
  })

  Background(({ Given, And }) => {
    Given(
      "the catalog's agents in the settings:",
      (_ctx, table: Record<'agent' | 'description' | 'standard' | 'enabled', string>[]) => {
        backend.state.calls = []
        backend.state.refuseCreate = undefined
        backend.state.view = {
          providers: [
            { id: 'anthropic', kind: 'anthropic', local: false, models: [], configured: true, keyRequired: true },
            { id: 'openai', kind: 'openai', local: false, models: [], configured: true, keyRequired: true },
          ],
          defaultModel: '',
          permissions: [],
          allowedFolders: [],
          notifications: { native: true, sources: {} },
          budget: { monthlyLimit: 0, currency: 'EUR' },
          subAgents: {
            maxParallel: 3,
            agents: table.map((row) => ({
              name: row.agent,
              description: row.description,
              standard: row.standard === 'yes',
              enabled: row.enabled === 'yes',
            })),
            tools: [],
          },
          language: '',
          safeMode: false,
        }
      },
    )
    And('the tools a sub-agent may get:', (_ctx, table: Record<'tool' | 'description', string>[]) => {
      ;(backend.state.view['subAgents'] as Record<string, unknown>)['tools'] = table.map((row) => ({
        name: row.tool,
        description: row.description,
      }))
    })
    And('the models offered are {string}', (_ctx, list: string) => {
      backend.state.models = list.split(', ').map((id) => {
        const [provider, model] = id.split('/')
        return { provider, model, local: false, capabilities: {} }
      })
    })
  })

  const subAgents = () => backend.state.view['subAgents'] as { agents: Record<string, unknown>[] }
  const theUsersAgent = (_ctx: unknown, table: ProfileRow[]) => {
    subAgents().agents.push({ ...profileOf(onlyRow(table)), standard: false, enabled: true })
  }

  const openSection = async (_ctx: unknown, name: string) => {
    render(<SettingsView />)
    const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
    await userEvent.click(within(nav).getByRole('button', { name }))
    await screen.findByRole('heading', { level: 2, name })
  }
  const openNewAgent = async (ctx: unknown, section: string) => {
    await openSection(ctx, section)
    await userEvent.click(screen.getByRole('button', { name: 'New agent' }))
  }
  const modelPicker = () => screen.getByRole('combobox', { name: 'Model' })
  const chooseModel = async (name: string) => {
    modelPicker().focus()
    await userEvent.keyboard('{Enter}')
    await userEvent.click(await screen.findByRole('option', { name }))
  }
  const textbox = (name: string) => screen.getByRole('textbox', { name })
  /** Fills the editor of an agent and saves it. */
  const fillAndSave = async (p: Profile) => {
    await userEvent.type(textbox('Name'), p.name)
    await userEvent.type(textbox('Description'), p.description)
    for (const tool of p.tools) {
      await userEvent.click(screen.getByRole('checkbox', { name: tool }))
    }
    await chooseModel(p.model === '' ? CONVERSATION_MODEL : p.model)
    await userEvent.type(textbox('Instructions'), p.prompt)
    await userEvent.click(screen.getByRole('button', { name: 'Save the agent' }))
  }
  const agentRow = (name: string) => {
    const list = screen.getByRole('list', { name: 'Agents' })
    const row = within(list)
      .getAllByRole('listitem')
      .find((item) => within(item).queryByText(name, { exact: true }) !== null)
    if (row === undefined) {
      throw new Error(`no row ${name} in the list Agents`)
    }
    return row
  }

  Scenario("a new agent written in the editor is saved and listed as the user's", ({ When, Then, And }) => {
    When('I create in the section {string} the agent:', async (ctx, section: string, table: ProfileRow[]) => {
      await openNewAgent(ctx, section)
      await fillAndSave(profileOf(onlyRow(table)))
    })
    Then('the new agent is saved as:', async (_ctx, table: ProfileRow[]) => {
      await waitFor(() => {
        expect(calls('create')).toEqual([profileOf(onlyRow(table))])
      })
    })
    And(
      'the list {string} shows the agent {string} marked {string}, its switch on',
      async (_ctx, list: string, name: string, mark: string) => {
        await waitFor(() => {
          expect(within(screen.getByRole('list', { name: list })).getByText(name)).toBeVisible()
        })
        const row = agentRow(name)
        expect(within(row).getByText(mark)).toBeVisible()
        expect(within(row).getByRole('switch', { name: `Enable the agent ${name}` })).toHaveAttribute(
          'aria-checked',
          'true',
        )
      },
    )
  })

  Scenario(
    "the editor offers only the tools a sub-agent may get, and the conversation's model first",
    ({ When, Then, And }) => {
      When('I open a new agent in the section {string}', openNewAgent)
      Then('the editor offers the tools:', (_ctx, table: Record<'tool' | 'description', string>[]) => {
        const offered = screen.getAllByRole('checkbox')
        expect(offered).toHaveLength(table.length)
        for (const row of table) {
          const box = screen.getByRole('checkbox', { name: row.tool })
          expect(box).not.toBeChecked()
          expect(screen.getByText(row.description)).toBeVisible()
        }
      })
      And('the editor offers the models {string}, {string} chosen', async (_ctx, list: string, chosen: string) => {
        expect(modelPicker()).toHaveTextContent(chosen)
        modelPicker().focus()
        await userEvent.keyboard('{Enter}')
        const options = (await screen.findAllByRole('option')).map((o) => o.textContent.trim())
        expect(options).toEqual(list.split(', '))
      })
    },
  )

  Scenario('the user edits their agent from its row', ({ Given, When, Then }) => {
    Given("the user's agent in the settings:", theUsersAgent)
    When(
      'I change the description of the agent {string} to {string}',
      async (ctx, name: string, description: string) => {
        await openSection(ctx, 'Sub-agents')
        await userEvent.click(screen.getByRole('button', { name: `Edit the agent ${name}` }))
        await userEvent.clear(textbox('Description'))
        await userEvent.type(textbox('Description'), description)
        await userEvent.click(screen.getByRole('button', { name: 'Save the agent' }))
      },
    )
    Then('the agent {string} is saved as:', async (_ctx, name: string, table: ProfileRow[]) => {
      await waitFor(() => {
        expect(calls('update')).toEqual([[name, profileOf(onlyRow(table))]])
      })
    })
  })

  Scenario('deleting an agent asks for a confirmation inside the application first', ({ Given, When, And, Then }) => {
    const browserConfirm = vi.fn(() => true)
    Given("the user's agent in the settings:", (ctx, table: ProfileRow[]) => {
      theUsersAgent(ctx, table)
      vi.spyOn(window, 'confirm').mockImplementation(browserConfirm)
    })
    When('I open the section {string}', openSection)
    And('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('a confirmation inside the application names {string}', async (_ctx, name: string) => {
      expect(await screen.findByRole('alertdialog')).toHaveTextContent(name)
      expect(browserConfirm).not.toHaveBeenCalled()
    })
    And('no agent is deleted yet', () => {
      expect(calls('delete')).toEqual([])
    })
    When('I confirm with {string}', async (_ctx, name: string) => {
      await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name }))
    })
    Then('the agent {string} is deleted', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(calls('delete')).toEqual([name])
      })
    })
  })

  Scenario(
    'an agent file in error shows its message; a standard agent can only be switched',
    ({ Given, When, Then, And }) => {
      Given("the user's agent file {string} in error with the code {string}", (_ctx, name: string, code: string) => {
        subAgents().agents.push({ name, description: '', standard: false, enabled: true, error: { code } })
      })
      When('I open the section {string}', openSection)
      Then(
        'the row {string} shows {string} with the buttons {string} and {string}',
        async (_ctx, name: string, message: string, edit: string, remove: string) => {
          await waitFor(() => {
            expect(agentRow(name)).toHaveTextContent(message)
          })
          const row = agentRow(name)
          expect(within(row).getByRole('button', { name: edit })).toBeVisible()
          expect(within(row).getByRole('button', { name: remove })).toBeVisible()
        },
      )
      And('the row {string} has its switch and no button to edit or delete it', (_ctx, name: string) => {
        const row = agentRow(name)
        expect(within(row).getByRole('switch', { name: `Enable the agent ${name}` })).toBeVisible()
        expect(within(row).queryAllByRole('button')).toEqual([])
      })
    },
  )

  Scenario('a save the backend refuses shows its message from the error code', ({ Given, When, Then }) => {
    Given(
      'the backend refuses to create the agent {string} with the code {string}',
      (_ctx, name: string, code: string) => {
        backend.state.refuseCreate = { name, code }
      },
    )
    When('I create in the section {string} the agent:', async (ctx, section: string, table: ProfileRow[]) => {
      await openNewAgent(ctx, section)
      await fillAndSave(profileOf(onlyRow(table)))
    })
    Then('the error {string} is shown', async (_ctx, text: string) => {
      const alerts = await screen.findAllByRole('alert')
      expect(alerts.some((a) => a.textContent.includes(text))).toBe(true)
    })
  })
})
