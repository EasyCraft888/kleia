import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

interface Constraints {
  folders?: string[]
  accounts?: string[]
  recipients?: string[]
  outside?: string
}

interface Rule {
  pattern: string
  level: string
  constraints?: Constraints
}

// In-memory backend behind the generated settings bindings: a save is
// kept, so the view shows it back, unless the reload is late. The kinds of
// a rule are those the registered tools of its pattern declare.
const backend = vi.hoisted(() => {
  const state = {
    rules: [] as Rule[],
    saved: [] as Rule[][],
    accounts: [] as string[],
    picked: '',
    pickerFails: false,
    lateReload: false,
    refuse: undefined as { code: string; params: Record<string, string> } | undefined,
  }
  const kinds = (pattern: string): { kinds?: string[]; partialKinds?: boolean } => {
    if (pattern === '*') {
      return { kinds: ['folders', 'accounts', 'recipients'], partialKinds: true }
    }
    if (pattern.startsWith('files.')) {
      return { kinds: ['folders'] }
    }
    if (pattern === 'email.send') {
      return { kinds: ['accounts', 'recipients'] }
    }
    return {}
  }
  return {
    state,
    settings: {
      Get: () =>
        Promise.resolve({
          providers: [],
          defaultModel: '',
          permissions: state.rules.map((r) => ({ ...r, ...kinds(r.pattern) })),
          allowedFolders: [],
          notifications: { native: true, sources: {} },
          budget: { monthlyLimit: 0, currency: 'EUR' },
          subAgents: { maxParallel: 3 },
          language: '',
          explainCommands: true,
          safeMode: false,
        }),
      SavePermissions: (rules: Rule[]) => {
        if (state.refuse !== undefined) {
          return Promise.reject(new Error(state.refuse.code, { cause: state.refuse }))
        }
        state.saved.push(rules)
        if (!state.lateReload) {
          state.rules = rules
        }
        return Promise.resolve()
      },
      PickFolder: () =>
        state.pickerFails
          ? Promise.reject(new Error('internal', { cause: { code: 'internal', params: {} } }))
          : Promise.resolve(state.picked),
      Modules: () =>
        Promise.resolve([
          {
            id: 'email',
            schema: {},
            config: {},
            enabled: true,
            accounts: state.accounts.map((id) => ({ id, kind: 'imap', config: {} })),
          },
        ]),
      TestProvider: () => Promise.resolve({ ok: true, testedAt: '2026-12-03T10:42:00Z', models: [] }),
    },
    models: { List: () => Promise.resolve([]) },
    preferences: { Language: () => new Promise(() => undefined) },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => backend.preferences)

const feature = await loadFeature('./permission-constraints.feature')

const escaped = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.rules = []
    backend.state.saved = []
    backend.state.picked = ''
    backend.state.pickerFails = false
    backend.state.lateReload = false
    backend.state.refuse = undefined
  })

  const openPermissions = async () => {
    render(<SettingsView initialSection="permissions" />)
    await screen.findByRole('heading', { level: 2, name: 'Permissions' })
  }
  const lastSaved = (pattern: string) => backend.state.saved.at(-1)?.find((r) => r.pattern === pattern)
  const editor = (pattern: string) => screen.getByRole('group', { name: `Edit the constraints of ${pattern}` })
  // The toggle's name holds its visible count: "1 constraint of files.*".
  const toggleName = (pattern: string) => new RegExp(`^(Constraints|\\d+ constraints?) of ${escaped(pattern)}$`)
  const openConstraints = async (_ctx: unknown, pattern: string) => {
    await openPermissions()
    await userEvent.click(await screen.findByRole('button', { name: toggleName(pattern) }))
  }
  const rule = (_ctx: unknown, pattern: string, level: string) => {
    backend.state.rules = [{ pattern, level }]
  }
  const ruleInside = (_ctx: unknown, pattern: string, level: string, folder: string) => {
    backend.state.rules = [{ pattern, level, constraints: { folders: [folder], outside: 'confirm' } }]
  }
  const chooseFolder = async (_ctx: unknown, folder: string) => {
    backend.state.picked = folder
    await userEvent.click(within(editor('files.*')).getByRole('button', { name: 'Choose a folder…' }))
  }
  const savedWithFolders = async (_ctx: unknown, pattern: string, folder: string, outside: string) => {
    await waitFor(() => {
      expect(lastSaved(pattern)?.constraints).toEqual({ folders: [folder], outside })
    })
    expect(lastSaved(pattern)?.level).toBe('auto')
  }
  const savedWithout = async (_ctx: unknown, pattern: string) => {
    await waitFor(() => {
      expect(lastSaved(pattern)).toBeDefined()
    })
    expect(lastSaved(pattern)?.constraints).toBeUndefined()
  }
  const offersNone = async (_ctx: unknown, pattern: string) => {
    if (screen.queryByRole('heading', { level: 2, name: 'Permissions' }) === null) {
      await openPermissions()
    }
    await screen.findByText(pattern)
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: toggleName(pattern) })).toBeNull()
    })
  }
  const addRecipient = async (_ctx: unknown, recipient: string) => {
    const input = within(editor('email.send')).getByRole('textbox', { name: 'New recipient' })
    await userEvent.clear(input)
    await userEvent.type(input, `${recipient}{Enter}`)
  }
  const offered = (...kinds: string[]) => {
    const group = editor(kinds.length === 1 ? 'files.*' : kinds.length === 2 ? 'email.send' : '*')
    for (const kind of ['Folders', 'Email accounts', 'Recipients']) {
      if (kinds.includes(kind)) {
        expect(within(group).getByRole('group', { name: kind })).toBeVisible()
      } else {
        expect(within(group).queryByRole('group', { name: kind })).toBeNull()
      }
    }
  }
  const editorSays = (_ctx: unknown, text: string) => {
    expect(screen.getByText(text)).toBeVisible()
  }
  const errorShown = async (_ctx: unknown, text: string) => {
    expect(await screen.findByRole('alert')).toHaveTextContent(text)
  }

  Background(({ Given }) => {
    Given('the email accounts {string} and {string}', (_ctx, a: string, b: string) => {
      backend.state.accounts = [a, b]
    })
  })

  Scenario('add a folder with the native picker, then forbid outside it', ({ Given, When, Then, And }) => {
    Given('the rule {string} set to {string}', rule)
    When('I open the constraints of {string}', openConstraints)
    Then('the constraints offer {string} only', (_ctx, kind: string) => {
      offered(kind)
    })
    When('I choose the folder {string} in the native picker', chooseFolder)
    Then('the rule {string} is saved with the folders {string} and outside {string}', savedWithFolders)
    And('the constraints of {string} are counted as {string}', async (_ctx, pattern: string, count: string) => {
      expect(await screen.findByRole('button', { name: `${count} of ${pattern}` })).toHaveTextContent(count)
    })
    When('I set outside the constraints to {string}', async (_ctx, level: string) => {
      const group = await within(editor('files.*')).findByRole('radiogroup', { name: 'Outside these constraints' })
      await userEvent.click(within(group).getByRole('radio', { name: level }))
    })
    Then('the rule {string} is now saved with the folders {string} and outside {string}', savedWithFolders)
  })

  Scenario('cancelling the native picker changes nothing', ({ Given, When, And, Then }) => {
    Given('the rule {string} set to {string}', rule)
    When('I open the constraints of {string}', openConstraints)
    And('I cancel the native folder picker', async () => {
      backend.state.picked = ''
      await userEvent.click(within(editor('files.*')).getByRole('button', { name: 'Choose a folder…' }))
    })
    Then('no permission is saved', () => {
      expect(backend.state.saved).toEqual([])
    })
  })

  Scenario('a failure of the native picker is shown', ({ Given, And, When, Then }) => {
    Given('the rule {string} set to {string}', rule)
    And('the native folder picker fails', () => {
      backend.state.pickerFails = true
    })
    When('I open the constraints of {string}', openConstraints)
    And('I open the native folder picker', async () => {
      await userEvent.click(within(editor('files.*')).getByRole('button', { name: 'Choose a folder…' }))
    })
    Then('the error {string} is shown', errorShown)
  })

  Scenario('choose an account and add recipients for email.send', ({ Given, When, Then }) => {
    Given('the rule {string} set to {string}', rule)
    When('I open the constraints of {string}', openConstraints)
    Then('the constraints offer {string} and {string}', (_ctx, a: string, b: string) => {
      offered(a, b)
    })
    When('I check the account {string}', async (_ctx, account: string) => {
      await userEvent.click(within(editor('email.send')).getByRole('checkbox', { name: `Account ${account}` }))
    })
    Then('the rule {string} is saved with the accounts {string}', async (_ctx, pattern: string, account: string) => {
      await waitFor(() => {
        expect(lastSaved(pattern)?.constraints).toEqual({ accounts: [account], outside: 'confirm' })
      })
    })
    When('I add the recipient {string}', addRecipient)
    Then(
      'the rule {string} is saved with the accounts {string} and the recipients {string}',
      async (_ctx, pattern: string, account: string, recipient: string) => {
        await waitFor(() => {
          expect(lastSaved(pattern)?.constraints).toEqual({
            accounts: [account],
            recipients: [recipient],
            outside: 'confirm',
          })
        })
      },
    )
    When('I add the recipient {string} again', addRecipient)
    Then('nothing more is saved', () => {
      expect(backend.state.saved).toHaveLength(2)
    })
    When('I try to add the recipient {string}', addRecipient)
    Then('the message {string} is shown', async (_ctx, text: string) => {
      expect(await within(editor('email.send')).findByRole('alert')).toHaveTextContent(text)
      expect(backend.state.saved).toHaveLength(2)
    })
  })

  Scenario('fast edits build on each other before the settings reload', ({ Given, And, When, Then }) => {
    Given('the rule {string} set to {string}', rule)
    And('the settings reload late', () => {
      backend.state.lateReload = true
    })
    When('I open the constraints of {string}', openConstraints)
    And('I check the accounts {string} then {string}', async (_ctx, a: string, b: string) => {
      const group = editor('email.send')
      await userEvent.click(within(group).getByRole('checkbox', { name: `Account ${a}` }))
      await waitFor(() => {
        expect(within(group).getByRole('checkbox', { name: `Account ${b}` })).toBeEnabled()
      })
      await userEvent.click(within(group).getByRole('checkbox', { name: `Account ${b}` }))
    })
    Then(
      'the rule {string} is saved with the accounts {string} and {string}',
      async (_ctx, pattern: string, a: string, b: string) => {
        await waitFor(() => {
          expect(lastSaved(pattern)?.constraints).toEqual({ accounts: [a, b], outside: 'confirm' })
        })
      },
    )
  })

  Scenario('an Ask rule can only forbid outside its constraints', ({ Given, When, Then, And }) => {
    Given('the rule {string} set to {string} inside the folder {string}', ruleInside)
    When('I open the constraints of {string}', openConstraints)
    Then('outside the constraints only {string} is offered', (_ctx, level: string) => {
      const group = within(editor('files.*')).getByRole('radiogroup', { name: 'Outside these constraints' })
      expect(
        within(group)
          .getAllByRole('radio')
          .map((r) => r.textContent),
      ).toEqual([level])
    })
    And('the editor says {string}', editorSays)
  })

  Scenario('a rule over several kinds of tools warns about the others', ({ Given, When, Then, And }) => {
    Given('the rule {string} set to {string}', rule)
    When('I open the constraints of {string}', openConstraints)
    Then('the constraints offer {string}, {string} and {string}', (_ctx, a: string, b: string, c: string) => {
      offered(a, b, c)
    })
    And('the editor says {string}', editorSays)
  })

  Scenario('remove the last constraint', ({ Given, When, And, Then }) => {
    Given('the rule {string} set to {string} inside the folder {string}', ruleInside)
    When('I open the constraints of {string}', openConstraints)
    And('I remove {string}', async (_ctx, value: string) => {
      await userEvent.click(within(editor('files.*')).getByRole('button', { name: `Remove ${value}` }))
    })
    Then('the rule {string} is saved without constraints', savedWithout)
  })

  Scenario('a forbidden rule takes no constraint', ({ Given, When, Then, And }) => {
    Given('the rule {string} set to {string} inside the folder {string}', ruleInside)
    When('I set {string} to {string}', async (_ctx, pattern: string, level: string) => {
      await openPermissions()
      const group = await screen.findByRole('radiogroup', { name: `Rule ${pattern}` })
      await userEvent.click(within(group).getByRole('radio', { name: level }))
    })
    Then('the rule {string} is saved without constraints', savedWithout)
    And('the rule {string} offers no constraints', offersNone)
  })

  Scenario('a rule whose tools declare nothing offers no constraints', ({ Given, Then }) => {
    Given('the rule {string} set to {string}', rule)
    Then('the rule {string} offers no constraints', offersNone)
  })

  Scenario('invalid constraints are refused with their message', ({ Given, And, When, Then }) => {
    Given('the rule {string} set to {string}', rule)
    And(
      'the backend refuses the constraints with the code {string} of the kind {string}',
      (_ctx, code: string, kind: string) => {
        backend.state.refuse = { code, params: { pattern: 'files.*', kind } }
      },
    )
    When('I open the constraints of {string}', openConstraints)
    And('I choose the folder {string} in the native picker', chooseFolder)
    Then('the error {string} is shown', errorShown)
  })
})
