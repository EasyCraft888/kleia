import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { changeLanguage, resolveLanguage, systemLanguages } from '@/shared/i18n'
import { SettingsView } from './components/SettingsView'

/**
 * The binding this feature assumes (E39-4), on the settings service:
 * DraftSubAgent(description) resolves to the draft profile, as the backend
 * cleaned it ({ name, description, tools, model, prompt }, an empty model
 * being the conversation's), or rejects with a coded error. It saves
 * nothing: CreateSubAgent(profile) does, from "Save the agent" (E39-3).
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
    draft: (): Promise<unknown> => Promise.reject(new Error('no draft scripted')),
  }
  return {
    state,
    settings: {
      Get: () => Promise.resolve(state.view),
      SaveSubAgents: () => Promise.resolve(),
      SetSubAgentEnabled: () => Promise.resolve(),
      DraftSubAgent: (description: string) => {
        state.calls.push(['draft', description])
        return state.draft()
      },
      CreateSubAgent: (profile: unknown) => {
        state.calls.push(['create', profile])
        return Promise.resolve()
      },
      UpdateSubAgent: () => Promise.resolve(),
      DeleteSubAgent: () => Promise.resolve(),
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

const feature = await loadFeature('./agent-draft.feature')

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
const HELP = 'Write with help'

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
        backend.state.draft = () => Promise.reject(new Error('no draft scripted'))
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

  const textbox = (name: string) => screen.getByRole('textbox', { name })
  const modelPicker = () => screen.getByRole('combobox', { name: 'Model' })
  const helpDialog = () => screen.findByRole('dialog', { name: HELP })

  const openNewAgent = async (section: string) => {
    render(<SettingsView />)
    const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
    await userEvent.click(within(nav).getByRole('button', { name: section }))
    await screen.findByRole('heading', { level: 2, name: section })
    await userEvent.click(screen.getByRole('button', { name: 'New agent' }))
  }
  /** Opens "Write with help" in the editor and types the description. */
  const describeWithHelp = async (description: string) => {
    await userEvent.click(screen.getByRole('button', { name: HELP }))
    const dialog = await helpDialog()
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'Describe the agent' }), description)
    return dialog
  }
  const draftWithHelp = async (_ctx: unknown, section: string, description: string) => {
    await openNewAgent(section)
    const dialog = await describeWithHelp(description)
    await userEvent.click(within(dialog).getByRole('button', { name: 'Draft' }))
  }
  /** The editor's fields, once the dialog is closed. */
  const editorHolds = async (p: Profile) => {
    await waitFor(() => {
      expect(textbox('Name')).toHaveValue(p.name)
    })
    expect(textbox('Description')).toHaveValue(p.description)
    const offered = (backend.state.view['subAgents'] as { tools: { name: string }[] }).tools.map((t) => t.name)
    for (const tool of offered) {
      const box = screen.getByRole('checkbox', { name: tool })
      if (p.tools.includes(tool)) {
        expect(box).toBeChecked()
      } else {
        expect(box).not.toBeChecked()
      }
    }
    expect(modelPicker()).toHaveTextContent(p.model === '' ? CONVERSATION_MODEL : p.model)
    expect(textbox('Instructions')).toHaveValue(p.prompt)
  }
  const nothingSaved = () => {
    expect(calls('create')).toEqual([])
  }

  Scenario('a draft written with help fills the editor, and nothing is saved', ({ Given, When, Then, And }) => {
    Given('the backend drafts the agent:', (_ctx, table: ProfileRow[]) => {
      const draft = profileOf(onlyRow(table))
      backend.state.draft = () => Promise.resolve(draft)
    })
    When('I draft with help, in a new agent of the section {string}, the agent described as {string}', draftWithHelp)
    Then('the backend is asked for a draft of {string}', async (_ctx, description: string) => {
      await waitFor(() => {
        expect(calls('draft')).toEqual([description])
      })
    })
    And('the editor holds the agent:', async (_ctx, table: ProfileRow[]) => {
      await editorHolds(profileOf(onlyRow(table)))
    })
    And('no agent is saved yet', nothingSaved)
  })

  Scenario('the draft, reviewed by the user, is saved only by "Save the agent"', ({ Given, And, When, Then }) => {
    Given('the backend drafts the agent:', (_ctx, table: ProfileRow[]) => {
      const draft = profileOf(onlyRow(table))
      backend.state.draft = () => Promise.resolve(draft)
    })
    And(
      'I drafted with help, in a new agent of the section {string}, the agent described as {string}',
      async (ctx, section: string, description: string) => {
        await draftWithHelp(ctx, section, description)
        await waitFor(() => {
          expect(textbox('Name')).not.toHaveValue('')
        })
        nothingSaved()
      },
    )
    And('I changed the description in the editor to {string}', async (_ctx, description: string) => {
      await userEvent.clear(textbox('Description'))
      await userEvent.type(textbox('Description'), description)
    })
    When('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('the new agent is saved as:', async (_ctx, table: ProfileRow[]) => {
      await waitFor(() => {
        expect(calls('create')).toEqual([profileOf(onlyRow(table))])
      })
    })
  })

  Scenario('while the draft is being written, the dialog shows it is busy', ({ Given, When, Then, And }) => {
    Given('the backend is still writing the draft', () => {
      backend.state.draft = () => new Promise(() => undefined)
    })
    When('I draft with help, in a new agent of the section {string}, the agent described as {string}', draftWithHelp)
    Then('the dialog {string} shows the button {string}, disabled', async (_ctx, title: string, label: string) => {
      const dialog = await screen.findByRole('dialog', { name: title })
      expect(await within(dialog).findByRole('button', { name: label })).toBeDisabled()
      expect(within(dialog).queryByRole('button', { name: 'Draft' })).toBeNull()
    })
    And('no agent is saved yet', nothingSaved)
  })

  Scenario('a refused draft shows its message from the error code', ({ Given, When, Then, And }) => {
    Given('the backend refuses to draft with the code {string}', (_ctx, code: string) => {
      backend.state.draft = () => Promise.reject(new Error(code, { cause: { code, params: {} } }))
    })
    When('I draft with help, in a new agent of the section {string}, the agent described as {string}', draftWithHelp)
    Then('the error {string} is shown', async (_ctx, text: string) => {
      await waitFor(() => {
        expect(screen.getAllByRole('alert').some((a) => a.textContent.includes(text))).toBe(true)
      })
    })
    And('no agent is saved yet', nothingSaved)
  })

  Scenario('Cancel closes the dialog and leaves the editor as it was', ({ Given, When, Then, And }) => {
    Given(
      'I typed the name {string} in a new agent of the section {string}',
      async (_ctx, name: string, section: string) => {
        await openNewAgent(section)
        await userEvent.type(textbox('Name'), name)
      },
    )
    When('I describe with help the agent as {string}, then cancel', async (_ctx, description: string) => {
      const dialog = await describeWithHelp(description)
      await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
      await waitFor(() => {
        expect(screen.queryByRole('dialog', { name: HELP })).toBeNull()
      })
    })
    Then('the backend is not asked for a draft', () => {
      expect(calls('draft')).toEqual([])
    })
    And('the editor holds the agent:', async (_ctx, table: ProfileRow[]) => {
      await editorHolds(profileOf(onlyRow(table)))
    })
  })
})
