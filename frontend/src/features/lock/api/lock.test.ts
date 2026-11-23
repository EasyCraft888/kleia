import { describe, expect, it, vi } from 'vitest'

interface Service {
  state: unknown
  language: string
  calls: unknown[][]
}

const service = vi.hoisted<Service>(() => ({ state: null, language: '', calls: [] }))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/lockservice', () => ({
  State: () => Promise.resolve(service.state),
  Language: () => Promise.resolve(service.language),
  Unlock: (...args: unknown[]) => {
    service.calls.push(['Unlock', ...args])
    return Promise.resolve()
  },
  ChangePassphrase: (...args: unknown[]) => {
    service.calls.push(['ChangePassphrase', ...args])
    return Promise.resolve()
  },
  Disable: (...args: unknown[]) => {
    service.calls.push(['Disable', ...args])
    return Promise.resolve()
  },
  BeginTOTP: (...args: unknown[]) => {
    service.calls.push(['BeginTOTP', ...args])
    return Promise.resolve({ secret: 'JBSWY3DPEHPK3PXP', uri: 'otpauth://totp/Kleia?secret=JBSWY3DPEHPK3PXP' })
  },
  ConfirmTOTP: (...args: unknown[]) => {
    service.calls.push(['ConfirmTOTP', ...args])
    return Promise.resolve(['7K2QD-M9XPA'])
  },
  BeginPlatform: (...args: unknown[]) => {
    service.calls.push(['BeginPlatform', ...args])
    return Promise.resolve()
  },
  ConfirmPlatform: (...args: unknown[]) => {
    service.calls.push(['ConfirmPlatform', ...args])
    return Promise.resolve(null)
  },
  ClearFactor: (...args: unknown[]) => {
    service.calls.push(['ClearFactor', ...args])
    return Promise.resolve()
  },
}))

import {
  beginPlatform,
  beginTOTP,
  changePassphrase,
  clearFactor,
  confirmPlatform,
  confirmTOTP,
  disable,
  parseLock,
  readLock,
  readLockLanguage,
  unlock,
} from './lock'

describe('parseLock', () => {
  it('reads the state the backend sends', () => {
    expect(parseLock({ decision: 'unlocked', factor: 'totp', platform: 'touch_id' })).toEqual({
      decision: 'unlocked',
      factor: 'totp',
      platform: 'touch_id',
    })
  })

  it('reads a missing factor and platform as none', () => {
    expect(parseLock({ decision: 'open' })).toEqual({ decision: 'open', factor: 'none', platform: 'none' })
  })

  it.each([null, undefined, 'open', 42, {}, { decision: 'opened' }, { decision: 1 }, { Decision: 'open' }])(
    'reads anything malformed (%j) as locked',
    (raw) => {
      expect(parseLock(raw).decision).toBe('locked')
    },
  )
})

describe('the lock service', () => {
  it('reads the state, malformed as locked', async () => {
    service.state = { decision: 'surprise' }
    await expect(readLock()).resolves.toMatchObject({ decision: 'locked' })
  })

  it('reads the language override, an unknown one as the system language', async () => {
    service.language = 'fr'
    await expect(readLockLanguage()).resolves.toBe('fr')
    service.language = 'de'
    await expect(readLockLanguage()).resolves.toBe('')
  })

  it('sends the passphrase and the factor answer in one call', async () => {
    service.calls = []
    const none = { kind: '' as const }
    const totp = { kind: 'totp' as const, code: '492039' }
    await unlock({ passphrase: 'correct horse', factor: totp })
    await changePassphrase({ passphrase: 'correct horse', factor: none }, 'battery staple')
    await disable({ passphrase: 'battery staple', factor: none })
    expect(service.calls).toEqual([
      ['Unlock', { passphrase: 'correct horse', factor: totp }],
      ['ChangePassphrase', { passphrase: 'correct horse', factor: none }, 'battery staple'],
      ['Disable', { passphrase: 'battery staple', factor: none }],
    ])
  })

  it('enrolls, switches and clears the second factor', async () => {
    service.calls = []
    const current = { passphrase: 'correct horse', factor: { kind: 'recovery' as const, code: '7K2QD-M9XPA' } }
    await expect(beginTOTP(current)).resolves.toEqual({
      secret: 'JBSWY3DPEHPK3PXP',
      uri: 'otpauth://totp/Kleia?secret=JBSWY3DPEHPK3PXP',
    })
    await expect(confirmTOTP('492039')).resolves.toEqual(['7K2QD-M9XPA'])
    await beginPlatform(current)
    await expect(confirmPlatform('set up Touch ID for Kleia')).resolves.toEqual([])
    await clearFactor(current)
    expect(service.calls.map(([method]) => method)).toEqual([
      'BeginTOTP',
      'ConfirmTOTP',
      'BeginPlatform',
      'ConfirmPlatform',
      'ClearFactor',
    ])
    expect(service.calls[3]).toEqual(['ConfirmPlatform', 'set up Touch ID for Kleia'])
  })
})
