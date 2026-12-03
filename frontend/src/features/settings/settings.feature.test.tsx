import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { changeLanguage, resolveLanguage, systemLanguages } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { SettingsView } from './components/SettingsView'

const backend = vi.hoisted(() => {
  const state = {
    view: {} as Record<string, unknown>,
    saved: [] as [string, unknown][],
    refusePattern: '',
    refuseSubAgents: 0,
    refuseAgent: undefined as { name: string; code: string } | undefined,
    modules: [] as unknown[],
    moduleError: undefined as unknown,
  }
  const record =
    (name: string) =>
    (...args: unknown[]) => {
      state.saved.push([name, args.length === 1 ? args[0] : args])
      return Promise.resolve()
    }
  return {
    state,
    settings: {
      Get: () => Promise.resolve(state.view),
      SavePermissions: (rules: { pattern: string }[]) => {
        if (state.refusePattern !== '' && rules.some((r) => r.pattern === state.refusePattern)) {
          return Promise.reject(
            new Error('settings.invalid_pattern', {
              cause: { code: 'settings.invalid_pattern', params: { pattern: state.refusePattern } },
            }),
          )
        }
        return record('permissions')(rules)
      },
      SaveFolders: record('folders'),
      SaveNotifications: record('notifications'),
      SaveExplainCommands: record('explainCommands'),
      SaveBudget: record('budget'),
      SaveSubAgents: (view: { maxParallel: number }) => {
        if (state.refuseSubAgents !== 0 && view.maxParallel === state.refuseSubAgents) {
          return Promise.reject(
            new Error('settings.invalid_subagents', {
              cause: { code: 'settings.invalid_subagents', params: { max: '8' } },
            }),
          )
        }
        return record('subAgents')(view)
      },
      SetSubAgentEnabled: (name: string, enabled: boolean) => {
        const refusal = state.refuseAgent
        if (refusal?.name === name) {
          return Promise.reject(new Error(refusal.code, { cause: { code: refusal.code, params: { agent: name } } }))
        }
        return record('subAgentEnabled')(name, enabled)
      },
      SaveDefaultModel: record('defaultModel'),
      SaveProviderModels: record('providerModels'),
      SaveProviderKey: record('providerKey'),
      SaveProviderURL: record('providerURL'),
      TestProvider: () => Promise.resolve({ ok: true, testedAt: '2026-12-03T10:42:00Z', models: [] }),
      Modules: () => Promise.resolve(state.modules),
      SaveModuleConfig: () =>
        state.moduleError === undefined
          ? Promise.resolve()
          : Promise.reject(new Error('settings.invalid_config', { cause: state.moduleError })),
    },
    models: { List: () => Promise.resolve([]) },
    preferences: {
      Language: () => new Promise(() => undefined),
      SetLanguage: record('language'),
      SetShownLanguage: record('shownLanguage'),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => backend.preferences)

const feature = await loadFeature('./settings.feature')

const saved = (name: string) => backend.state.saved.filter(([n]) => n === name).map(([, v]) => v)

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario, AfterEachScenario }) => {
  // Choosing a language switches the application asynchronously.
  BeforeEachScenario(async () => {
    await changeLanguage('en')
  })
  AfterEachScenario(async () => {
    await changeLanguage(resolveLanguage('', systemLanguages()))
  })

  Background(({ Given }) => {
    Given(
      'the settings with the Anthropic key {string} and the rule {string} set to {string}',
      (_ctx, masked: string, pattern: string, level: string) => {
        backend.state.saved = []
        backend.state.refusePattern = ''
        backend.state.refuseSubAgents = 0
        backend.state.refuseAgent = undefined
        backend.state.modules = []
        backend.state.moduleError = undefined
        backend.state.view = {
          providers: [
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
            { id: 'openrouter', kind: 'openai', local: false, models: [], configured: false, keyRequired: true },
            {
              id: 'lmstudio',
              kind: 'openai',
              baseUrl: 'http://localhost:1234/v1',
              local: true,
              models: [],
              configured: false,
              keyRequired: false,
            },
            {
              id: 'ollama',
              kind: 'openai',
              baseUrl: 'http://localhost:11434/v1',
              local: true,
              models: [],
              configured: false,
              keyRequired: false,
            },
          ],
          defaultModel: '',
          permissions: [{ pattern, level }],
          allowedFolders: [],
          notifications: { native: true, sources: {} },
          budget: { monthlyLimit: 0, currency: 'EUR' },
          subAgents: { maxParallel: 3 },
          language: '',
          explainCommands: true,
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
  const card = (name: string) => screen.getByRole('region', { name })

  Scenario('a stored key is masked, a missing one can be saved to the keychain', ({ When, Then, And }) => {
    When('I open the section {string}', openSection)
    Then(
      'the provider {string} shows {string} and {string}',
      async (_ctx, name: string, key: string, place: string) => {
        const c = await waitFor(() => card(name))
        expect(within(c).getByText(key)).toBeVisible()
        expect(within(c).getByText(place)).toBeVisible()
      },
    )
    And('the provider {string} is {string}', (_ctx, name: string, state: string) => {
      expect(within(card(name)).getByText(state)).toBeVisible()
    })
    When('I save the key {string} for {string}', async (_ctx, key: string, name: string) => {
      await userEvent.type(within(card(name)).getByLabelText(`API key of ${name}`), key)
      await userEvent.click(within(card(name)).getByRole('button', { name: 'Save to keychain' }))
    })
    Then('the key of {string} is sent to the keychain', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(saved('providerKey')).toEqual([[id, 'sk-or-v1-secret']])
      })
    })
  })

  Scenario('override a provider address', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I set the address of {string} to {string}', async (_ctx, name: string, url: string) => {
      const input = within(card(name)).getByLabelText('Address')
      await userEvent.clear(input)
      await userEvent.type(input, url)
      await userEvent.click(within(card(name)).getByRole('button', { name: 'Save the address' }))
    })
    Then('the address of {string} is saved as {string}', async (_ctx, id: string, url: string) => {
      await waitFor(() => {
        expect(saved('providerURL')).toEqual([[id, url]])
      })
    })
  })

  Scenario('change the rule of a permission', ({ When, Then, And }) => {
    When('I open the section {string}', openSection)
    Then('the reminder {string} is shown', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
    })
    And('the rule {string} is listed under {string}', async (_ctx, pattern: string, group: string) => {
      const groupHeader = await screen.findByRole('columnheader', { name: group })
      const body = groupHeader.closest('tbody') as HTMLElement
      expect(within(body).getByText(pattern)).toBeVisible()
    })
    When('I set {string} to {string}', async (_ctx, pattern: string, level: string) => {
      const group = screen.getByRole('radiogroup', { name: `Rule ${pattern}` })
      await userEvent.click(within(group).getByRole('radio', { name: level }))
    })
    Then('the permissions are saved with {string} set to {string}', async (_ctx, pattern: string, level: string) => {
      await waitFor(() => {
        expect(saved('permissions')).toEqual([[{ pattern, level }]])
      })
    })
  })

  Scenario('an invalid pattern is refused with its code', ({ Given, When, And, Then }) => {
    Given('the backend refuses the pattern {string}', (_ctx, pattern: string) => {
      backend.state.refusePattern = pattern
    })
    When('I open the section {string}', openSection)
    And('I add the pattern {string}', async (_ctx, pattern: string) => {
      await userEvent.click(screen.getByRole('button', { name: 'Add a pattern' }))
      await userEvent.type(screen.getByRole('textbox', { name: /New pattern/ }), `${pattern}{Enter}`)
    })
    Then('the error {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(text)
    })
  })

  Scenario('the permissions say how a change reaches the open conversations', ({ When, Then }) => {
    When('I open the section {string}', openSection)
    Then('the notice {string} is shown', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
    })
  })

  Scenario('allow a folder', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I add the folder {string}', async (_ctx, path: string) => {
      await userEvent.type(screen.getByRole('textbox', { name: 'Folder path' }), `${path}{Enter}`)
    })
    Then('the folders are saved with {string}', async (_ctx, path: string) => {
      await waitFor(() => {
        expect(saved('folders')).toEqual([[path]])
      })
    })
  })

  Scenario('set the monthly budget', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I set the monthly budget to {int}', async (_ctx, n: number) => {
      await userEvent.type(screen.getByRole('spinbutton', { name: 'Monthly budget' }), String(n))
      await userEvent.click(screen.getByRole('button', { name: 'Save the budget' }))
    })
    Then('the budget is saved at {int} {string}', async (_ctx, n: number, currency: string) => {
      await waitFor(() => {
        expect(saved('budget')).toEqual([{ monthlyLimit: n, currency }])
      })
    })
  })

  Scenario('turn off system notifications', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I turn off {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('switch', { name }))
    })
    Then('the notifications are saved with system notifications off', async () => {
      await waitFor(() => {
        expect(saved('notifications')).toEqual([{ native: false, sources: {} }])
      })
    })
  })

  Scenario('choose the interface language', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I choose the language {string}', async (_ctx, name: string) => {
      const trigger = screen.getByRole('combobox', { name: 'Interface language' })
      trigger.focus()
      await userEvent.keyboard('{Enter}')
      await userEvent.click(await screen.findByRole('option', { name }))
    })
    Then('the language {string} is stored in the settings', async (_ctx, lang: string) => {
      await waitFor(() => {
        expect(saved('language')).toEqual([lang])
        expect(saved('shownLanguage')).toEqual([lang])
      })
    })
  })

  Scenario('turn off the summary of the commands to confirm', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I turn off {string}', async (_ctx, name: string) => {
      const toggle = screen.getByRole('switch', { name })
      expect(toggle).toBeChecked()
      await userEvent.click(toggle)
    })
    Then('the summary of the commands is saved off', async () => {
      await waitFor(() => {
        expect(saved('explainCommands')).toEqual([false])
      })
    })
  })

  Scenario('the settings are translated', ({ When, Then }) => {
    When('the settings are shown in {string}', () => {
      renderInLocale(<SettingsView />, 'fr')
    })
    Then('the navigation lists {string}, {string} and {string}', async (_ctx, a: string, b: string, c: string) => {
      const nav = await screen.findByRole('navigation', { name: 'Sections des réglages' })
      for (const name of [a, b, c]) {
        expect(within(nav).getByRole('button', { name })).toBeVisible()
      }
    })
  })

  Scenario('a module page is generated from its configuration schema', ({ Given, When, Then, And }) => {
    const row = (label: string) => {
      const el = screen.getByText(label, { selector: 'label' }).closest('.grid')
      if (!(el instanceof HTMLElement)) {
        throw new Error(label)
      }
      return el
    }
    Given(
      'the module {string} whose schema has a required "host" and a secret "token" stored in the keychain',
      (_ctx, id: string) => {
        backend.state.modules = [
          {
            id,
            schema: {
              type: 'object',
              required: ['host'],
              properties: {
                host: { type: 'string', title: 'Host' },
                token: { type: 'string', title: 'Token', format: 'password' },
              },
            },
            config: { host: 'x' },
            enabled: true,
            secrets: { '/token': true },
          },
        ]
      },
    )
    When('I open its settings page', async () => {
      render(<SettingsView initialSection="modules" />)
      await screen.findByText('Host', { selector: 'label' })
    })
    Then('the field {string} is typed {string}', (_ctx, label: string, hint: string) => {
      expect(row(label)).toHaveTextContent(hint)
    })
    And('the field {string} shows {string}', (_ctx, label: string, text: string) => {
      expect(row(label)).toHaveTextContent(text)
    })
    When(
      'the backend refuses the save with {string} on {string} with the limit {int}',
      (_ctx, keyword: string, path: string, limit: number) => {
        backend.state.moduleError = {
          code: 'settings.invalid_config',
          fields: [{ instancePath: path, keyword, params: { limit: String(limit) } }],
        }
      },
    )
    And('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('the error {string} is shown under {string}', async (_ctx, text: string, label: string) => {
      await waitFor(() => {
        expect(row(label)).toHaveTextContent(text)
      })
    })
  })

  const subAgentsAtOnce = () => screen.getByRole('spinbutton', { name: 'Sub-agents at once' })
  const setSubAgents = async (_ctx: unknown, n: number) => {
    await userEvent.clear(subAgentsAtOnce())
    await userEvent.type(subAgentsAtOnce(), String(n))
    await userEvent.click(screen.getByRole('button', { name: 'Save the sub-agents setting' }))
  }

  Scenario('choose how many sub-agents work at once', ({ When, Then }) => {
    When('I open the section {string}', openSection)
    Then('the number of sub-agents at once is {int}', (_ctx, n: number) => {
      expect(subAgentsAtOnce()).toHaveValue(n)
    })
    When('I set the number of sub-agents at once to {int}', setSubAgents)
    Then('the sub-agents setting is saved at {int}', async (_ctx, n: number) => {
      await waitFor(() => {
        expect(saved('subAgents')).toEqual([{ maxParallel: n }])
      })
    })
  })

  Scenario('a number of sub-agents at once out of range is refused with its message', ({ Given, When, And, Then }) => {
    Given('the backend refuses {int} sub-agents at once', (_ctx, n: number) => {
      backend.state.refuseSubAgents = n
    })
    When('I open the section {string}', openSection)
    And('I set the number of sub-agents at once to {int}', setSubAgents)
    Then('the error {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(text)
    })
  })

  /** An agent of the catalog as the backend sends it, and as the section shows it (E39-2). */
  type AgentRow = Record<'agent' | 'description' | 'standard' | 'enabled', string>
  type ShownAgent = Record<'agent' | 'description' | 'mark' | 'switch', string>

  /** The catalog's agents of the Sub-agents section, as the backend sends them. */
  const catalogAgents = (_ctx: unknown, table: AgentRow[]) => {
    const view = backend.state.view
    view['subAgents'] = {
      ...(view['subAgents'] as object),
      agents: table.map((row) => ({
        name: row.agent,
        description: row.description,
        standard: row.standard === 'yes',
        enabled: row.enabled === 'yes',
      })),
    }
  }
  const agentSwitch = (name: string) => screen.getByRole('switch', { name })
  const switchIs = async (_ctx: unknown, name: string, state: string) => {
    await waitFor(() => {
      expect(agentSwitch(name)).toHaveAttribute('aria-checked', state === 'on' ? 'true' : 'false')
    })
  }

  Scenario(
    "the catalog's agents are listed with their description, the Standard mark and a switch",
    ({ Given, When, Then }) => {
      Given("the catalog's agents in the settings:", catalogAgents)
      When('I open the section {string}', openSection)
      Then('the list {string} shows, in this order:', (_ctx, name: string, table: ShownAgent[]) => {
        const rows = within(screen.getByRole('list', { name })).getAllByRole('listitem')
        expect(rows).toHaveLength(table.length)
        table.forEach((want, i) => {
          const row = rows[i]
          if (row === undefined) {
            throw new Error(`no row ${String(i + 1)} in the list ${name}`)
          }
          expect(within(row).getByText(want.agent)).toBeVisible()
          expect(within(row).getByText(want.description)).toBeVisible()
          expect(within(row).getByText(want.mark)).toBeVisible()
          expect(within(row).getByRole('switch', { name: `Enable the agent ${want.agent}` })).toHaveAttribute(
            'aria-checked',
            want.switch === 'on' ? 'true' : 'false',
          )
        })
      })
    },
  )

  Scenario('turning an agent off saves it at once', ({ Given, When, And, Then }) => {
    Given("the catalog's agents in the settings:", catalogAgents)
    When('I open the section {string}', openSection)
    And('I turn off {string}', async (_ctx, name: string) => {
      await userEvent.click(agentSwitch(name))
    })
    Then('the agent {string} is saved turned off', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(saved('subAgentEnabled')).toEqual([[name, false]])
      })
    })
    And('the switch {string} is {word}', switchIs)
  })

  Scenario('a refused switch shows its message and goes back', ({ Given, And, When, Then }) => {
    Given("the catalog's agents in the settings:", catalogAgents)
    And(
      'the backend refuses to switch the agent {string} with the code {string}',
      (_ctx, name: string, code: string) => {
        backend.state.refuseAgent = { name, code }
      },
    )
    When('I open the section {string}', openSection)
    And('I turn on {string}', async (_ctx, name: string) => {
      await userEvent.click(agentSwitch(name))
    })
    Then('the error {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(text)
    })
    And('the switch {string} is {word}', switchIs)
  })
})
