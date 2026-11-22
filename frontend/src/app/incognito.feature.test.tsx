import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { App } from './App'

// In-memory backend behind the generated bindings. Like the real one, it
// freezes the switches of the settings when incognito is turned on, opens a
// new conversation and tells the interface through events (ADR 0030).
const backend = vi.hoisted(() => {
  interface Switches {
    AuditLog: boolean
    History: boolean
    Logs: boolean
  }
  interface Message {
    role: string
    text: string
  }
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>()
  const state = {
    active: false,
    frozen: { AuditLog: true, History: true, Logs: true } as Switches,
    settings: { AuditLog: true, History: true, Logs: true } as Switches,
    conversations: new Map<string, Message[]>(),
    rows: [] as { id: string; title: string }[],
    opened: [] as string[],
    opening: '',
    saved: [] as unknown[],
    count: 0,
  }
  const emit = (name: string, data: unknown) => {
    listeners.get(name)?.forEach((l) => {
      l({ data })
    })
  }
  const current = () => ({ Active: state.active, Switches: state.frozen })
  return {
    listeners,
    state,
    emit,
    reset() {
      listeners.clear()
      state.active = false
      state.frozen = { AuditLog: true, History: true, Logs: true }
      state.settings = { AuditLog: true, History: true, Logs: true }
      state.conversations = new Map()
      state.rows = []
      state.opened = []
      state.opening = ''
      state.saved = []
      state.count = 0
    },
    incognito: {
      State: () => Promise.resolve(current()),
      Activate: () => {
        state.active = true
        state.frozen = { ...state.settings }
        state.count++
        state.opening = `incognito-${String(state.count)}`
        state.conversations.set(state.opening, [])
        emit('incognito:changed', current())
        emit('conversation:current', state.opening)
        return Promise.resolve()
      },
      Deactivate: () => {
        state.active = false
        state.count++
        state.opening = `normal-${String(state.count)}`
        state.conversations.set(state.opening, [])
        emit('incognito:changed', current())
        emit('conversation:current', state.opening)
        return Promise.resolve()
      },
    },
    chat: {
      Open: (id: string) => {
        state.opened.push(id)
        return Promise.resolve({
          id,
          title: '',
          tainted: false,
          running: false,
          messages: state.conversations.get(id) ?? [],
          currency: 'EUR',
        })
      },
    },
    conversations: {
      List: () =>
        Promise.resolve(
          state.rows.map((r) => ({
            ...r,
            pinned: false,
            tainted: false,
            updatedAt: new Date(2026, 10, 21, 9, 0).toISOString(),
          })),
        ),
      Search: () => Promise.resolve([]),
    },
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
          incognito: {
            auditLog: state.settings.AuditLog,
            history: state.settings.History,
            logs: state.settings.Logs,
          },
        }),
      Modules: () => Promise.resolve([]),
      SaveIncognito: (v: { auditLog: boolean; history: boolean; logs: boolean }) => {
        state.saved.push(v)
        // The settings change; the switches in effect stay the frozen ones.
        state.settings = {
          AuditLog: v.auditLog,
          History: v.history,
          Logs: v.logs,
        }
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/incognitoservice', () => backend.incognito)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice',
  () => backend.conversations,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => ({
  List: () => Promise.resolve([]),
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      const set = backend.listeners.get(name) ?? new Set()
      set.add(listener)
      backend.listeners.set(name, set)
      return () => set.delete(listener)
    },
  },
}))

const feature = await loadFeature('./incognito.feature')

const control = (name = 'Incognito mode') => within(screen.getByRole('main')).getByRole('button', { name })
const indicator = (name = 'Incognito indicator') => screen.getByRole('region', { name })
const announcement = () =>
  screen.getByRole('status', {
    name: /Incognito announcements|Annonces du mode incognito/,
  })
const row = (title: string) => screen.getByRole('button', { name: new RegExp(`^${title}`) })
const SWITCH_NAMES: Record<string, 'AuditLog' | 'History' | 'Logs'> = {
  'Audit log': 'AuditLog',
  History: 'History',
  Logs: 'Logs',
}

async function startApp() {
  render(<App />)
  await waitFor(() => {
    expect(screen.getByRole('main')).toBeVisible()
  })
}

describeFeature(feature, ({ Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.reset()
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    document.documentElement.classList.remove('incognito')
  })

  const toggle = async () => {
    await user.click(control())
  }
  const conversationOpenedByTheBackend = async () => {
    await waitFor(() => {
      expect(backend.state.opening).not.toBe('')
      expect(backend.state.opened.at(-1)).toBe(backend.state.opening)
    })
  }
  const noLongerShown = async (_ctx: unknown, text: string) => {
    await waitFor(() => {
      expect(screen.queryByText(text)).toBeNull()
    })
  }
  const announced = async (_ctx: unknown, text: string) => {
    await waitFor(() => {
      expect(announcement()).toHaveTextContent(text)
    })
  }

  Scenario('turning incognito on shows the indicator and a new conversation', ({ Given, When, Then, And }) => {
    Given('the conversation {string} is open with the message {string}', async (_ctx, title: string, text: string) => {
      backend.state.rows.push({ id: 'budget', title })
      backend.state.conversations.set('budget', [{ role: 'user', text }])
      await startApp()
      await user.click(await waitFor(() => row(title)))
      expect(await screen.findByText(text)).toBeVisible()
    })
    When('I turn incognito on', toggle)
    Then('the incognito indicator is shown', async () => {
      expect(await screen.findByRole('region', { name: 'Incognito indicator' })).toBeVisible()
    })
    And('the window chrome is marked as incognito', async () => {
      await waitFor(() => {
        expect(document.documentElement).toHaveClass('incognito')
      })
    })
    And('the incognito control is pressed and says that a new conversation starts', async () => {
      await waitFor(() => {
        expect(control()).toHaveAttribute('aria-pressed', 'true')
      })
      expect(control()).toHaveAccessibleDescription('Turning incognito on or off starts a new conversation.')
    })
    And('the conversation opened by the backend is shown', conversationOpenedByTheBackend)
    And('the message {string} is no longer shown', noLongerShown)
    And('{string} is no longer the active conversation', (_ctx, title: string) => {
      expect(row(title)).not.toHaveAttribute('aria-current', 'page')
    })
  })

  Scenario(
    'turning incognito off removes the indicator and starts a new conversation',
    ({ Given, When, Then, And }) => {
      Given('incognito is on and its conversation holds the message {string}', async (_ctx, text: string) => {
        backend.state.active = true
        backend.state.conversations.set('incognito-0', [{ role: 'user', text }])
        await startApp()
        await screen.findByRole('region', { name: 'Incognito indicator' })
        act(() => {
          backend.emit('conversation:current', 'incognito-0')
        })
        expect(await screen.findByText(text)).toBeVisible()
      })
      When('I turn incognito off', toggle)
      Then('no incognito indicator is shown', async () => {
        await waitFor(() => {
          expect(screen.queryByRole('region', { name: 'Incognito indicator' })).toBeNull()
        })
      })
      And('the window chrome is no longer marked as incognito', () => {
        expect(document.documentElement).not.toHaveClass('incognito')
      })
      And('the incognito control is not pressed', () => {
        expect(control()).toHaveAttribute('aria-pressed', 'false')
      })
      And('the conversation opened by the backend is shown', conversationOpenedByTheBackend)
      And('the message {string} is no longer shown', noLongerShown)
      And('the incognito announcement reads {string}', announced)
    },
  )

  Scenario('the change is announced politely', ({ Given, When, Then }) => {
    Given('the application has started', startApp)
    When('I turn incognito on', toggle)
    Then('the incognito announcement is polite and reads {string}', async (_ctx, text: string) => {
      await announced(undefined, text)
      expect(announcement()).toHaveAttribute('aria-live', 'polite')
    })
  })

  Scenario('the indicator lists the switches frozen at activation, on every screen', ({ Given, And, When, Then }) => {
    Given('incognito is on with the switches {string} and {string} in effect', async (_ctx, a: string, b: string) => {
      const inEffect = [a, b].map((name) => SWITCH_NAMES[name])
      const switches = {
        AuditLog: inEffect.includes('AuditLog'),
        History: inEffect.includes('History'),
        Logs: inEffect.includes('Logs'),
      }
      backend.state.active = true
      backend.state.frozen = switches
      backend.state.settings = { ...switches }
      await startApp()
      await screen.findByRole('region', { name: 'Incognito indicator' })
    })
    And('I have opened the Incognito section of the settings', async () => {
      await user.click(
        within(screen.getByRole('navigation', { name: 'Sidebar' })).getByRole('button', { name: 'Settings' }),
      )
      const nav = await screen.findByRole('navigation', {
        name: 'Settings sections',
      })
      await user.click(within(nav).getByRole('button', { name: 'Incognito' }))
      await screen.findByRole('heading', { level: 2, name: 'Incognito' })
    })
    When('I turn on the setting {string}', async (_ctx, name: string) => {
      await user.click(await screen.findByRole('switch', { name }))
    })
    Then('the incognito settings are saved with History on', async () => {
      await waitFor(() => {
        expect(backend.state.saved).toEqual([{ auditLog: true, history: true, logs: true }])
      })
    })
    And('the incognito indicator is shown', () => {
      expect(indicator()).toBeVisible()
    })
    And('the incognito indicator lists {string} and {string} only', (_ctx, a: string, b: string) => {
      const items = within(indicator()).getAllByRole('listitem')
      expect(items.map((i) => i.textContent)).toEqual([a, b])
    })
  })

  Scenario('the control, the indicator and the announcement are translated', ({ Given, When, Then, And }) => {
    Given('the application has started in {string}', async (_ctx, lng: string) => {
      if (!isLocale(lng)) {
        throw new Error(`unknown locale ${lng}`)
      }
      renderInLocale(<App />, lng)
      await waitFor(() => {
        expect(screen.getByRole('main')).toBeVisible()
      })
    })
    When('I turn incognito on', async () => {
      await user.click(control('Mode incognito'))
    })
    Then('the control {string} is pressed', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(control(name)).toHaveAttribute('aria-pressed', 'true')
      })
    })
    And(
      'the indicator {string} lists {string}, {string} and {string}',
      async (_ctx, name: string, a: string, b: string, c: string) => {
        const region = await screen.findByRole('region', { name })
        expect(
          within(region)
            .getAllByRole('listitem')
            .map((i) => i.textContent),
        ).toEqual([a, b, c])
      },
    )
    And('the incognito announcement reads {string}', announced)
  })
})
