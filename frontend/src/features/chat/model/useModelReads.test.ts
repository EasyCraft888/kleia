import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { SelectedModel } from '../api/chat'
import { useModelSelection } from './useModelReads'

const api = vi.hoisted(() => {
  const listeners: (() => void)[] = []
  return {
    listeners,
    selectedModel: vi.fn((): Promise<SelectedModel | null> => Promise.resolve(null)),
    onConversationSaved: vi.fn((listener: () => void) => {
      listeners.push(listener)
      return () => undefined
    }),
  }
})
vi.mock('../api/chat', () => ({ selectedModel: api.selectedModel, onConversationSaved: api.onConversationSaved }))

const SONNET: SelectedModel = { key: 'anthropic/claude-sonnet-4-5', reads: ['image'] }

describe('useModelSelection', () => {
  beforeEach(() => {
    api.listeners.length = 0
    api.selectedModel.mockReset()
  })

  it('is unknown while the selection loads: Send is not disabled', () => {
    api.selectedModel.mockReturnValue(new Promise(() => undefined))
    const { result } = renderHook(() => useModelSelection('c1'))
    expect(result.current).toEqual({ reads: undefined, model: undefined, configured: undefined })
  })

  it('stays unknown when the selection fails: only a definite answer disables Send', async () => {
    api.selectedModel.mockRejectedValue(new Error('backend down'))
    const { result } = renderHook(() => useModelSelection('c1'))
    await act(async () => {
      await Promise.resolve()
    })
    expect(api.selectedModel).toHaveBeenCalledWith('c1')
    expect(result.current.configured).toBeUndefined()
  })

  it('says no model is configured when the backend has none', async () => {
    api.selectedModel.mockResolvedValue(null)
    const { result } = renderHook(() => useModelSelection('c1'))
    await waitFor(() => {
      expect(result.current.configured).toBe(false)
    })
    expect(result.current.model).toBeUndefined()
    expect(result.current.reads).toBeUndefined()
  })

  it('gives the model, its reads and configured once one is selected', async () => {
    api.selectedModel.mockResolvedValue(SONNET)
    const { result } = renderHook(() => useModelSelection('c1'))
    await waitFor(() => {
      expect(result.current).toEqual({ reads: ['image'], model: 'anthropic/claude-sonnet-4-5', configured: true })
    })
  })

  it('reloads when a conversation is saved: a model added in the settings enables Send', async () => {
    api.selectedModel.mockResolvedValueOnce(null).mockResolvedValueOnce(SONNET)
    const { result } = renderHook(() => useModelSelection('c1'))
    await waitFor(() => {
      expect(result.current.configured).toBe(false)
    })
    act(() => {
      api.listeners.forEach((listener) => {
        listener()
      })
    })
    await waitFor(() => {
      expect(result.current.configured).toBe(true)
    })
  })
})
