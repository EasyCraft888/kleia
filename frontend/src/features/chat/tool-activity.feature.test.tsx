import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ErrorLinksProvider } from '@/shared/errors'
import type { Locale } from '@/shared/i18n/language'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

// Readable tool activity (F1-8), in the real ChatView over a fake chat
// service: the live calls arrive as the backend's agent events, the reopened
// answer as the conversation Open returns. The backend tells, with each call,
// whether Kleia knows the tool and the object of the call (already cut to one
// line); the interface composes the action from them.

const backend = vi.hoisted(() => {
  const listeners = new Set<(event: { data: unknown }) => void>()
  // The conversation the backend opens; a scenario may replace its messages.
  const conversation = { messages: [] as unknown[] }
  return {
    listeners,
    conversation,
    emit(data: object) {
      listeners.forEach((listener) => {
        listener({ data: { conversation: 'c1', ...data } })
      })
    },
    service: {
      Open: vi.fn(() =>
        Promise.resolve({
          id: 'c1',
          title: 'Q3 quote',
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: conversation.messages,
        }),
      ),
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn(() => Promise.resolve(true)),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.service)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/questionservice', () => ({
  Pending: () => Promise.resolve([]),
  Answer: () => Promise.resolve(),
}))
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

const feature = await loadFeature('./tool-activity.feature')

const at = '2026-12-03T09:00:00Z'
const question = { role: 'user', text: 'Send the Q3 quote to Claire', at, index: 0 }

/** The argument a tool's object is read from, in these scenarios. */
const OBJECT_ARGUMENT: Readonly<Record<string, string>> = {
  'email.send': 'subject',
  'files.read': 'path',
  'github.search_issues': 'query',
}

/** The arguments of a call on this object. */
function argumentsOf(tool: string, object: string): Record<string, string> {
  const argument = OBJECT_ARGUMENT[tool] ?? 'text'
  return tool === 'email.send' ? { to: 'claire@example.com', [argument]: object } : { [argument]: object }
}

/**
 * An action as the scenarios write it: "<verb> · <object> — <outcome>",
 * the object and the outcome optional.
 */
function partsOf(line: string): { verb: string; object?: string } {
  const [action = ''] = line.split(' — ')
  const separator = action.indexOf(' · ')
  return separator < 0
    ? { verb: action }
    : { verb: action.slice(0, separator), object: action.slice(separator + ' · '.length) }
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  let calls = 0
  // The settings sections opened through a link.
  const openedSettings: string[] = []
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.conversation.messages = [question]
    openedSettings.length = 0
    calls = 0
    user = userEvent.setup()
  })

  const open = async (locale: Locale) => {
    renderInLocale(
      <ErrorLinksProvider value={{ openSettings: (section) => openedSettings.push(section) }}>
        <ChatView
          conversationId="c1"
          createConversation={() => Promise.resolve('c1')}
          onConversationCreated={vi.fn()}
          onShowSources={vi.fn()}
          showDetails
        />
      </ErrorLinksProvider>,
      locale,
    )
    await screen.findByText(question.text)
    await waitFor(() => {
      expect(backend.listeners.size).toBe(1)
    })
  }
  const openInEnglish = () => open('en')
  const thread = () => within(screen.getByRole('region', { name: 'Conversation' }))

  /** A call of the assistant, started then finished, as the backend tells it. */
  const call = (
    tool: string,
    object: string,
    known: boolean,
    end: { status: string; result?: string; error?: { code: string; params: Record<string, string> } },
  ) => {
    calls += 1
    const id = `call-${String(calls)}`
    act(() => {
      backend.emit({
        kind: 'tool_call_started',
        toolCall: { id, name: tool, args: argumentsOf(tool, object), ...(known ? { known: true, object } : {}) },
      })
      backend.emit({ kind: 'tool_call_finished', toolCall: { id, name: tool, durationMs: 400, ...end } })
    })
  }
  const succeeds = (_ctx: unknown, tool: string, object: string) => {
    call(tool, object, true, { status: 'success', result: 'Done.' })
  }

  /**
   * The block of an action: its line is in its accessible name. The events
   * are applied at once (act) and the reopened answer comes with the
   * question the view waited for: no wait.
   */
  const action = (line: string) => thread().getByRole('button', { name: (name) => name.includes(line) })
  const showsAction = (_ctx: unknown, line: string) => {
    const block = action(line)
    const { verb, object } = partsOf(line)
    // The verb and the object are shown apart, each as the text it is.
    expect(within(block).getByText(verb)).toBeVisible()
    if (object !== undefined) {
      expect(within(block).getByText(object)).toBeVisible()
    }
  }
  const actionReads = (_ctx: unknown, status: string) => {
    expect(within(screen.getByRole('button', { name: /^Details of/ })).getByText(status)).toBeVisible()
  }

  Scenario('a call reads as a verb and its object', ({ Given, When, Then }) => {
    Given('the conversation is open, with the details shown', openInEnglish)
    When('the assistant calls {string} on {string}, which succeeds', succeeds)
    Then('the thread shows the action {string}', showsAction)
  })

  Scenario('a refused call reads as the action it was about to do, refused', ({ Given, When, Then, And }) => {
    Given('the conversation is open, with the details shown', openInEnglish)
    When('the assistant calls {string} on {string}, which is refused', (_ctx, tool: string, object: string) => {
      call(tool, object, true, { status: 'rejected' })
    })
    Then('the thread shows the action {string}', showsAction)
    And('the action reads {string}', actionReads)
  })

  Scenario('a failed call reads as the action it was about to do, failed', ({ Given, When, Then, And }) => {
    Given('the conversation is open, with the details shown', openInEnglish)
    When(
      'the assistant calls {string} on {string}, which fails with the code {string}',
      (_ctx, tool: string, object: string, code: string) => {
        call(tool, object, true, { status: 'error', error: { code, params: {} } })
      },
    )
    Then('the thread shows the action {string}', showsAction)
    And('the action reads {string}', actionReads)
  })

  Scenario('a tool Kleia does not know reads by its name, with no object', ({ Given, When, Then, And }) => {
    Given('the conversation is open, with the details shown', openInEnglish)
    When(
      'the assistant calls {string} on {string}, a tool Kleia does not know, which succeeds',
      (_ctx, tool: string, object: string) => {
        call(tool, object, false, { status: 'success', result: '2 issues' })
      },
    )
    Then('the thread shows the action {string}', showsAction)
    And('the action shows no {string}', (_ctx, text: string) => {
      expect(within(screen.getByRole('button', { name: /^Details of/ })).queryByText(new RegExp(text))).toBeNull()
    })
  })

  Scenario(
    'an object is shown as the plain text it is, never as a link or formatting',
    ({ Given, When, Then, And }) => {
      Given('the conversation is open, with the details shown', openInEnglish)
      When('the assistant calls {string} on {string}, which succeeds', succeeds)
      // The object is found as its literal text: markup or Markdown read as
      // such would show "Q3 quote" alone.
      Then('the thread shows the action {string}', showsAction)
      And('the conversation holds no link', () => {
        expect(thread().queryByRole('link')).toBeNull()
      })
    },
  )

  Scenario('the details of an action show the tool, its raw arguments and its result', ({ Given, And, When, Then }) => {
    Given('the conversation is open, with the details shown', openInEnglish)
    And(
      'the assistant called {string} on {string}, which succeeded with the result {string}',
      (_ctx, tool: string, object: string, result: string) => {
        call(tool, object, true, { status: 'success', result })
      },
    )
    When('I open the details of the action {string}', async (_ctx, line: string) => {
      await user.click(action(line))
    })
    Then('the details show the tool {string}', (_ctx, tool: string) => {
      const label = thread().getByText('Tool')
      expect(label).toBeVisible()
      expect(label.nextElementSibling).toHaveTextContent(tool)
    })
    And('the details show the argument {string} = {string}', (_ctx, key: string, value: string) => {
      expect(thread().getByText(new RegExp(`"${key}": "${value}"`))).toBeVisible()
    })
    And('the details show the result {string}', (_ctx, result: string) => {
      expect(thread().getByText(result)).toBeVisible()
    })
  })

  Scenario('reopened, an answer shows its text and its actions in the order they happened', ({ Given, When, Then }) => {
    Given(
      'a saved answer that wrote {string}, sent the email {string}, then wrote {string}',
      (_ctx, before: string, object: string, after: string) => {
        backend.conversation.messages = [
          question,
          {
            role: 'assistant',
            text: `${before}\n\n${after}`,
            at,
            index: 1,
            toolCalls: [
              {
                id: 'call-1',
                name: 'email.send',
                args: argumentsOf('email.send', object),
                status: 'success',
                result: 'Sent to claire@example.com.',
                known: true,
                object,
              },
            ],
            parts: [
              { kind: 'text', text: before },
              { kind: 'tool', callId: 'call-1' },
              { kind: 'text', text: after },
            ],
          },
        ]
      },
    )
    When('the conversation is open, with the details shown', openInEnglish)
    Then(
      'the answer reads {string}, then the action {string}, then {string}',
      (_ctx, before: string, line: string, after: string) => {
        const block = action(line)
        const first = thread().getByText(before)
        const last = thread().getByText(after)
        expect(first.compareDocumentPosition(block) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
        expect(block.compareDocumentPosition(last) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
      },
    )
  })

  Scenario(
    'a model that cannot use tools gets a notice linking to the settings of the models',
    ({ Given, When, Then }) => {
      Given('the conversation is open, with the details shown', openInEnglish)
      When('the model {string} turns out unable to use tools', (_ctx, model: string) => {
        act(() => {
          backend.emit({ kind: 'notice', notice: { code: 'agent.tools_unavailable', params: { model } } })
        })
      })
      Then('the thread reads {string}', async (_ctx, text: string) => {
        expect(await screen.findByRole('status')).toHaveTextContent(text)
      })
      When('I click {string}', async (_ctx, name: string) => {
        await user.click(within(screen.getByRole('status')).getByRole('button', { name }))
      })
      Then('the settings open on {string}', (_ctx, section: string) => {
        expect(openedSettings).toEqual([section])
      })
    },
  )

  Scenario('the actions are translated', ({ Given, When, Then }) => {
    Given('the conversation is open in French, with the details shown', () => open('fr'))
    When('the assistant calls {string} on {string}, which succeeds', succeeds)
    Then('the thread shows the action {string}', showsAction)
  })
})
