import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

const backend = vi.hoisted(() => {
  const listeners = new Set<(event: { data: unknown }) => void>()
  // Each step is a test and mock calls are cleared between tests: the
  // cancellations are recorded here.
  const cancelled: string[] = []
  return {
    listeners,
    cancelled,
    emit(data: object) {
      listeners.forEach((l) => {
        l({ data: { conversation: 'c1', ...data } })
      })
    },
    service: {
      Open: vi.fn(() =>
        Promise.resolve({ id: 'c1', title: '', tainted: false, running: false, messages: [], currency: 'EUR' }),
      ),
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn((id: string) => {
        cancelled.push(id)
        return Promise.resolve(true)
      }),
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

const feature = await loadFeature('./chat.feature')

const view = (
  <ChatView
    conversationId="c1"
    createConversation={() => Promise.resolve('c1')}
    onConversationCreated={vi.fn()}
    onShowSources={vi.fn()}
  />
)

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.service.Send.mockClear()
    backend.cancelled.length = 0
    user = userEvent.setup()
  })

  const openConversation = async () => {
    render(view)
    await waitFor(() => {
      expect(backend.service.Open).toHaveBeenCalled()
    })
  }
  const send = async (text: string) => {
    await user.type(screen.getByRole('textbox', { name: 'Message to the assistant' }), `${text}{Enter}`)
    await waitFor(() => {
      expect(backend.service.Send).toHaveBeenCalledWith('c1', text, '', [])
    })
  }
  const stream = (text: string) => {
    act(() => {
      backend.emit({ kind: 'text', text })
    })
  }
  const cancelled = () => {
    expect(backend.cancelled).toEqual(['c1'])
  }

  Scenario('the answer is displayed as it streams', ({ Given, When, Then, And }) => {
    Given('an open conversation', openConversation)
    When('I send {string}', (_ctx, text: string) => send(text))
    Then('my message {string} is shown, labelled {string}', (_ctx, text: string, label: string) => {
      expect(screen.getByText(text)).toBeVisible()
      expect(screen.getByText(new RegExp(`^${label}`))).toBeVisible()
    })
    When('the assistant streams {string}', (_ctx, text: string) => {
      stream(text)
    })
    Then('the answer reads {string} and is still being written', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
      expect(screen.getByRole('status', { name: 'The assistant is writing' })).toBeInTheDocument()
    })
    When('the assistant streams the rest {string}', (_ctx, text: string) => {
      stream(text)
    })
    And('the assistant finishes', () => {
      act(() => {
        backend.emit({ kind: 'finished', usage: { inputTokens: 1, outputTokens: 1 } })
      })
    })
    Then('the answer reads {string} and is complete', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
      expect(screen.queryByRole('status', { name: 'The assistant is writing' })).toBeNull()
    })
  })

  Scenario('the Stop button stops the agent immediately', ({ Given, When, Then }) => {
    Given('an open conversation', openConversation)
    When('I send {string}', (_ctx, text: string) => send(text))
    Then('a {string} button is shown with the {string} shortcut', (_ctx, name: string, key: string) => {
      const button = screen.getByRole('button', { name: new RegExp(name) })
      expect(button).toHaveTextContent(key)
      expect(button).toHaveAttribute('aria-keyshortcuts', 'Escape')
    })
    When('I click {string}', async (_ctx, name: string) => {
      await user.click(screen.getByRole('button', { name: new RegExp(name) }))
    })
    Then('the agent is cancelled at once', cancelled)
  })

  Scenario('Esc stops the agent', ({ Given, When, And, Then }) => {
    Given('an open conversation', openConversation)
    When('I send {string}', (_ctx, text: string) => send(text))
    And('I press Esc', async () => {
      await user.keyboard('{Escape}')
    })
    Then('the agent is cancelled at once', cancelled)
  })

  Scenario('the step indicator follows the agent', ({ Given, When, And, Then }) => {
    Given('an open conversation', openConversation)
    When('I send {string}', (_ctx, text: string) => send(text))
    And('the agent starts the tool {string}', (_ctx, name: string) => {
      act(() => {
        backend.emit({ kind: 'tool_call_started', toolCall: { id: '1', name, args: {}, known: true } })
      })
    })
    Then('the step indicator reads {string}', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
    })
  })

  Scenario('an agent error is displayed from its code', ({ Given, When, And, Then }) => {
    Given('an open conversation', openConversation)
    When('I send {string}', (_ctx, text: string) => send(text))
    And(
      'the agent stops with the error code {string} and {string} = {string}',
      (_ctx, code: string, key: string, value: string) => {
        act(() => {
          backend.emit({ kind: 'finished', error: { code, params: { [key]: value } } })
        })
      },
    )
    Then('the message {string} is shown', (_ctx, text: string) => {
      expect(screen.getByRole('alert')).toHaveTextContent(text)
    })
    And('no {string} button is shown', (_ctx, name: string) => {
      expect(screen.queryByRole('button', { name: new RegExp(name) })).toBeNull()
    })
  })

  Scenario('the composer is translated', ({ Given, Then }) => {
    Given('an open conversation in {string}', () => {
      renderInLocale(view, 'fr')
    })
    Then('the composer shows {string} and {string}', (_ctx, placeholder: string, hint: string) => {
      expect(screen.getByPlaceholderText(placeholder)).toBeVisible()
      expect(screen.getByText(hint)).toBeVisible()
    })
  })
})
