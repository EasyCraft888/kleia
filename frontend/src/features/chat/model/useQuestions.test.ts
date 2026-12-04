import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { QuestionView } from '../api/questions'
import { useQuestions } from './useQuestions'

const api = vi.hoisted(() => {
  const listeners: (() => void)[] = []
  return {
    listeners,
    pendingQuestions: vi.fn((): Promise<QuestionView[]> => Promise.resolve([])),
    onQuestionsChanged: vi.fn((listener: () => void) => {
      listeners.push(listener)
      return () => undefined
    }),
  }
})
vi.mock('../api/questions', () => ({
  pendingQuestions: api.pendingQuestions,
  onQuestionsChanged: api.onQuestionsChanged,
}))

function question(id: string): QuestionView {
  return { id, conversation: 'c1', tainted: false, message: 'Which folder?', schema: {}, askedAt: '' }
}

describe('useQuestions', () => {
  beforeEach(() => {
    api.listeners.length = 0
    api.pendingQuestions.mockReset()
  })

  it('keeps one empty list without a conversation, so a render is not new content', () => {
    const { result, rerender } = renderHook(() => useQuestions(undefined))
    const first = result.current
    rerender()
    expect(result.current).toBe(first)
    expect(api.pendingQuestions).not.toHaveBeenCalled()
  })

  it('keeps the list when a reload finds the same questions', async () => {
    api.pendingQuestions.mockImplementation(() => Promise.resolve([question('q1')]))
    const { result } = renderHook(() => useQuestions('c1'))
    await waitFor(() => {
      expect(result.current).toHaveLength(1)
    })
    const first = result.current
    await act(async () => {
      api.listeners.forEach((listener) => {
        listener()
      })
      await Promise.resolve()
    })
    expect(api.pendingQuestions).toHaveBeenCalledTimes(2)
    expect(result.current).toBe(first)
  })

  it('takes the new list when the questions change', async () => {
    api.pendingQuestions.mockImplementation(() => Promise.resolve([question('q1')]))
    const { result } = renderHook(() => useQuestions('c1'))
    await waitFor(() => {
      expect(result.current).toHaveLength(1)
    })
    api.pendingQuestions.mockImplementation(() => Promise.resolve([question('q1'), question('q2')]))
    await act(async () => {
      api.listeners.forEach((listener) => {
        listener()
      })
      await Promise.resolve()
    })
    expect(result.current.map((item) => item.id)).toEqual(['q1', 'q2'])
  })
})
