import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { ChatView } from './ChatView'

const backend = vi.hoisted(() => ({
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
  Resume: vi.fn(() => Promise.reject(new Error('refused', { cause: { code: 'agent.busy', params: {} } }))),
}))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => undefined },
}))

it('a refused resume is shown under the composer and the failed answer stays (ADR 0089)', async () => {
  const user = userEvent.setup()
  render(
    <ChatView
      conversationId="c1"
      createConversation={() => Promise.resolve('c1')}
      onConversationCreated={vi.fn()}
      onShowSources={vi.fn()}
    />,
  )
  await user.click(await screen.findByRole('button', { name: 'Retry' }))
  await waitFor(() => {
    expect(screen.getByText('The assistant is already working on this conversation.')).toBeVisible()
  })
  expect(await screen.findByRole('button', { name: 'Retry' })).toBeVisible()
  expect(screen.getByText('The model provider returned an error.')).toBeVisible()
})
