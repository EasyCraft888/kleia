import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

interface Constraints {
  folders?: string[]
  accounts?: string[]
  recipients?: string[]
  domains?: string[]
  outside?: string
}

interface Rule {
  pattern: string
  level: string
  constraints?: Constraints
}

// In-memory backend behind the generated settings bindings: a save is
// kept, so the view shows it back. artifact.fetch declares the domains
// kind (F7-12); a refused save rejects with Kleia's error code.
const backend = vi.hoisted(() => {
  const state = {
    rules: [] as Rule[],
    saved: [] as Rule[][],
    refuse: undefined as { code: string; params: Record<string, string> } | undefined,
  }
  const kinds = (pattern: string): { kinds?: string[] } => (pattern === 'artifact.fetch' ? { kinds: ['domains'] } : {})
  return {
    state,
    settings: {
      Get: () =>
        Promise.resolve({
          providers: [],
          defaultModel: '',
          permissions: state.rules.map((rule) => ({ ...rule, ...kinds(rule.pattern) })),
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
        state.rules = rules
        return Promise.resolve()
      },
      PickFolder: () => Promise.resolve(''),
      Modules: () => Promise.resolve([]),
      ProviderModels: () => Promise.resolve([]),
    },
    models: { List: () => Promise.resolve([]) },
    preferences: { Language: () => new Promise(() => undefined) },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => backend.preferences)

const feature = await loadFeature('./permission-domains.feature')

const escaped = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.rules = []
    backend.state.saved = []
    backend.state.refuse = undefined
  })

  const pattern = 'artifact.fetch'
  const editor = () => screen.getByRole('group', { name: `Edit the constraints of ${pattern}` })
  // The toggle's name holds its visible count: "2 constraints of artifact.fetch".
  const toggleName = new RegExp(`^(Constraints|\\d+ constraints?) of ${escaped(pattern)}$`)
  const lastSaved = () => backend.state.saved.at(-1)?.find((rule) => rule.pattern === pattern)

  const ruleWithin = (_ctx: unknown, rulePattern: string, level: string, first: string, second: string) => {
    backend.state.rules = [
      { pattern: rulePattern, level, constraints: { domains: [first, second], outside: 'confirm' } },
    ]
  }
  const openConstraints = async () => {
    render(<SettingsView initialSection="permissions" />)
    await screen.findByRole('heading', { level: 2, name: 'Permissions' })
    await userEvent.click(await screen.findByRole('button', { name: toggleName }))
  }

  Scenario('a domain rule shows its domains', ({ Given, When, Then, And }) => {
    Given('the rule {string} set to {string} within the domains {string} and {string}', ruleWithin)
    When('I open the constraints of {string}', openConstraints)
    Then('the constraints offer {string} only', (_ctx, kind: string) => {
      expect(within(editor()).getByRole('group', { name: kind })).toBeVisible()
      for (const other of ['Folders', 'Email accounts', 'Recipients']) {
        expect(within(editor()).queryByRole('group', { name: other })).toBeNull()
      }
    })
    And('the domains {string} and {string} are listed', (_ctx, first: string, second: string) => {
      const domains = within(editor()).getByRole('group', { name: 'Domains' })
      for (const domain of [first, second]) {
        expect(within(domains).getByText(domain)).toBeVisible()
        expect(within(domains).getByRole('button', { name: `Remove ${domain}` })).toBeEnabled()
      }
    })
  })

  Scenario('revoking a domain saves the rule without it', ({ Given, And, When, Then }) => {
    Given('the rule {string} set to {string} within the domains {string} and {string}', ruleWithin)
    And('I opened the constraints of {string}', openConstraints)
    When('I remove {string}', async (_ctx, domain: string) => {
      await userEvent.click(within(editor()).getByRole('button', { name: `Remove ${domain}` }))
    })
    Then('the rule {string} is saved with the domains {string}', async (_ctx, _rulePattern: string, domain: string) => {
      await waitFor(() => {
        expect(lastSaved()?.constraints).toEqual({ domains: [domain], outside: 'confirm' })
      })
      expect(lastSaved()?.level).toBe('auto')
    })
  })

  Scenario('a public suffix is refused with its message', ({ Given, And, When, Then }) => {
    Given('the rule {string} set to {string} within the domains {string} and {string}', ruleWithin)
    And('the backend refuses the domain {string} with the code {string}', (_ctx, domain: string, code: string) => {
      backend.state.refuse = { code, params: { domain } }
    })
    And('I opened the constraints of {string}', openConstraints)
    When('I add the domain {string}', async (_ctx, domain: string) => {
      const input = within(editor()).getByRole('textbox', { name: 'New domain' })
      await userEvent.type(input, `${domain}{Enter}`)
    })
    Then('an error naming {string} is shown', async (_ctx, domain: string) => {
      const alert = await screen.findByRole('alert')
      expect(alert).toHaveTextContent(domain)
      expect(alert).not.toHaveTextContent('Something went wrong')
    })
  })
})
