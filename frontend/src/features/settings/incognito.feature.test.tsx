import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { changeLanguage } from '@/shared/i18n'
import { SettingsView } from './components/SettingsView'

const backend = vi.hoisted(() => {
  const state = {
    incognito: { auditLog: true, history: true, logs: true },
    saved: [] as unknown[],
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
          incognito: state.incognito,
        }),
      Modules: () => Promise.resolve([]),
      SaveIncognito: (v: { auditLog: boolean; history: boolean; logs: boolean }) => {
        state.saved.push(v)
        state.incognito = v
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

const feature = await loadFeature('./incognito.feature')

const isOn = (word: string) => word === 'on'
describeFeature(feature, ({ Background, Scenario, ScenarioOutline, BeforeEachScenario }) => {
  BeforeEachScenario(async () => {
    await changeLanguage('en')
    backend.state.saved = []
  })

  Background(({ Given }) => {
    Given(
      'the incognito settings are Audit log {string}, History {string} and Logs {string}',
      (_ctx, auditLog: string, history: string, logs: string) => {
        backend.state.incognito = {
          auditLog: isOn(auditLog),
          history: isOn(history),
          logs: isOn(logs),
        }
      },
    )
  })

  const openSection = async (_ctx: unknown, name: string) => {
    render(<SettingsView />)
    const nav = await screen.findByRole('navigation', {
      name: 'Settings sections',
    })
    await userEvent.click(within(nav).getByRole('button', { name }))
    await screen.findByRole('heading', { level: 2, name })
  }
  const switchState = async (name: string, state: 'on' | 'off') => {
    const control = await screen.findByRole('switch', { name })
    await waitFor(() => {
      expect(control).toHaveAttribute('aria-checked', state === 'on' ? 'true' : 'false')
    })
  }

  ScenarioOutline('each switch says in one line what is lost', ({ When, Then, And }, variables) => {
    When('I open the section {string}', openSection)
    Then('the switch "<switch>" is on', async () => {
      await switchState(String(variables['switch']), 'on')
    })
    And('the switch "<switch>" is explained by "<explanation>"', async () => {
      const control = await screen.findByRole('switch', {
        name: String(variables['switch']),
      })
      expect(control).toHaveAccessibleDescription(String(variables['explanation']))
    })
  })

  Scenario('the section says that a change applies from the next activation', ({ When, Then }) => {
    When('I open the section {string}', openSection)
    Then('the note {string} is shown', (_ctx, note: string) => {
      expect(screen.getByText(note)).toBeVisible()
    })
  })

  Scenario('the switches save', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I turn off the switch {string}', async (_ctx, name: string) => {
      await userEvent.click(await screen.findByRole('switch', { name }))
    })
    Then(
      'the incognito settings are saved with Audit log {string}, History {string} and Logs {string}',
      async (_ctx, auditLog: string, history: string, logs: string) => {
        await waitFor(() => {
          expect(backend.state.saved).toEqual([
            {
              auditLog: isOn(auditLog),
              history: isOn(history),
              logs: isOn(logs),
            },
          ])
        })
      },
    )
    And('the switch {string} is off', async (_ctx, name: string) => {
      await switchState(name, 'off')
    })
  })
})
