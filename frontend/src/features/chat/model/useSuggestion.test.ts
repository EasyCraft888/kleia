import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AgentEvent } from '../api/chat'
import { SUGGESTION_WINDOW_MS, useSuggestion } from './useSuggestion'

interface Hook {
  current: { observe: (event: AgentEvent) => void }
}

const emit = (result: Hook, event: Partial<AgentEvent>) => {
  act(() => {
    result.current.observe({ conversation: 'c1', kind: 'text', ...event })
  })
}

describe('useSuggestion', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 11, 5, 10, 0, 0))
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  const hook = (conversation: string | undefined = 'c1', running = false) =>
    renderHook(({ id, busy }) => useSuggestion(id, busy), { initialProps: { id: conversation, busy: running } })

  it('holds the suggestion that follows the end of a turn', () => {
    const { result } = hook()
    emit(result, { kind: 'finished' })
    emit(result, { kind: 'suggestion', text: 'Book the hotel' })
    expect(result.current.suggestion).toBe('Book the hotel')
  })

  it('ignores a suggestion without a finished turn, a second one, an empty one or another conversation', () => {
    const { result } = hook()
    emit(result, { kind: 'suggestion', text: 'Before the end' })
    expect(result.current.suggestion).toBeUndefined()
    emit(result, { kind: 'finished', conversation: 'c2' })
    emit(result, { kind: 'suggestion', conversation: 'c2', text: 'Elsewhere' })
    expect(result.current.suggestion).toBeUndefined()
    emit(result, { kind: 'finished' })
    emit(result, { kind: 'suggestion', text: '' })
    emit(result, { kind: 'suggestion', text: 'Once only' })
    expect(result.current.suggestion).toBeUndefined()
  })

  it('ignores a suggestion that comes after its window', () => {
    const { result } = hook()
    emit(result, { kind: 'finished' })
    vi.setSystemTime(Date.now() + SUGGESTION_WINDOW_MS + 1)
    emit(result, { kind: 'suggestion', text: 'Too late' })
    expect(result.current.suggestion).toBeUndefined()
  })

  it('drops the suggestion when a turn starts, another conversation opens, or the user dismisses it', () => {
    const { result, rerender } = hook()
    const suggest = () => {
      emit(result, { kind: 'finished' })
      emit(result, { kind: 'suggestion', text: 'Book the hotel' })
      expect(result.current.suggestion).toBe('Book the hotel')
    }
    suggest()
    rerender({ id: 'c1', busy: true })
    expect(result.current.suggestion).toBeUndefined()
    rerender({ id: 'c1', busy: false })
    expect(result.current.suggestion).toBeUndefined()

    suggest()
    rerender({ id: 'c2', busy: false })
    rerender({ id: 'c1', busy: false })
    expect(result.current.suggestion).toBeUndefined()

    suggest()
    act(() => {
      result.current.dismiss()
    })
    expect(result.current.suggestion).toBeUndefined()
  })
})
