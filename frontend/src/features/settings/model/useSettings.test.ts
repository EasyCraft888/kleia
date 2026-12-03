import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { SettingsView } from '../api/settings'
import { useSettings } from './useSettings'

const api = vi.hoisted(() => ({
  loads: 0,
  // The settings the next load returns.
  defaultModel: 'ollama/qwen2.5:7b',
  // A load waiting for the test to let it answer.
  held: undefined as (() => void) | undefined,
  hold: false,
  listModels: vi.fn(() => Promise.resolve([])),
  listModules: vi.fn(() => Promise.resolve([])),
}))

vi.mock('../api/settings', () => ({
  loadSettings: () => {
    api.loads++
    const settings = { defaultModel: api.defaultModel } as SettingsView
    if (!api.hold) return Promise.resolve(settings)
    return new Promise<SettingsView>((resolve) => {
      api.held = () => {
        resolve(settings)
      }
    })
  },
  listModels: api.listModels,
  listModules: api.listModules,
}))

const loaded = async () => {
  const hook = renderHook(() => useSettings())
  await waitFor(() => {
    expect(hook.result.current.settings?.defaultModel).toBe('ollama/qwen2.5:7b')
  })
  return hook
}

describe('useSettings', () => {
  beforeEach(() => {
    api.loads = 0
    api.defaultModel = 'ollama/qwen2.5:7b'
    api.hold = false
    api.held = undefined
    api.listModels.mockClear()
    api.listModules.mockClear()
  })

  // What shows the result of a save (a provider's last test) never sees the
  // former settings once the save resolved.
  it('resolves a save once the settings it changed are loaded', async () => {
    const { result } = await loaded()
    api.hold = true
    api.defaultModel = 'anthropic/claude-opus-5-5'
    let done = false
    let saved: Promise<boolean> = Promise.resolve(false)
    act(() => {
      saved = result.current
        .run(() => Promise.resolve())
        .then((ok) => {
          done = true
          return ok
        })
    })
    await waitFor(() => {
      expect(api.held).toBeDefined()
    })
    expect(done).toBe(false)
    await act(async () => {
      api.held?.()
      expect(await saved).toBe(true)
    })
    expect(result.current.settings?.defaultModel).toBe('anthropic/claude-opus-5-5')
  })

  it('keeps the page failure through a check, and reloads the settings only', async () => {
    const { result } = await loaded()
    const refused = new Error('settings.invalid_url')
    await act(async () => {
      await result.current.run(() => Promise.reject(refused))
    })
    expect(result.current.failure).toBe(refused)
    const loads = api.loads
    const models = api.listModels.mock.calls.length
    await act(async () => {
      expect(await result.current.check(() => Promise.resolve())).toBe(true)
    })
    expect(result.current.failure).toBe(refused)
    expect(api.loads).toBe(loads + 1)
    expect(api.listModels.mock.calls.length).toBe(models)
    expect(api.listModules).toHaveBeenCalledTimes(1)

    const broken = new Error('cancelled')
    await act(async () => {
      expect(await result.current.check(() => Promise.reject(broken))).toBe(false)
    })
    expect(result.current.failure).toBe(broken)
  })
})
