import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const backend = vi.hoisted(() => {
  const rejection = (code: string, params: Record<string, string> = {}) => new Error(code, { cause: { code, params } })
  const codes = Array.from({ length: 10 }, (_, i) => `CODE${String(i)}-ABCDE`)
  const state = {
    decision: 'unlocked',
    factor: 'none',
    platform: 'none',
    calls: [] as unknown[][],
    failure: undefined as Error | undefined,
  }
  const record =
    <T,>(method: string, result: () => T) =>
    (...args: unknown[]) => {
      state.calls.push([method, ...args])
      return state.failure === undefined ? Promise.resolve(result()) : Promise.reject(state.failure)
    }
  return {
    state,
    codes,
    rejection,
    lock: {
      State: () => Promise.resolve({ decision: state.decision, factor: state.factor, platform: state.platform }),
      Language: () => Promise.resolve(''),
      Unlock: record('Unlock', () => undefined),
      ChangePassphrase: record('ChangePassphrase', () => undefined),
      Disable: record('Disable', () => undefined),
      BeginTOTP: record('BeginTOTP', () => ({ secret: 'JBSWY3DPEHPK3PXP', uri: 'otpauth://totp/Kleia?secret=JBSWY3DPEHPK3PXP' })),
      ConfirmTOTP: record('ConfirmTOTP', () => {
        state.factor = 'totp'
        return codes
      }),
      BeginPlatform: record('BeginPlatform', () => undefined),
      ConfirmPlatform: record('ConfirmPlatform', () => {
        state.factor = 'platform'
        return codes
      }),
      ClearFactor: record('ClearFactor', () => {
        state.factor = 'none'
      }),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/lockservice', () => backend.lock)

import { LockProvider, LockSection, UnlockScreen } from './index'
import { factorAnswer } from './model/useCredentials'

const inProvider = (ui: React.ReactNode) => render(<LockProvider>{ui}</LockProvider>)
const calls = (method: string) => backend.state.calls.filter(([name]) => name === method)

beforeEach(() => {
  Object.assign(backend.state, { decision: 'unlocked', factor: 'none', platform: 'none', calls: [], failure: undefined })
})

describe('factorAnswer', () => {
  const typed = { passphrase: 'correct horse', code: ' 492039 ', recovery: false }
  it('answers nothing without a factor', () => {
    expect(factorAnswer(typed, 'none', 'unlock Kleia')).toEqual({ kind: '' })
  })
  it('answers the TOTP code, trimmed', () => {
    expect(factorAnswer(typed, 'totp', 'unlock Kleia')).toEqual({ kind: 'totp', code: '492039' })
  })
  it('answers the platform prompt with its reason', () => {
    expect(factorAnswer(typed, 'platform', 'unlock Kleia')).toEqual({ kind: 'platform', reason: 'unlock Kleia' })
  })
  it('answers a recovery code in place of either factor', () => {
    const recovery = { ...typed, code: '7K2QD-M9XPA', recovery: true }
    expect(factorAnswer(recovery, 'platform', 'unlock Kleia')).toEqual({ kind: 'recovery', code: '7K2QD-M9XPA' })
  })
})

describe('UnlockScreen with the platform authenticator', () => {
  it('prompts Touch ID with a localized reason, in the same call as the passphrase', async () => {
    Object.assign(backend.state, { decision: 'locked', factor: 'platform', platform: 'touch_id' })
    const user = userEvent.setup()
    inProvider(<UnlockScreen />)
    await user.type(screen.getByLabelText('Passphrase'), 'correct horse')
    await user.click(await screen.findByRole('button', { name: 'Unlock with Touch ID' }))
    await waitFor(() => {
      expect(calls('Unlock')).toEqual([
        ['Unlock', { passphrase: 'correct horse', factor: { kind: 'platform', reason: 'unlock Kleia' } }],
      ])
    })
  })

  it('labels the prompt for Windows Hello, and swaps it for a recovery code and back', async () => {
    Object.assign(backend.state, { decision: 'locked', factor: 'platform', platform: 'windows_hello' })
    const user = userEvent.setup()
    inProvider(<UnlockScreen />)
    expect(await screen.findByRole('button', { name: 'Unlock with Windows Hello' })).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Use a recovery code' }))
    expect(screen.getByLabelText('Recovery code')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Unlock' })).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Use Windows Hello' }))
    expect(screen.queryByLabelText('Recovery code')).toBeNull()
  })

  it('says when this machine has no platform authenticator', async () => {
    Object.assign(backend.state, { decision: 'locked', factor: 'platform', platform: 'none' })
    const user = userEvent.setup()
    inProvider(<UnlockScreen />)
    expect(await screen.findByText(/reports no Touch ID or Windows Hello/)).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Use a recovery code' }))
    expect(screen.getByRole('button', { name: 'Use the platform authenticator' })).toBeVisible()
  })

  it.each([
    ['lock.factor_wrong', 'Wrong code or confirmation for the second factor.'],
    ['lock.factor_unavailable', 'This second factor isn’t available on this computer.'],
  ])('shows %s from its code', async (code, message) => {
    Object.assign(backend.state, { decision: 'locked', factor: 'totp', failure: backend.rejection(code) })
    const user = userEvent.setup()
    inProvider(<UnlockScreen />)
    await user.type(await screen.findByLabelText('Code from the authenticator app'), '000000')
    await user.click(screen.getByRole('button', { name: 'Unlock' }))
    expect(await screen.findByText(message)).toBeVisible()
  })
})

describe('LockSection and the second factor', () => {
  it('enrolls Touch ID with a localized reason, then shows the recovery codes once', async () => {
    backend.state.platform = 'touch_id'
    const user = userEvent.setup()
    inProvider(<LockSection />)
    const form = await screen.findByRole('form', { name: 'Set up Touch ID' })
    await user.type(within(form).getByLabelText('Current passphrase'), 'correct horse')
    await user.click(within(form).getByRole('button', { name: 'Set up Touch ID' }))
    const list = await screen.findByRole('list', { name: 'Recovery codes' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(10)
    expect(backend.state.calls).toEqual([
      ['BeginPlatform', { passphrase: 'correct horse', factor: { kind: '' } }],
      ['ConfirmPlatform', 'set up Touch ID for Kleia'],
    ])
    await user.click(screen.getByRole('button', { name: 'I have saved these codes' }))
    expect(screen.queryByRole('list', { name: 'Recovery codes' })).toBeNull()
    expect(await screen.findByRole('form', { name: 'Remove the second factor' })).toBeVisible()
    expect(screen.queryByRole('form', { name: 'Set up Touch ID' })).toBeNull()
  })

  it('offers no platform enrollment when this machine has none', async () => {
    inProvider(<LockSection />)
    expect(await screen.findByRole('form', { name: 'Set up an authenticator app' })).toBeVisible()
    expect(screen.queryByRole('form', { name: /touch id|windows hello/i })).toBeNull()
    expect(screen.queryByRole('form', { name: 'Remove the second factor' })).toBeNull()
  })

  it('asks for the current factor to change the passphrase, remove the factor or turn the lock off', async () => {
    backend.state.factor = 'totp'
    const user = userEvent.setup()
    inProvider(<LockSection />)
    const change = await screen.findByRole('form', { name: 'Change the passphrase' })
    expect(within(change).getByLabelText('Code from the authenticator app')).toBeVisible()
    const off = screen.getByRole('form', { name: 'Turn the lock off' })
    await user.type(within(off).getByLabelText('Current passphrase'), 'correct horse')
    await user.click(within(off).getByRole('button', { name: 'Use a recovery code' }))
    await user.type(within(off).getByLabelText('Recovery code'), '7k2qd-m9xpa')
    await user.click(within(off).getByRole('button', { name: 'Turn the lock off' }))
    await waitFor(() => {
      expect(calls('Disable')).toEqual([
        ['Disable', { passphrase: 'correct horse', factor: { kind: 'recovery', code: '7k2qd-m9xpa' } }],
      ])
    })
    const remove = await screen.findByRole('form', { name: 'Remove the second factor' })
    await user.type(within(remove).getByLabelText('Current passphrase'), 'correct horse')
    await user.type(within(remove).getByLabelText('Code from the authenticator app'), '492039')
    await user.click(within(remove).getByRole('button', { name: 'Remove the second factor' }))
    await waitFor(() => {
      expect(calls('ClearFactor')).toEqual([
        ['ClearFactor', { passphrase: 'correct horse', factor: { kind: 'totp', code: '492039' } }],
      ])
    })
  })

  it('switches from Touch ID to an authenticator app, and abandoning keeps Touch ID', async () => {
    Object.assign(backend.state, { factor: 'platform', platform: 'touch_id' })
    const user = userEvent.setup()
    inProvider(<LockSection />)
    const setUp = await screen.findByRole('form', { name: 'Set up an authenticator app' })
    expect(within(setUp).getByText(/It replaces the second factor in use/)).toBeVisible()
    expect(within(setUp).getByText('Touch ID asks you to confirm once you submit.')).toBeVisible()
    expect(screen.queryByRole('form', { name: 'Set up Touch ID' })).toBeNull()
    await user.type(within(setUp).getByLabelText('Current passphrase'), 'correct horse')
    await user.click(within(setUp).getByRole('button', { name: 'Set up an authenticator app' }))
    expect(await screen.findByText('JBSWY3DPEHPK3PXP')).toBeVisible()
    expect(calls('BeginTOTP')).toEqual([
      ['BeginTOTP', { passphrase: 'correct horse', factor: { kind: 'platform', reason: 'confirm a change to the Kleia lock' } }],
    ])
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(await screen.findByRole('form', { name: 'Remove the second factor' })).toBeVisible()
    expect(calls('ConfirmTOTP')).toEqual([])
    expect(backend.state.factor).toBe('platform')
  })

  it('keeps the setup open when the code is refused', async () => {
    const user = userEvent.setup()
    inProvider(<LockSection />)
    const setUp = await screen.findByRole('form', { name: 'Set up an authenticator app' })
    await user.type(within(setUp).getByLabelText('Current passphrase'), 'correct horse')
    await user.click(within(setUp).getByRole('button', { name: 'Set up an authenticator app' }))
    await screen.findByText('JBSWY3DPEHPK3PXP')
    backend.state.failure = backend.rejection('lock.factor_wrong')
    await user.type(screen.getByLabelText('Code from the authenticator app'), '000000')
    await user.click(screen.getByRole('button', { name: 'Confirm the code' }))
    expect(await screen.findByText('Wrong code or confirmation for the second factor.')).toBeVisible()
    expect(screen.getByRole('img', { name: 'QR code of the authenticator app setup' })).toBeVisible()
  })
})
