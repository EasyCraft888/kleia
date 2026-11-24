import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { changeLanguage } from '@/shared/i18n'
import { SettingsView } from './components/SettingsView'

interface Contamination {
  sources: Record<string, boolean>
  exceptions: string[]
  sessionApproval: boolean
}

const backend = vi.hoisted(() => {
  const state = {
    contamination: { sources: {}, exceptions: [], sessionApproval: true } as Contamination,
    saved: [] as Contamination[],
  }
  return {
    state,
    settings: {
      Get: () =>
        Promise.resolve({
          providers: [],
          defaultModel: '',
          permissions: [],
          allowedFolders: [],
          notifications: { native: true, sources: {} },
          budget: { monthlyLimit: 0, currency: 'EUR' },
          language: '',
          safeMode: false,
          incognito: { auditLog: true, history: true, logs: true },
          contamination: state.contamination,
        }),
      Modules: () => Promise.resolve([]),
      SaveContamination: (v: Contamination) => {
        state.saved.push(v)
        state.contamination = v
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => ({
  List: () => Promise.resolve([]),
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))

const feature = await loadFeature('./contamination.feature')

const SOURCES = ['web_search', 'web_page', 'mcp', 'plugin', 'email', 'knowledge', 'downloaded_file', 'imported_skill']

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(async () => {
    await changeLanguage('en')
    backend.state.saved = []
  })

  Background(({ Given }) => {
    Given('every source taints, no tool is an exception and session approvals are allowed', () => {
      backend.state.contamination = {
        sources: Object.fromEntries(SOURCES.map((s) => [s, true])),
        exceptions: [],
        sessionApproval: true,
      }
    })
  })

  const openSection = async (_ctx: unknown, name: string) => {
    render(<SettingsView />)
    const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
    await userEvent.click(within(nav).getByRole('button', { name }))
    await screen.findByRole('heading', { level: 2, name })
  }
  const switchState = async (name: string, state: 'on' | 'off') => {
    const control = await screen.findByRole('switch', { name })
    await waitFor(() => {
      expect(control).toHaveAttribute('aria-checked', state === 'on' ? 'true' : 'false')
    })
  }
  const turnOff = async (_ctx: unknown, name: string) => {
    await userEvent.click(await screen.findByRole('switch', { name }))
  }
  const lastSaved = async (): Promise<Contamination> => {
    await waitFor(() => {
      expect(backend.state.saved).toHaveLength(1)
    })
    const [first] = backend.state.saved
    if (first === undefined) {
      throw new Error('nothing saved')
    }
    return first
  }

  Scenario('every source has its switch, on by default', ({ When, Then }) => {
    When('I open the section {string}', openSection)
    Then('the switches {string}, {string} and {string} are on', async (_ctx, a: string, b: string, c: string) => {
      for (const name of [a, b, c]) {
        await switchState(name, 'on')
      }
    })
  })

  Scenario('turning a source off saves it', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I turn off the switch {string}', turnOff)
    Then('the contamination settings are saved with {string} off', async (_ctx, source: string) => {
      const saved = await lastSaved()
      expect(saved.sources[source]).toBe(false)
      expect(saved.sources['mcp']).toBe(true)
    })
    And('the switch {string} is off', async (_ctx, name: string) => {
      await switchState(name, 'off')
    })
  })

  Scenario('a tool pattern is added to the exceptions', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I add the exception {string}', async (_ctx, pattern: string) => {
      await userEvent.type(screen.getByRole('textbox', { name: 'Tool or pattern' }), pattern)
      await userEvent.click(screen.getByRole('button', { name: 'Add' }))
    })
    Then('the contamination settings are saved with the exceptions {string}', async (_ctx, pattern: string) => {
      expect((await lastSaved()).exceptions).toEqual([pattern])
    })
    And('the exception {string} is listed', async (_ctx, pattern: string) => {
      expect(await screen.findByRole('button', { name: `Remove ${pattern}` })).toBeVisible()
    })
  })

  Scenario('the strict rule is restored', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I turn off the switch {string}', turnOff)
    Then('the contamination settings are saved without session approvals', async () => {
      expect((await lastSaved()).sessionApproval).toBe(false)
    })
  })
})
