import { act, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { ChatView } from './ChatView'

const backend = vi.hoisted(() => {
  const listeners = new Set<(event: { data: unknown }) => void>()
  return {
    listeners,
    emit(data: object) {
      listeners.forEach((listener) => {
        listener({ data: { conversation: 'c1', ...data } })
      })
    },
    service: {
      Open: vi.fn(() =>
        Promise.resolve({
          id: 'c1',
          title: 'My week',
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: [
            { role: 'user', text: 'Summarise my week' },
            { role: 'assistant', text: '', failure: { code: 'model.failed' } },
          ],
        }),
      ),
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn(() => Promise.resolve(true)),
      Resume: vi.fn(() => Promise.resolve()),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      if (name !== 'agent:event') {
        return () => undefined
      }
      backend.listeners.add(listener)
      return () => backend.listeners.delete(listener)
    },
  },
}))

const WINDOW = 400
const READING = 500

/** jsdom does no layout: the thread's scroll geometry is faked, clamped as a browser does. */
function layout(section: HTMLElement) {
  const page = { scrollHeight: 2000, scrollTop: 0 }
  const bottom = () => page.scrollHeight - WINDOW
  Object.defineProperty(section, 'scrollHeight', { configurable: true, get: () => page.scrollHeight })
  Object.defineProperty(section, 'clientHeight', { configurable: true, value: WINDOW })
  Object.defineProperty(section, 'scrollTop', {
    configurable: true,
    get: () => page.scrollTop,
    set: (value: number) => {
      page.scrollTop = Math.min(Math.max(0, value), bottom())
    },
  })
  return {
    page,
    bottom,
    scrollTo(position: number) {
      section.scrollTop = position
      fireEvent.scroll(section)
    },
  }
}

it('Retry follows the thread again, and "New messages" leaves the focus on the thread (F1-10)', async () => {
  const user = userEvent.setup()
  render(
    <ChatView
      conversationId="c1"
      createConversation={() => Promise.resolve('c1')}
      onConversationCreated={vi.fn()}
      onShowSources={vi.fn()}
    />,
  )
  const retry = await screen.findByRole('button', { name: 'Retry' })
  const thread = screen.getByRole('region', { name: 'Conversation' })
  const geometry = layout(thread)
  geometry.scrollTo(READING)

  await user.click(retry)
  expect(backend.service.Resume).toHaveBeenCalledWith('c1')
  expect(geometry.page.scrollTop).toBe(geometry.bottom())

  geometry.scrollTo(READING)
  act(() => {
    geometry.page.scrollHeight += 200
    backend.emit({ kind: 'text', text: 'Four tasks' })
  })
  expect(geometry.page.scrollTop).toBe(READING)
  await user.click(screen.getByRole('button', { name: 'New messages' }))
  expect(geometry.page.scrollTop).toBe(geometry.bottom())
  expect(screen.queryByRole('button', { name: 'New messages' })).toBeNull()
  expect(thread).toHaveFocus()
})
