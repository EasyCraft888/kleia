import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { ProviderView } from '../api/settings'
import { useConnectionTest } from './useConnectionTest'

const ollama: ProviderView = {
  id: 'ollama',
  kind: 'openai',
  baseUrl: 'http://localhost:11434/v1',
  local: true,
  models: [],
  configured: true,
  keyRequired: false,
}

const tested = { ok: true, testedAt: '2026-12-03T10:42:00Z', models: ['qwen2.5:7b'] }
const testedOllama: ProviderView = { ...ollama, lastTest: tested }

describe('useConnectionTest', () => {
  it('tests a provider with no result once, and not again after a failing test', async () => {
    const onTest = vi.fn(() => Promise.resolve(false))
    const { result, rerender } = renderHook(({ provider }) => useConnectionTest(provider, true, onTest), {
      initialProps: { provider: ollama },
    })
    await waitFor(() => {
      expect(result.current.testing).toBe(false)
    })
    rerender({ provider: { ...ollama } })
    rerender({ provider: { ...ollama } })
    expect(onTest).toHaveBeenCalledTimes(1)
    expect(onTest).toHaveBeenCalledWith('ollama')
  })

  it('does not loop on a test that throws', async () => {
    const onTest = vi.fn(() => Promise.reject(new Error('broken')))
    const { result, rerender } = renderHook(({ provider }) => useConnectionTest(provider, true, onTest), {
      initialProps: { provider: ollama },
    })
    await waitFor(() => {
      expect(result.current.testing).toBe(false)
    })
    rerender({ provider: { ...ollama } })
    expect(onTest).toHaveBeenCalledTimes(1)
  })

  it('tests again when the address changes, never a provider already tested or not testable', async () => {
    const onTest = vi.fn(() => Promise.resolve(true))
    const { result, rerender } = renderHook(({ provider, testable }) => useConnectionTest(provider, testable, onTest), {
      initialProps: { provider: testedOllama, testable: true },
    })
    expect(onTest).not.toHaveBeenCalled()
    rerender({ provider: { ...ollama, baseUrl: 'http://nas:11434/v1' }, testable: false })
    expect(onTest).not.toHaveBeenCalled()
    rerender({ provider: { ...ollama, baseUrl: 'http://nas:11434/v1' }, testable: true })
    await waitFor(() => {
      expect(result.current.testing).toBe(false)
    })
    expect(onTest).toHaveBeenCalledTimes(1)
  })

  it('shows the test running until it answers', async () => {
    let answer: (ok: boolean) => void = () => undefined
    const onTest = vi.fn(
      () =>
        new Promise<boolean>((resolve) => {
          answer = resolve
        }),
    )
    const { result } = renderHook(() => useConnectionTest({ ...ollama, lastTest: tested }, true, onTest))
    expect(result.current.testing).toBe(false)
    act(() => {
      result.current.test()
    })
    expect(result.current.testing).toBe(true)
    await act(async () => {
      answer(true)
      await Promise.resolve()
    })
    expect(result.current.testing).toBe(false)
  })
})
