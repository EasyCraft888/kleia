import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ChatView } from './components/ChatView'
import { DetailsToggle } from './components/DetailsToggle'
import { WORKING_VERB_MS, WorkingIndicator } from './components/WorkingIndicator'
import { useShowDetails } from './model/details'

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
      Open: vi.fn(() =>
        Promise.resolve({ id: 'c1', title: '', tainted: false, running: false, messages: [], currency: 'EUR' }),
      ),
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn(() => Promise.resolve(true)),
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

const feature = await loadFeature('./answers-only.feature')

/** The header toggle and the thread, wired as the app does. */
function Conversation() {
  const [showDetails, setShowDetails] = useShowDetails()
  return (
    <>
      <DetailsToggle showDetails={showDetails} onChange={setShowDetails} />
      <ChatView
        conversationId="c1"
        createConversation={() => Promise.resolve('c1')}
        onConversationCreated={vi.fn()}
        onShowSources={vi.fn()}
        showDetails={showDetails}
      />
    </>
  )
}

const toggle = () => screen.getByRole('button', { name: 'Show the steps' })

describeFeature(feature, ({ Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    window.localStorage.clear()
    backend.listeners.clear()
    backend.service.Send.mockClear()
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    vi.useRealTimers()
  })

  const openConversation = async () => {
    render(<Conversation />)
    await waitFor(() => {
      expect(backend.service.Open).toHaveBeenCalled()
    })
  }
  const answersOnly = async () => {
    await user.click(toggle())
    expect(toggle()).toHaveAttribute('aria-pressed', 'false')
  }
  const send = async (text: string) => {
    await user.type(screen.getByRole('textbox', { name: 'Message to the assistant' }), `${text}{Enter}`)
    await waitFor(() => {
      expect(backend.service.Send).toHaveBeenCalled()
    })
  }
  const runTool = (_ctx: unknown, name: string) => {
    act(() => {
      backend.emit({ kind: 'tool_call_started', toolCall: { id: '1', name, args: {}, known: true } })
    })
  }
  const noToolBlock = () => {
    // The block reads as its action, running or done (F1-8).
    expect(screen.queryByText(/^(Listing|Listed) tasks$/)).toBeNull()
    expect(screen.queryByText(/^Step \d/)).toBeNull()
  }

  Scenario('the steps are shown by default', ({ Given, When, And, Then }) => {
    Given('an open conversation', openConversation)
    When('I send {string}', (_ctx, text: string) => send(text))
    And('the agent runs the tool {string}', runTool)
    Then('the tool block {string} is shown', (_ctx, name: string) => {
      expect(screen.getAllByText(name)[0]).toBeVisible()
      expect(toggle()).toHaveAttribute('aria-pressed', 'true')
    })
  })

  Scenario('the answers only hide the steps', ({ Given, And, When, Then }) => {
    Given('an open conversation', openConversation)
    And('I switch to the answers only', answersOnly)
    When('I send {string}', (_ctx, text: string) => send(text))
    And('the agent runs the tool {string}', runTool)
    Then('no tool block is shown', noToolBlock)
    And('the assistant is shown at work', () => {
      expect(screen.getByRole('status', { name: 'The assistant is working' })).toBeInTheDocument()
    })
    When('the assistant streams {string} and finishes', (_ctx, text: string) => {
      act(() => {
        backend.emit({ kind: 'tool_call_finished', toolCall: { id: '1', name: 'tasks.list', status: 'success' } })
        backend.emit({ kind: 'text', text })
        backend.emit({ kind: 'finished', usage: { inputTokens: 1, outputTokens: 1 } })
      })
    })
    Then('the answer reads {string}', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
      expect(screen.queryByRole('status', { name: 'The assistant is working' })).toBeNull()
    })
    And('no tool block is shown', noToolBlock)
  })

  Scenario('the choice is remembered', ({ Given, And, When, Then }) => {
    Given('an open conversation', openConversation)
    And('I switch to the answers only', answersOnly)
    When('I open the conversation again', async () => {
      cleanup()
      await openConversation()
    })
    Then('the answers only are still chosen', () => {
      expect(toggle()).toHaveAttribute('aria-pressed', 'false')
    })
  })

  Scenario('the working word changes while the agent works', ({ Given, Then, When }) => {
    Given('the assistant is at work', () => {
      vi.useFakeTimers()
      render(<WorkingIndicator />)
    })
    Then('the working word reads {string}', (_ctx, word: string) => {
      expect(screen.getByText(word)).toBeInTheDocument()
    })
    When('a few seconds pass', () => {
      act(() => {
        vi.advanceTimersByTime(WORKING_VERB_MS)
      })
    })
    Then('the working word now reads {string}', (_ctx, word: string) => {
      expect(screen.getByText(word)).toBeInTheDocument()
    })
  })
})
