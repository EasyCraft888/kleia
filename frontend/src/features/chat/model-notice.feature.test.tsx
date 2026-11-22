import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

const backend = vi.hoisted(() => {
  const listeners = new Set<(event: { data: unknown }) => void>()
  return {
    listeners,
    emit(data: object) {
      listeners.forEach((l) => {
        l({ data: { conversation: 'c1', ...data } })
      })
    },
    service: {
      Open: () =>
        Promise.resolve({
          id: 'c1',
          title: 'trip',
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: [{ role: 'user', text: 'Look at this', toolCalls: [] }],
        }),
      Send: () => Promise.resolve(),
      Cancel: () => Promise.resolve(true),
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

const feature = await loadFeature('./model-notice.feature')

const view = (
  <ChatView
    conversationId="c1"
    createConversation={() => Promise.resolve('c1')}
    onConversationCreated={() => undefined}
    onShowSources={() => undefined}
  />
)

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.listeners.clear()
  })
  const opened = async () => {
    await screen.findByText('Look at this')
    await waitFor(() => {
      expect(backend.listeners.size).toBe(1)
    })
  }
  const switches = (_ctx: unknown, model: string) => {
    act(() => {
      backend.emit({
        kind: 'notice',
        notice: { code: 'attachment.images_omitted', params: { model, count: '2', names: 'holiday.jpg' } },
      })
    })
  }
  const reads = async (_ctx: unknown, text: string) => {
    expect(await screen.findByRole('status')).toHaveTextContent(text)
  }

  Scenario('the notice is shown once, until the next message', ({ Given, When, Then }) => {
    Given('an open conversation that holds images', async () => {
      render(view)
      await opened()
    })
    When('the conversation switches to {string}, which cannot read images', switches)
    Then('the thread reads {string}', reads)
    When('I send {string}', async (_ctx, text: string) => {
      await userEvent.type(screen.getByRole('textbox'), `${text}{Enter}`)
    })
    Then('the notice is no longer shown', () => {
      expect(screen.queryByText(/can’t read images/)).toBeNull()
    })
  })

  Scenario('the notice is translated', ({ Given, When, Then }) => {
    Given('an open conversation that holds images, in {string}', async (_ctx, locale: string) => {
      expect(locale).toBe('fr')
      renderInLocale(view, 'fr')
      await opened()
    })
    When('the conversation switches to {string}, which cannot read images', switches)
    Then('the thread reads {string}', reads)
  })
})
