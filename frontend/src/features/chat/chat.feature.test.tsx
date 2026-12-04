import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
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

/** The thread, the region that scrolls (F1-10). */
const thread = () => screen.getByRole('region', { name: 'Conversation' })

/**
 * jsdom does no layout: the scroll geometry of the thread is faked. Its
 * scrollTop is clamped as a browser does, and `grow` makes the content
 * taller, as a streamed chunk would.
 */
function layout(section: HTMLElement, geometry: { scrollHeight: number; clientHeight: number }) {
  const page = { ...geometry, scrollTop: 0 }
  const bottom = () => Math.max(0, page.scrollHeight - page.clientHeight)
  Object.defineProperty(section, 'scrollHeight', { configurable: true, get: () => page.scrollHeight })
  Object.defineProperty(section, 'clientHeight', { configurable: true, get: () => page.clientHeight })
  Object.defineProperty(section, 'scrollTop', {
    configurable: true,
    get: () => page.scrollTop,
    set: (value: number) => {
      page.scrollTop = Math.min(Math.max(0, value), bottom())
    },
  })
  return {
    bottom,
    get scrollTop() {
      return page.scrollTop
    },
    /** The user scrolls the thread to this position. */
    scrollTo(position: number) {
      section.scrollTop = position
      fireEvent.scroll(section)
    },
    grow(pixels: number) {
      page.scrollHeight += pixels
    },
  }
}

// The window shows 400 px of a 2000 px thread; a streamed chunk adds 200 px.
const WINDOW = 400
const THREAD = 2000
const CHUNK = 200
// Where the user stopped to read, well above the bottom.
const READING = 500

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
    page = undefined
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
  // The faked geometry of the thread, once a scenario sets it (F1-10).
  let page: ReturnType<typeof layout> | undefined
  const stream = (text: string) => {
    act(() => {
      page?.grow(CHUNK)
      backend.emit({ kind: 'text', text })
    })
  }
  const tallThread = () => {
    page = layout(thread(), { scrollHeight: THREAD, clientHeight: WINDOW })
    return page
  }
  const scrolledUp = () => {
    tallThread().scrollTo(READING)
  }
  const geometry = () => {
    if (page === undefined) {
      throw new Error('the scenario set no geometry for the thread')
    }
    return page
  }
  const showsBottom = () => {
    expect(geometry().scrollTop).toBe(geometry().bottom())
  }
  const noButton = (_ctx: unknown, name: string) => {
    expect(screen.queryByRole('button', { name })).toBeNull()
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
  Scenario('the thread follows the answer while I read its bottom', ({ Given, And, When, Then }) => {
    Given('an open conversation', openConversation)
    And('I sent {string}', (_ctx, text: string) => send(text))
    And('the thread is taller than the window and I am at its bottom', () => {
      const tall = tallThread()
      tall.scrollTo(tall.bottom())
    })
    When('the assistant streams {string}', (_ctx, text: string) => {
      stream(text)
    })
    Then('the thread shows its bottom', showsBottom)
    And('no {string} button is shown', noButton)
  })

  Scenario('scrolling up stops following and offers the new messages', ({ Given, And, When, Then }) => {
    Given('an open conversation', openConversation)
    And('I sent {string}', (_ctx, text: string) => send(text))
    And('the thread is taller than the window and I scrolled up to read', scrolledUp)
    When('the assistant streams {string}', (_ctx, text: string) => {
      stream(text)
    })
    Then('the thread stays where I was reading', () => {
      expect(geometry().scrollTop).toBe(READING)
    })
    And('a {string} button is shown', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toBeVisible()
    })
  })

  Scenario('the New messages button takes me back to the bottom', ({ Given, And, When, Then }) => {
    Given('an open conversation', openConversation)
    And('I sent {string}', (_ctx, text: string) => send(text))
    And('the thread is taller than the window and I scrolled up to read', scrolledUp)
    And('the assistant streamed {string}', (_ctx, text: string) => {
      stream(text)
    })
    When('I click {string}', async (_ctx, name: string) => {
      await user.click(screen.getByRole('button', { name }))
    })
    Then('the thread shows its bottom', showsBottom)
    And('no {string} button is shown', noButton)
  })

  Scenario('sending a message follows the thread again', ({ Given, And, When, Then }) => {
    Given('an open conversation', openConversation)
    And('I sent {string}', (_ctx, text: string) => send(text))
    And('the assistant finished its answer {string}', (_ctx, text: string) => {
      stream(text)
      act(() => {
        backend.emit({ kind: 'finished', usage: { inputTokens: 1, outputTokens: 1 } })
      })
    })
    And('the thread is taller than the window and I scrolled up to read', scrolledUp)
    When('I send {string}', (_ctx, text: string) => send(text))
    Then('the thread shows its bottom', showsBottom)
  })
})
