import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import type { AgentEvent, ChatState } from '../api/chat'
import { useChat } from './useChat'

const api = vi.hoisted(() => {
  // The listeners useChat subscribes; an event is any object (the backend's data).
  const listeners: { event: (event: object) => void; saved: () => void } = {
    event: () => undefined,
    saved: () => undefined,
  }
  return {
    listeners,
    openChat: vi.fn<(id: string) => Promise<ChatState>>(),
    resumeChat: vi.fn<(id: string) => Promise<void>>(),
    sendMessage: vi.fn(() => Promise.resolve()),
    cancelChat: vi.fn(() => Promise.resolve(true)),
    cancelSubAgent: vi.fn(() => Promise.resolve(true)),
    forkConversation: vi.fn<(id: string, index: number, title: string) => Promise<string>>(),
    onAgentEvent: vi.fn((listener: (event: AgentEvent) => void) => {
      listeners.event = listener as (event: object) => void
      return () => undefined
    }),
    onConversationSaved: vi.fn((listener: () => void) => {
      listeners.saved = listener
      return () => undefined
    }),
  }
})
vi.mock('../api/chat', () => api)

// A conversation whose last answer failed with model.failed.
function failed(): ChatState {
  return {
    id: 'c1',
    title: 'My week',
    tainted: false,
    running: false,
    currency: 'EUR',
    messages: [
      { role: 'user', text: 'Summarise my week' },
      { role: 'assistant', text: '', failure: { code: 'model.failed', params: {} } },
    ],
  } as unknown as ChatState
}

function setup() {
  return renderHook(() =>
    useChat(
      'c1',
      () => Promise.resolve('c1'),
      () => undefined,
    ),
  )
}

beforeEach(() => {
  api.openChat.mockReset()
  api.resumeChat.mockReset()
  api.openChat.mockResolvedValue(failed())
})

// The request ends on an error, then the conversation is saved and reloaded.
async function finishedThenSaved(code: string, params: Record<string, string> = {}) {
  act(() => {
    api.listeners.event({ conversation: 'c1', kind: 'finished', error: { code, params } })
  })
  act(() => {
    api.listeners.saved()
  })
  await waitFor(() => {
    expect(api.openChat).toHaveBeenCalledTimes(2)
  })
}

it('keeps a live error the reloaded failed turn does not hold (F1-1)', async () => {
  const { result } = setup()
  await waitFor(() => {
    expect(result.current.thread.turns.at(-1)?.failure?.code).toBe('model.failed')
  })
  // A new message refused before it was added: the old marker is reloaded.
  await finishedThenSaved('attachment.unsupported_by_model', { name: 'cat.heic' })
  await waitFor(() => {
    expect(result.current.thread.error).toEqual({
      code: 'attachment.unsupported_by_model',
      params: { name: 'cat.heic' },
    })
  })
})

it('drops a live error the reloaded failed turn shows (F1-1)', async () => {
  const { result } = setup()
  await waitFor(() => {
    expect(result.current.thread.turns.at(-1)?.failure?.code).toBe('model.failed')
  })
  await finishedThenSaved('model.failed')
  await waitFor(() => {
    expect(result.current.thread.error).toBeUndefined()
  })
  expect(result.current.thread.turns.at(-1)?.failure?.code).toBe('model.failed')
})

it('keeps a live error whose params differ from the saved failure (F1-1)', async () => {
  const { result } = setup()
  await waitFor(() => {
    expect(result.current.thread.turns.at(-1)?.failure?.code).toBe('model.failed')
  })
  await finishedThenSaved('model.failed', { provider: 'openai' })
  await waitFor(() => {
    expect(result.current.thread.error).toEqual({ code: 'model.failed', params: { provider: 'openai' } })
  })
})

it('a refused resume restores the failed turn, even when the reload fails (F1-1)', async () => {
  const { result } = setup()
  await waitFor(() => {
    expect(result.current.thread.turns.at(-1)?.failure?.code).toBe('model.failed')
  })
  api.resumeChat.mockRejectedValue(new Error('refused', { cause: { code: 'agent.busy', params: {} } }))
  api.openChat.mockRejectedValue(new Error('unreachable'))
  act(() => {
    result.current.resume()
  })
  await waitFor(() => {
    expect(result.current.failure?.code).toBe('agent.busy')
  })
  await waitFor(() => {
    expect(api.openChat).toHaveBeenCalledTimes(2)
  })
  expect(result.current.thread.running).toBe(false)
  expect(result.current.thread.turns.at(-1)?.failure?.code).toBe('model.failed')
})

it('makes one copy when fork is clicked twice before the first ends (F1-7)', async () => {
  let finish: (id: string) => void = () => undefined
  api.forkConversation.mockReset()
  api.forkConversation.mockReturnValue(
    new Promise<string>((resolve) => {
      finish = resolve
    }),
  )
  const opened: string[] = []
  const { result } = renderHook(() =>
    useChat(
      'c1',
      () => Promise.resolve('c1'),
      (id) => {
        opened.push(id)
      },
    ),
  )
  act(() => {
    result.current.fork(1, 'My week (fork)')
    result.current.fork(1, 'My week (fork)')
  })
  expect(api.forkConversation).toHaveBeenCalledTimes(1)
  await act(async () => {
    finish('c2')
    await Promise.resolve()
  })
  expect(opened).toEqual(['c2'])
  // Once the first fork ended, another one is made.
  api.forkConversation.mockResolvedValue('c3')
  act(() => {
    result.current.fork(1, 'My week (fork)')
  })
  expect(api.forkConversation).toHaveBeenCalledTimes(2)
})

it('takes the new title of a conversation renamed while it runs (F1-7)', async () => {
  const { result } = setup()
  await waitFor(() => {
    expect(result.current.thread.title).toBe('My week')
  })
  act(() => {
    api.listeners.event({ conversation: 'c1', kind: 'text', text: 'Let me' })
  })
  api.openChat.mockResolvedValue({ ...failed(), title: 'Holidays', running: true })
  act(() => {
    api.listeners.saved()
  })
  await waitFor(() => {
    expect(result.current.thread.title).toBe('Holidays')
  })
  expect(result.current.thread.running).toBe(true)
})
