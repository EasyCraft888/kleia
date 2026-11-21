import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useCostSummary } from './useCostSummary'

const backend = vi.hoisted(() => ({
  listeners: new Map<string, () => void>(),
  calls: [] as string[],
  fail: false,
}))

vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@wailsio/runtime')>()),
  Events: {
    On: (name: string, listener: () => void) => {
      backend.listeners.set(name, listener)
      return () => backend.listeners.delete(name)
    },
  },
}))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/costservice', () => ({
  Summary: (month: string) => {
    backend.calls.push(month)
    if (backend.fail) {
      return Promise.reject(new Error('down'))
    }
    return Promise.resolve({ month: month === '' ? '2026-11' : month, cost: backend.calls.length })
  },
}))

describe('useCostSummary', () => {
  it('refetches when the backend signals a conversation change, and stops on unmount', async () => {
    backend.calls = []
    const { result, unmount } = renderHook(() => useCostSummary(''))
    await waitFor(() => {
      expect(result.current.summary?.cost).toBe(1)
    })
    act(() => {
      backend.listeners.get('conversations:changed')?.()
    })
    await waitFor(() => {
      expect(result.current.summary?.cost).toBe(2)
    })
    unmount()
    expect(backend.listeners.has('conversations:changed')).toBe(false)
  })

  it('keeps the last summary and reports a failure', async () => {
    backend.calls = []
    backend.fail = true
    const { result } = renderHook(() => useCostSummary('2026-10'))
    await waitFor(() => {
      expect(result.current.failure).toBeInstanceOf(Error)
    })
    expect(result.current.summary).toBeUndefined()
    backend.fail = false
  })
})
