import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, type MockInstance, vi } from 'vitest'
import { App } from './App'
import { LockGate } from './LockGate'

// In-memory lock behind the generated LockService bindings (E21-1 to E21-4),
// the same harness as lock.feature.test.tsx extended with the second factor.
// It applies the transition table of the epic's ADR for the methods the
// interface calls, and rejects the way the Wails runtime does: an Error whose
// cause is the { code, params } payload. Shapes follow the
// generated binding: LockStateView, LockCredentialsView, FactorAnswerView and
// TOTPEnrollmentView carry lowercase JSON tags.
const backend = vi.hoisted(() => {
  type Decision = 'undecided' | 'open' | 'locked' | 'unlocked'
  type Factor = 'none' | 'totp' | 'platform'
  type Platform = 'none' | 'touch_id' | 'windows_hello'
  interface FactorAnswer {
    kind: '' | 'totp' | 'recovery' | 'platform'
    code: string
    reason: string
  }
  interface Credentials {
    passphrase: string
    factor?: FactorAnswer
  }
  // Fixtures: the enrollment the backend hands out and its recovery codes.
  const SECRET = 'JBSWY3DPEHPK3PXP'
  const URI = `otpauth://totp/Kleia?secret=${SECRET}&issuer=Kleia&algorithm=SHA1&digits=6&period=30`
  const RECOVERY_CODES = [
    '7K2QD-M9XPA',
    'H4N8R-2WCZT',
    'QX5MB-7J3KD',
    'B9T2V-HR6NP',
    '3FWQ8-ZKD4M',
    'N6CJX-5TB2R',
    'VD7HM-Q8W3K',
    '2RZ5P-JX9CT',
    'M8KB4-FN6WD',
    'T3PQ7-VH2ZX',
  ]
  const rejection = (code: string, params: Record<string, string> = {}) => new Error(code, { cause: { code, params } })
  const state = {
    decision: 'undecided' as Decision,
    passphrase: undefined as string | undefined,
    factor: 'none' as Factor,
    platform: 'none' as Platform,
    // The code the owner's authenticator app shows right now. Set by the
    // Background, which runs before BeforeEachScenario: reset() keeps it.
    totpCode: '',
    pendingTOTP: false,
    recovery: [] as string[],
    unlockCalls: [] as Credentials[],
  }
  // Passphrase first, then the enrolled factor or a recovery code (consumed).
  const checks = (current: Credentials): Error | undefined => {
    if (current.passphrase !== state.passphrase) {
      return rejection('lock.passphrase_wrong')
    }
    if (state.factor === 'none') {
      return undefined
    }
    const answer = current.factor
    if (answer?.kind === 'recovery') {
      const index = state.recovery.indexOf(answer.code.trim().toUpperCase())
      if (index < 0) {
        return rejection('lock.factor_wrong')
      }
      state.recovery.splice(index, 1)
      return undefined
    }
    if (state.factor === 'totp' && answer?.kind === 'totp' && answer.code === state.totpCode) {
      return undefined
    }
    if (state.factor === 'platform' && answer?.kind === 'platform') {
      return state.platform === 'none'
        ? rejection('lock.factor_unavailable', { os: 'linux', method: 'platform' })
        : undefined
    }
    return rejection('lock.factor_wrong')
  }
  const unlockedOnly = () => {
    if (state.decision === 'unlocked') {
      return undefined
    }
    return rejection(state.decision === 'locked' ? 'lock.locked' : 'lock.not_enabled')
  }
  return {
    state,
    SECRET,
    URI,
    RECOVERY_CODES,
    reset() {
      state.decision = 'undecided'
      state.passphrase = undefined
      state.factor = 'none'
      state.platform = 'none'
      state.pendingTOTP = false
      state.recovery = []
      state.unlockCalls = []
    },
    lock: {
      State: () => Promise.resolve({ decision: state.decision, factor: state.factor, platform: state.platform }),
      Language: () => Promise.resolve(''),
      Decline: () => Promise.reject(rejection('lock.already_enabled')),
      SetPassphrase: () => Promise.reject(rejection('lock.already_enabled')),
      Unlock: (credentials: Credentials) => {
        state.unlockCalls.push(credentials)
        if (state.decision !== 'locked') {
          return Promise.resolve()
        }
        const refused = checks(credentials)
        if (refused !== undefined) {
          return Promise.reject(refused)
        }
        state.decision = 'unlocked'
        return Promise.resolve()
      },
      LockNow: () => {
        state.pendingTOTP = false
        if (state.decision === 'unlocked') {
          state.decision = 'locked'
        }
        return Promise.resolve()
      },
      ChangePassphrase: (current: Credentials, next: string) => {
        const refused = unlockedOnly() ?? checks(current)
        if (refused !== undefined) {
          return Promise.reject(refused)
        }
        state.pendingTOTP = false
        state.passphrase = next
        return Promise.resolve()
      },
      Disable: (current: Credentials) => {
        const refused = unlockedOnly() ?? checks(current)
        if (refused !== undefined) {
          return Promise.reject(refused)
        }
        state.pendingTOTP = false
        state.passphrase = undefined
        state.factor = 'none'
        state.recovery = []
        state.decision = 'open'
        return Promise.resolve()
      },
      BeginTOTP: (current: Credentials) => {
        const refused = unlockedOnly() ?? checks(current)
        if (refused !== undefined) {
          return Promise.reject(refused)
        }
        state.pendingTOTP = true
        return Promise.resolve({ secret: SECRET, uri: URI })
      },
      ConfirmTOTP: (code: string) => {
        const refused = unlockedOnly()
        if (refused !== undefined) {
          return Promise.reject(refused)
        }
        if (!state.pendingTOTP) {
          return Promise.reject(rejection('lock.not_enrolled', { method: 'totp' }))
        }
        if (code.trim() !== state.totpCode) {
          return Promise.reject(rejection('lock.factor_wrong'))
        }
        state.pendingTOTP = false
        state.factor = 'totp'
        state.recovery = [...RECOVERY_CODES]
        return Promise.resolve([...RECOVERY_CODES])
      },
      BeginPlatform: (current: Credentials) => {
        const refused = unlockedOnly() ?? checks(current)
        if (refused !== undefined) {
          return Promise.reject(refused)
        }
        if (state.platform === 'none') {
          return Promise.reject(rejection('lock.factor_unavailable', { os: 'linux', method: 'platform' }))
        }
        return Promise.resolve()
      },
      ConfirmPlatform: () => Promise.reject(rejection('lock.not_enrolled', { method: 'platform' })),
      ClearFactor: (current: Credentials) => {
        const refused = unlockedOnly() ?? checks(current)
        if (refused !== undefined) {
          return Promise.reject(refused)
        }
        if (state.factor === 'none') {
          return Promise.reject(rejection('lock.not_enrolled', { method: 'none' }))
        }
        state.factor = 'none'
        state.recovery = []
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/lockservice', () => backend.lock)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => ({
  Open: (id: string) =>
    Promise.resolve({ id, title: '', tainted: false, running: false, messages: [], currency: 'EUR' }),
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice', () => ({
  List: () => Promise.resolve([]),
  Search: () => Promise.resolve([]),
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => ({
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
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => ({
  List: () => Promise.resolve([]),
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))

const feature = await loadFeature('./lock-factor.feature')

const sidebar = () => screen.queryByRole('navigation', { name: 'Sidebar' })
const form = (name: string) => screen.getByRole('form', { name })

function startKleia() {
  render(
    <LockGate>
      <App />
    </LockGate>,
  )
}

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  // Every way a request could leave the window: the QR code is drawn locally.
  // The Wails runtime talks to its own origin (window.location.origin), which
  // is Kleia itself; any other origin is a request that left Kleia.
  let fetchSpy = vi.fn()
  let xhrSpy: MockInstance<XMLHttpRequest['open']>
  BeforeEachScenario(() => {
    backend.reset()
    user = userEvent.setup()
    fetchSpy = vi.fn(() => Promise.reject(new Error('no Wails backend in tests')))
    vi.stubGlobal('fetch', fetchSpy)
    xhrSpy = vi.spyOn(XMLHttpRequest.prototype, 'open')
  })
  AfterEachScenario(() => {
    vi.unstubAllGlobals()
    xhrSpy.mockRestore()
  })

  const openLockSection = async () => {
    startKleia()
    await waitFor(() => {
      expect(screen.getByRole('main')).toBeVisible()
    })
    const side = sidebar()
    if (side === null) {
      throw new Error('the shell is not shown')
    }
    await user.click(within(side).getByRole('button', { name: 'Settings' }))
    const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
    await user.click(within(nav).getByRole('button', { name: 'Lock' }))
    await screen.findByRole('heading', { level: 2, name: 'Lock' })
  }
  const unlockedBehind = (passphrase: string) => {
    backend.state.passphrase = passphrase
    backend.state.decision = 'unlocked'
  }
  // Inside the shell, jsdom has no layout: the side panel's resize handle
  // catches the pointer, so a click does not focus a field. Focus it, then
  // type without the click (as lock.feature.test.tsx does).
  const typeIn = async (field: HTMLElement, text: string) => {
    act(() => {
      field.focus()
    })
    await user.type(field, text, { skipClick: true })
  }
  const setUpAuthenticatorApp = async (passphrase: string) => {
    const setUp = form('Set up an authenticator app')
    await typeIn(within(setUp).getByLabelText('Current passphrase'), passphrase)
    await user.click(within(setUp).getByRole('button', { name: 'Set up an authenticator app' }))
  }
  const startedSettingUp = async (passphrase: string) => {
    unlockedBehind(passphrase)
    await openLockSection()
    await setUpAuthenticatorApp(passphrase)
    expect(await screen.findByText(backend.SECRET)).toBeVisible()
  }
  const confirmSetUp = async (code: string) => {
    await typeIn(screen.getByLabelText('Code from the authenticator app'), code)
    await user.click(screen.getByRole('button', { name: 'Confirm the code' }))
  }
  const recoveryCodesShown = async () => {
    const list = await screen.findByRole('list', { name: 'Recovery codes' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(10)
    for (const code of backend.RECOVERY_CODES) {
      expect(within(list).getByText(code)).toBeVisible()
    }
  }
  const lockedBehindFactor = (passphrase: string, factor: 'totp' | 'platform') => {
    backend.state.passphrase = passphrase
    backend.state.factor = factor
    backend.state.recovery = [...backend.RECOVERY_CODES]
    backend.state.decision = 'locked'
  }
  const unlockForm = async () => {
    expect(await screen.findByLabelText('Passphrase')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Unlock' })).toBeVisible()
  }
  const unlocked = async () => {
    await waitFor(() => {
      expect(backend.state.decision).toBe('unlocked')
    })
  }
  const shellShown = async () => {
    expect(await screen.findByRole('main')).toBeVisible()
    expect(sidebar()).toBeVisible()
    expect(screen.queryByLabelText('Passphrase')).toBeNull()
  }

  Background(({ Given }) => {
    Given('the authenticator app currently shows the code {string}', (_ctx, code: string) => {
      backend.state.totpCode = code
    })
  })

  Scenario('starting a TOTP enrollment shows the secret as text and as a QR code', ({ Given, When, Then, And }) => {
    Given(
      'Kleia is unlocked behind the passphrase {string} and I have opened the Lock section of the settings',
      async (_ctx, passphrase: string) => {
        unlockedBehind(passphrase)
        await openLockSection()
      },
    )
    When('I set up an authenticator app with the passphrase {string}', async (_ctx, passphrase: string) => {
      await setUpAuthenticatorApp(passphrase)
    })
    Then('the secret {string} is shown as text', async (_ctx, secret: string) => {
      expect(await screen.findByText(secret)).toBeVisible()
    })
    And('a QR code of the setup is shown', () => {
      expect(screen.getByRole('img', { name: 'QR code of the authenticator app setup' })).toBeVisible()
    })
    And('no request has left Kleia', () => {
      // A data: or blob: URL (an inline image) is drawn in the window.
      const origin = (target: unknown) => {
        const url = new URL(String(target), window.location.href)
        return url.protocol === 'data:' || url.protocol === 'blob:' ? window.location.origin : url.origin
      }
      const targets = [
        ...fetchSpy.mock.calls.map((call: unknown[]) => call[0]),
        ...xhrSpy.mock.calls.map((call) => call[1]),
        ...Array.from(document.querySelectorAll('[src], [href]'), (e) => e.getAttribute('src') ?? e.getAttribute('href')),
      ]
      for (const target of targets) {
        expect(origin(target)).toBe(window.location.origin)
      }
    })
    And('Kleia is still protected by the passphrase alone', () => {
      expect(backend.state.factor).toBe('none')
      expect(backend.state.pendingTOTP).toBe(true)
    })
  })

  Scenario('confirming the TOTP enrollment reveals the ten recovery codes', ({ Given, When, Then, And }) => {
    Given(
      'Kleia is unlocked behind the passphrase {string} and I have started setting up an authenticator app',
      async (_ctx, passphrase: string) => {
        await startedSettingUp(passphrase)
      },
    )
    When('I confirm the setup with the code {string}', async (_ctx, code: string) => {
      await confirmSetUp(code)
    })
    Then('the authenticator app protects Kleia', async () => {
      await waitFor(() => {
        expect(backend.state.factor).toBe('totp')
      })
    })
    And('the ten recovery codes are shown', recoveryCodesShown)
  })

  Scenario('the recovery codes are not shown again once saved', ({ Given, When, Then, And }) => {
    Given(
      'Kleia is unlocked behind the passphrase {string} and the ten recovery codes of a new authenticator app are shown',
      async (_ctx, passphrase: string) => {
        await startedSettingUp(passphrase)
        await confirmSetUp(backend.state.totpCode)
        await recoveryCodesShown()
      },
    )
    When('I confirm that I have saved the recovery codes', async () => {
      await user.click(screen.getByRole('button', { name: 'I have saved these codes' }))
    })
    Then('no recovery code is shown', async () => {
      await waitFor(() => {
        expect(screen.queryByRole('list', { name: 'Recovery codes' })).toBeNull()
      })
      for (const code of backend.RECOVERY_CODES) {
        expect(screen.queryByText(code)).toBeNull()
      }
    })
    And('the Lock section offers to remove the second factor', async () => {
      expect(await screen.findByRole('form', { name: 'Remove the second factor' })).toBeVisible()
      expect(screen.getByRole('heading', { level: 2, name: 'Lock' })).toBeVisible()
    })
  })

  Scenario('unlocking with the passphrase and a code from the authenticator app', ({ Given, When, Then, And }) => {
    Given(
      'Kleia is locked behind the passphrase {string} and the authenticator app',
      async (_ctx, passphrase: string) => {
        lockedBehindFactor(passphrase, 'totp')
        startKleia()
        await unlockForm()
      },
    )
    When(
      'I unlock with the passphrase {string} and the code {string}',
      async (_ctx, passphrase: string, code: string) => {
        await user.type(screen.getByLabelText('Passphrase'), passphrase)
        await user.type(screen.getByLabelText('Code from the authenticator app'), code)
        await user.click(screen.getByRole('button', { name: 'Unlock' }))
      },
    )
    Then('Kleia is unlocked', async () => {
      await unlocked()
      // One call carries the passphrase and the factor (no half-unlocked state).
      expect(backend.state.unlockCalls).toHaveLength(1)
    })
    And('the shell is shown', shellShown)
  })

  Scenario('unlocking with a recovery code instead of the authenticator app', ({ Given, When, Then, And }) => {
    Given(
      'Kleia is locked behind the passphrase {string} and the authenticator app',
      async (_ctx, passphrase: string) => {
        lockedBehindFactor(passphrase, 'totp')
        startKleia()
        await unlockForm()
      },
    )
    When(
      'I unlock with the passphrase {string} and the recovery code {string}',
      async (_ctx, passphrase: string, code: string) => {
        await user.type(screen.getByLabelText('Passphrase'), passphrase)
        await user.click(screen.getByRole('button', { name: 'Use a recovery code' }))
        await user.type(await screen.findByLabelText('Recovery code'), code)
        await user.click(screen.getByRole('button', { name: 'Unlock' }))
      },
    )
    Then('Kleia is unlocked', async () => {
      await unlocked()
      expect(backend.state.unlockCalls).toHaveLength(1)
    })
    And('the shell is shown', shellShown)
  })

  Scenario(
    'the platform prompt is hidden when this machine has no platform authenticator',
    ({ Given, And, When, Then }) => {
      Given(
        'Kleia is locked behind the passphrase {string} and the platform authenticator',
        (_ctx, passphrase: string) => {
          lockedBehindFactor(passphrase, 'platform')
        },
      )
      And('this machine reports no platform authenticator', () => {
        backend.state.platform = 'none'
      })
      When('Kleia starts', startKleia)
      Then('the unlock form asks for the passphrase', unlockForm)
      And('no Touch ID or Windows Hello action is offered', () => {
        expect(screen.queryByRole('button', { name: /touch id|windows hello/i })).toBeNull()
      })
      And('the unlock form offers to {string}', (_ctx, name: string) => {
        expect(screen.getByRole('button', { name })).toBeVisible()
      })
    },
  )
})
