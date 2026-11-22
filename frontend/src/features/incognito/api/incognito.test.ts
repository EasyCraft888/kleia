import { beforeEach, describe, expect, it, vi } from 'vitest'
import { isSilenced, setSilenced } from '@/shared/logging'

interface Runtime {
  listener: ((event: { data: unknown }) => void) | undefined
  off: ReturnType<typeof vi.fn>
  state: unknown
}

const runtime = vi.hoisted<Runtime>(() => ({ listener: undefined, off: vi.fn(), state: null }))

vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: (_name: string, listener: (event: { data: unknown }) => void) => {
      runtime.listener = listener
      return runtime.off
    },
  },
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/incognitoservice', () => ({
  State: () => Promise.resolve(runtime.state),
}))

import { followIncognitoLogs, silencesLogs } from './incognito'

const state = (active: boolean, logs: boolean) => ({
  Active: active,
  Switches: { AuditLog: true, History: true, Logs: logs },
})

describe('silencesLogs', () => {
  it.each([
    ['on, Logs in effect', state(true, true), true],
    ['on, Logs not in effect', state(true, false), false],
    ['off, Logs set', state(false, true), false],
    ['off', state(false, false), false],
    ['null', null, false],
    ['a string', 'x', false],
    ['no switches', { Active: true }, false],
    ['null switches', { Active: true, Switches: null }, false],
  ])('%s', (_name, payload, expected) => {
    expect(silencesLogs(payload)).toBe(expected)
  })
})

describe('followIncognitoLogs', () => {
  beforeEach(() => {
    runtime.listener = undefined
    runtime.state = state(false, true)
    setSilenced(false)
  })

  it('silences the logger on the event, and un-silences it when incognito ends', () => {
    followIncognitoLogs()
    runtime.listener?.({ data: state(true, true) })
    expect(isSilenced()).toBe(true)
    runtime.listener?.({ data: state(false, true) })
    expect(isSilenced()).toBe(false)
  })

  it('uses the frozen switch of the payload', () => {
    followIncognitoLogs()
    runtime.listener?.({ data: state(true, false) })
    expect(isSilenced()).toBe(false)
  })

  it('applies the state of a start made in incognito', async () => {
    runtime.state = state(true, true)
    followIncognitoLogs()
    await vi.waitFor(() => {
      expect(isSilenced()).toBe(true)
    })
  })

  it('stops following', () => {
    followIncognitoLogs()()
    expect(runtime.off).toHaveBeenCalled()
  })
})
