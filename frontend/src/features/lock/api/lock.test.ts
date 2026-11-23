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
}))

import { changePassphrase, disable, parseLock, readLock, readLockLanguage, unlock } from './lock'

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

  it('sends the passphrase without a second factor', async () => {
    service.calls = []
    await unlock('correct horse')
    await changePassphrase('correct horse', 'battery staple')
    await disable('battery staple')
    const none = { kind: '' }
    expect(service.calls).toEqual([
      ['Unlock', { passphrase: 'correct horse', factor: none }],
      ['ChangePassphrase', { passphrase: 'correct horse', factor: none }, 'battery staple'],
      ['Disable', { passphrase: 'battery staple', factor: none }],
    ])
  })
})
