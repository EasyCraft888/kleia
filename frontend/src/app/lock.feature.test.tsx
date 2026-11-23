import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { App } from './App'
import { LockGate } from './LockGate'

// In-memory lock behind the generated LockService bindings (E21-1, E21-2).
// It applies the transition table of the epic's ADR for the methods the
// interface of E21-5 calls, and rejects the way the Wails runtime does: an
// Error whose cause is the { code, params } payload. Shapes follow the
// generated binding (LockStateView, LockCredentialsView: lowercase JSON tags).
const backend = vi.hoisted(() => {
  type Decision = 'undecided' | 'open' | 'locked' | 'unlocked'
  interface Credentials {
    passphrase: string
  }
  interface Message {
    role: string
    text: string
  }
  const rejection = (code: string, params: Record<string, string> = {}) => new Error(code, { cause: { code, params } })
  const state = {
    decision: 'undecided' as Decision,
    passphrase: undefined as string | undefined,
    // The wait the next unlock attempt is answered with, if any.
    backoffMs: 0,
    unlockAttempts: 0,
    lockNowCalls: 0,
    // What the shell read: proof that App was (not) mounted.
    listed: 0,
    opened: [] as string[],
    rows: [] as { id: string; title: string }[],
    conversations: new Map<string, Message[]>(),
    running: false,
  }
  const checks = (current: Credentials) => {
    if (current.passphrase !== state.passphrase) {
      return Promise.reject(rejection('lock.passphrase_wrong'))
    }
    return undefined
  }
  return {
    state,
    reset() {
      state.decision = 'undecided'
      state.passphrase = undefined
      state.backoffMs = 0
      state.unlockAttempts = 0
      state.lockNowCalls = 0
      state.listed = 0
      state.opened = []
      state.rows = []
      state.conversations = new Map()
      state.running = false
    },
    lock: {
      State: () => Promise.resolve({ decision: state.decision, factor: 'none', platform: 'none' }),
      Language: () => Promise.resolve(''),
      Decline: () => {
        if (state.decision !== 'undecided' && state.decision !== 'open') {
          return Promise.reject(rejection('lock.already_enabled'))
        }
        state.decision = 'open'
        return Promise.resolve()
      },
      SetPassphrase: (passphrase: string) => {
        if (state.decision !== 'undecided' && state.decision !== 'open') {
          return Promise.reject(rejection('lock.already_enabled'))
        }
        state.passphrase = passphrase
        state.decision = 'locked'
        return Promise.resolve()
      },
      Unlock: (credentials: Credentials) => {
        state.unlockAttempts++
        if (state.backoffMs > 0) {
          const wait = state.backoffMs
          state.backoffMs = 0
          return Promise.reject(rejection('lock.backoff', { wait_ms: String(wait) }))
        }
        const refused = checks(credentials)
        if (refused !== undefined) {
          return refused
        }
        state.decision = 'unlocked'
        return Promise.resolve()
      },
      LockNow: () => {
        state.lockNowCalls++
        if (state.decision === 'unlocked') {
          state.decision = 'locked'
        }
        return Promise.resolve()
      },
      ChangePassphrase: (current: Credentials, next: string) => {
        if (state.decision !== 'unlocked') {
          return Promise.reject(rejection(state.decision === 'locked' ? 'lock.locked' : 'lock.not_enabled'))
        }
        const refused = checks(current)
        if (refused !== undefined) {
          return refused
        }
        state.passphrase = next
        return Promise.resolve()
      },
      Disable: (current: Credentials) => {
        if (state.decision !== 'unlocked') {
          return Promise.reject(rejection(state.decision === 'locked' ? 'lock.locked' : 'lock.not_enabled'))
        }
        const refused = checks(current)
        if (refused !== undefined) {
          return refused
        }
        state.passphrase = undefined
        state.decision = 'open'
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
          running: state.running,
          messages: state.conversations.get(id) ?? [],
          currency: 'EUR',
        })
      },
    },
    conversations: {
      List: () => {
        state.listed++
        return Promise.resolve(
          state.rows.map((r) => ({
            ...r,
            pinned: false,
            tainted: false,
            updatedAt: new Date(2026, 10, 23, 9, 0).toISOString(),
          })),
        )
      },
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
          incognito: { auditLog: true, history: true, logs: true },
        }),
      Modules: () => Promise.resolve([]),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/lockservice', () => backend.lock)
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

const feature = await loadFeature('./lock.feature')

// The reference date of this feature: the clock of the backoff scenario.
const NOW = new Date(2026, 10, 23, 9, 0)

const sidebar = () => screen.queryByRole('navigation', { name: 'Sidebar' })
const form = (name: string) => screen.getByRole('form', { name })

function startKleia() {
  render(
    <LockGate>
      <App />
    </LockGate>,
  )
}

async function startUnlocked() {
  startKleia()
  await waitFor(() => {
    expect(screen.getByRole('main')).toBeVisible()
  })
}

// Under fake timers waitFor cannot poll: settle the pending promises and
// zero-delay timers without moving the clock.
async function settle() {
  for (let i = 0; i < 10; i++) {
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0)
    })
  }
}

describeFeature(feature, ({ Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.reset()
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    vi.useRealTimers()
  })

  const lockedBehind = (_ctx: unknown, passphrase: string) => {
    backend.state.passphrase = passphrase
    backend.state.decision = 'locked'
  }
  const unlockForm = async () => {
    expect(await screen.findByLabelText('Passphrase')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Unlock' })).toBeVisible()
  }
  const noShell = async () => {
    await waitFor(() => {
      expect(sidebar()).toBeNull()
    })
    expect(screen.queryByRole('main')).toBeNull()
  }
  const noConversationRead = () => {
    expect(backend.state.listed).toBe(0)
    expect(backend.state.opened).toEqual([])
  }
  const notShown = (_ctx: unknown, text: string) => {
    expect(screen.queryByText(text)).toBeNull()
  }
  const protects = async (_ctx: unknown, passphrase: string) => {
    await waitFor(() => {
      expect(backend.state.passphrase).toBe(passphrase)
    })
  }
  const unlockedOnLockSection = async (_ctx: unknown, passphrase: string) => {
    lockedBehind(undefined, passphrase)
    backend.state.decision = 'unlocked'
    await openLockSection()
  }
  // Inside the shell, jsdom has no layout: the side panel's resize handle
  // catches the pointer, so a click does not focus a field. Focus it, then
  // type without the click (as conversations.feature.test.tsx does).
  const typeIn = async (field: HTMLElement, text: string) => {
    act(() => {
      field.focus()
    })
    await user.type(field, text, { skipClick: true })
  }
  const openLockSection = async () => {
    await startUnlocked()
    const side = sidebar()
    if (side === null) {
      throw new Error('the shell is not shown')
    }
    await user.click(within(side).getByRole('button', { name: 'Settings' }))
    const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
    await user.click(within(nav).getByRole('button', { name: 'Lock' }))
    await screen.findByRole('heading', { level: 2, name: 'Lock' })
  }

  Scenario('undecided state shows the choice and nothing of the shell', ({ Given, When, Then, And }) => {
    Given('Kleia has never asked whether to lock this machine', () => {
      backend.state.decision = 'undecided'
    })
    When('Kleia starts', startKleia)
    Then('I am offered to {string} or to {string}', async (_ctx, set: string, leave: string) => {
      expect(await screen.findByRole('button', { name: set })).toBeVisible()
      expect(screen.getByRole('button', { name: leave })).toBeVisible()
    })
    And('nothing of the shell is shown', noShell)
    And('no conversation has been read', noConversationRead)
  })

  Scenario('a locked Kleia shows the unlock form and not the conversation', ({ Given, And, When, Then }) => {
    Given('the conversation {string} holds the message {string}', (_ctx, title: string, text: string) => {
      backend.state.rows.push({ id: 'budget', title })
      backend.state.conversations.set('budget', [{ role: 'user', text }])
    })
    And('Kleia is locked behind the passphrase {string}', lockedBehind)
    When('Kleia starts', startKleia)
    Then('the unlock form asks for the passphrase', unlockForm)
    And('nothing of the shell is shown', noShell)
    And('the message {string} is not shown', notShown)
    And('no conversation has been read', noConversationRead)
  })

  Scenario('the wait after wrong attempts blocks the form until it has elapsed', ({ Given, And, When, Then }) => {
    let attempts = 0
    Given('Kleia is locked behind the passphrase {string}', lockedBehind)
    And('my last attempt was answered with a wait of {int} seconds', async (_ctx, seconds: number) => {
      vi.useFakeTimers({
        toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'],
        now: NOW,
      })
      user = userEvent.setup({ advanceTimers: (ms) => vi.advanceTimersByTime(ms) })
      backend.state.backoffMs = seconds * 1000
      startKleia()
      await settle()
      await user.type(screen.getByLabelText('Passphrase'), 'wrong guess')
      await user.click(screen.getByRole('button', { name: 'Unlock' }))
      await settle()
      expect(screen.getByRole('alert')).toBeVisible()
      attempts = backend.state.unlockAttempts
    })
    When(
      'I submit the passphrase {string} {int} second later',
      async (_ctx, passphrase: string, seconds: number) => {
        await act(async () => {
          await vi.advanceTimersByTimeAsync(seconds * 1000)
        })
        const field = screen.getByLabelText('Passphrase')
        await user.clear(field)
        await user.type(field, `${passphrase}{Enter}`)
        await user.click(screen.getByRole('button', { name: 'Unlock' }))
        await settle()
      },
    )
    Then('no unlock attempt is sent', () => {
      expect(backend.state.unlockAttempts).toBe(attempts)
    })
    And('the unlock form still shows the wait', () => {
      expect(screen.getByRole('alert')).toBeVisible()
      expect(screen.getByRole('button', { name: 'Unlock' })).toBeDisabled()
    })
    And(
      'the {string} button is available again once {int} seconds have elapsed',
      async (_ctx, name: string, seconds: number) => {
        // One second of the wait already went by in the When step.
        await act(async () => {
          await vi.advanceTimersByTimeAsync((seconds - 1) * 1000)
        })
        await settle()
        expect(screen.getByRole('button', { name })).toBeEnabled()
      },
    )
  })

  Scenario('locking from the sidebar replaces the shell with the unlock screen', ({ Given, When, Then, And }) => {
    Given(
      'Kleia is unlocked and the conversation {string} is answering {string}',
      async (_ctx, title: string, text: string) => {
        backend.state.passphrase = 'correct horse'
        backend.state.decision = 'unlocked'
        backend.state.running = true
        backend.state.rows.push({ id: 'budget', title })
        backend.state.conversations.set('budget', [{ role: 'user', text }])
        await startUnlocked()
        await user.click(await screen.findByRole('button', { name: new RegExp(`^${title}`) }))
        expect(await screen.findByText(text)).toBeVisible()
      },
    )
    When('I lock Kleia from the sidebar', async () => {
      const side = sidebar()
      if (side === null) {
        throw new Error('the shell is not shown')
      }
      await user.click(within(side).getByRole('button', { name: 'Lock Kleia' }))
    })
    Then('Kleia is locked', async () => {
      await waitFor(() => {
        expect(backend.state.lockNowCalls).toBe(1)
      })
      expect(backend.state.decision).toBe('locked')
    })
    And('the unlock form asks for the passphrase', unlockForm)
    And('nothing of the shell is shown', noShell)
    And('the message {string} is not shown', notShown)
  })

  Scenario('the lock is turned on from the settings of an open Kleia', ({ Given, When, Then, And }) => {
    Given('Kleia was left unlocked and I have opened the Lock section of the settings', async () => {
      backend.state.decision = 'open'
      await openLockSection()
    })
    When('I turn the lock on with the passphrase {string} confirmed', async (_ctx, passphrase: string) => {
      const turnOn = form('Turn the lock on')
      await typeIn(within(turnOn).getByLabelText('New passphrase'), passphrase)
      await typeIn(within(turnOn).getByLabelText('Confirm the new passphrase'), passphrase)
      await user.click(within(turnOn).getByRole('button', { name: 'Turn the lock on' }))
    })
    Then('the passphrase {string} protects Kleia', protects)
    And('the unlock form asks for the passphrase', unlockForm)
    And('nothing of the shell is shown', noShell)
  })

  Scenario('the passphrase is changed from the settings', ({ Given, When, Then, And }) => {
    Given(
      'Kleia is unlocked behind the passphrase {string} and I have opened the Lock section of the settings',
      unlockedOnLockSection,
    )
    When(
      'I change the passphrase {string} to {string} confirmed',
      async (_ctx, current: string, next: string) => {
        const change = form('Change the passphrase')
        await typeIn(within(change).getByLabelText('Current passphrase'), current)
        await typeIn(within(change).getByLabelText('New passphrase'), next)
        await typeIn(within(change).getByLabelText('Confirm the new passphrase'), next)
        await user.click(within(change).getByRole('button', { name: 'Change the passphrase' }))
      },
    )
    Then('the passphrase {string} protects Kleia', protects)
    And('Kleia stays unlocked on the Lock section of the settings', () => {
      expect(backend.state.decision).toBe('unlocked')
      expect(sidebar()).toBeVisible()
      expect(screen.getByRole('heading', { level: 2, name: 'Lock' })).toBeVisible()
    })
  })

  Scenario('the lock is turned off from the settings', ({ Given, When, Then, And }) => {
    Given(
      'Kleia is unlocked behind the passphrase {string} and I have opened the Lock section of the settings',
      unlockedOnLockSection,
    )
    When('I turn the lock off with the passphrase {string}', async (_ctx, current: string) => {
      const turnOff = form('Turn the lock off')
      await typeIn(within(turnOff).getByLabelText('Current passphrase'), current)
      await user.click(within(turnOff).getByRole('button', { name: 'Turn the lock off' }))
    })
    Then('no passphrase protects Kleia', async () => {
      await waitFor(() => {
        expect(backend.state.decision).toBe('open')
      })
      expect(backend.state.passphrase).toBeUndefined()
    })
    And('the Lock section offers to turn the lock on', async () => {
      expect(await screen.findByRole('form', { name: 'Turn the lock on' })).toBeVisible()
    })
    And('the sidebar no longer offers to lock Kleia', () => {
      const side = sidebar()
      expect(side).not.toBeNull()
      if (side !== null) {
        expect(within(side).queryByRole('button', { name: 'Lock Kleia' })).toBeNull()
      }
    })
  })
})
