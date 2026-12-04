import { render, screen, within } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { ChatView } from './ChatView'

// The conversation the backend opens: a request runs, and the scenario
// decides whether the forkable answer is the one being written.
const backend = vi.hoisted(() => {
  const opened = { messages: [] as unknown[] }
  return {
    opened,
    Open: vi.fn(() =>
      Promise.resolve({
        id: 'c1',
        title: 'Trip',
        tainted: false,
        running: true,
        currency: 'EUR',
        messages: opened.messages,
      }),
    ),
    Send: vi.fn(() => Promise.resolve()),
    Cancel: vi.fn(() => Promise.resolve(true)),
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => undefined },
}))

const view = () =>
  render(
    <ChatView
      conversationId="c1"
      createConversation={() => Promise.resolve('c1')}
      onConversationCreated={vi.fn()}
      onShowSources={vi.fn()}
    />,
  )

it('offers to fork from an earlier answer while another turn runs (ADR 0091)', async () => {
  backend.opened.messages = [
    { index: 0, role: 'user', text: 'Plan a trip' },
    { index: 1, role: 'assistant', text: 'Lisbon.', forkable: true },
    { index: 2, role: 'user', text: 'Add Porto' },
  ]
  view()
  const thread = within(await screen.findByRole('region', { name: 'Conversation' }))
  expect(await thread.findByRole('button', { name: 'Fork from here' })).toBeVisible()
})

it('offers no fork from the answer being written', async () => {
  backend.opened.messages = [
    { index: 0, role: 'user', text: 'Plan a trip' },
    { index: 1, role: 'assistant', text: 'Lisbon.', forkable: true },
  ]
  view()
  expect(await screen.findByText('Lisbon.')).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Fork from here' })).toBeNull()
})
