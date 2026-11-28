import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

const backend = vi.hoisted(() => {
  const listeners = new Set<(event: { data: unknown }) => void>()
  const state = { tainted: false, sources: 0 }
  return {
    listeners,
    state,
    emit(data: object) {
      listeners.forEach((l) => {
        l({ data: { conversation: 'c1', ...data } })
      })
    },
    service: {
      Open: () =>
        Promise.resolve({
          id: 'c1',
          title: 'x',
          tainted: state.tainted,
          running: false,
          messages: [],
          currency: 'EUR',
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

const feature = await loadFeature('./taint-banner.feature')

const view = (
  <ChatView
    conversationId="c1"
    createConversation={() => Promise.resolve('c1')}
    onConversationCreated={() => undefined}
    onShowSources={() => {
      backend.state.sources++
    }}
  />
)

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.state.tainted = false
    backend.state.sources = 0
  })
  const reads = async (_ctx: unknown, text: string) => {
    expect(await screen.findByText(text)).toBeVisible()
  }
  const reopenTainted = async () => {
    backend.state.tainted = true
    render(view)
    await screen.findByText(/external content/)
  }

  Scenario('the banner appears as soon as the conversation is tainted', ({ Given, Then, When }) => {
    Given('an open conversation without external content', async () => {
      render(view)
      await waitFor(() => {
        expect(backend.listeners.size).toBe(1)
      })
    })
    Then('no taint banner is shown', () => {
      expect(screen.queryByText(/external content/)).toBeNull()
    })
    When('a tool brings external content into the conversation', () => {
      act(() => {
        backend.emit({ kind: 'contaminated' })
      })
    })
    Then('the banner reads {string}', reads)
  })

  Scenario('the banner stays when the conversation is reopened', ({ Given, Then }) => {
    Given('a tainted conversation is reopened', reopenTainted)
    Then('the banner reads {string}', reads)
  })

  Scenario('the Sources link explains where the content comes from', ({ Given, When, Then }) => {
    Given('a tainted conversation is reopened', reopenTainted)
    When('I click {string} in the banner', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('the explanation of external content is opened', () => {
      expect(backend.state.sources).toBe(1)
    })
  })

  Scenario('the banner is translated', ({ Given, Then }) => {
    Given('a tainted conversation is reopened in {string}', async () => {
      backend.state.tainted = true
      renderInLocale(view, 'fr')
      await screen.findByText(/contenu extérieur/)
    })
    Then('the banner reads {string}', reads)
  })
})
