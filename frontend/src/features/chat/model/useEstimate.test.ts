import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AttachmentRef, MessageEstimate } from '../api/chat'
import { ESTIMATE_DELAY_MS, useEstimate } from './useEstimate'

const api = vi.hoisted(() => {
  const pending: { text: string; resolve: (e: MessageEstimate) => void }[] = []
  return {
    pending,
    estimateMessage: vi.fn(
      (_conversation: string, text: string) =>
        new Promise<MessageEstimate>((resolve) => {
          pending.push({ text, resolve })
        }),
    ),
  }
})
vi.mock('../api/chat', () => ({ estimateMessage: api.estimateMessage }))

const estimate = (tokens: number): MessageEstimate => ({
  tokens,
  attachments: [],
  contextTokens: 0,
  window: 0,
  exceedsWindow: false,
  cost: 0,
  priced: false,
  local: false,
  currency: 'USD',
})

const NONE: AttachmentRef[] = []

function setup(text: string, model = 'p/m') {
  return renderHook(({ text, model }: { text: string; model: string }) => useEstimate('c1', text, NONE, model), {
    initialProps: { text, model },
  })
}

// Waits out the debounce, then lets the answers settle.
async function elapse() {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ESTIMATE_DELAY_MS)
  })
}

async function answer(i: number, tokens: number) {
  await act(async () => {
    api.pending[i]?.resolve(estimate(tokens))
    await Promise.resolve()
  })
}

describe('useEstimate', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    api.pending.length = 0
    api.estimateMessage.mockClear()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('keeps the answer to the last request when two come back out of order', async () => {
    const { result, rerender } = setup('a')
    await elapse()
    rerender({ text: 'ab', model: 'p/m' })
    await elapse()
    expect(api.pending.map((p) => p.text)).toEqual(['a', 'ab'])
    await answer(1, 20)
    await answer(0, 10)
    expect(result.current?.tokens).toBe(20)
  })

  it('shows no estimate of a previous message once the message was emptied', async () => {
    const { result, rerender } = setup('first')
    await elapse()
    await answer(0, 10)
    expect(result.current?.tokens).toBe(10)
    rerender({ text: '', model: 'p/m' })
    expect(result.current).toBeUndefined()
    rerender({ text: 'second', model: 'p/m' })
    expect(result.current).toBeUndefined()
    await elapse()
    await answer(1, 30)
    expect(result.current?.tokens).toBe(30)
  })

  it('asks again when the model changes, and not for an empty message', async () => {
    const { rerender } = setup('')
    await elapse()
    expect(api.estimateMessage).not.toHaveBeenCalled()
    rerender({ text: 'hi', model: 'p/m' })
    await elapse()
    rerender({ text: 'hi', model: 'p/other' })
    await elapse()
    expect(api.estimateMessage).toHaveBeenCalledTimes(2)
  })
})
