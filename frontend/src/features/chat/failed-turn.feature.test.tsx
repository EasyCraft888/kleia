import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ChatView } from './components/ChatView'

interface StoredMessage {
  role: string
  text: string
  at?: string
  failure?: { code: string; params?: Record<string, string> }
}

const backend = vi.hoisted(() => {
  // The conversation the backend opens; each scenario sets it.
  const conversation = { messages: [] as unknown[] }
  // Each step is a test and mock calls are cleared between tests: the
  // resumptions are recorded here.
  const resumed: string[] = []
  return {
    conversation,
    resumed,
    service: {
      Open: vi.fn(() =>
        Promise.resolve({
          id: 'c1',
          title: 'My week',
          tainted: false,
          running: false,
          messages: conversation.messages,
          currency: 'EUR',
        }),
      ),
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn(() => Promise.resolve(true)),
      Resume: vi.fn((id: string) => {
        resumed.push(id)
        return Promise.resolve()
      }),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./failed-turn.feature')

const at = '2026-12-03T09:00:00Z'

function question(text: string): StoredMessage {
  return { role: 'user', text, at }
}

function failedAnswer(code: string, params: Record<string, string> = {}): StoredMessage {
  return { role: 'assistant', text: '', at, failure: { code, params } }
}

function stored(...messages: StoredMessage[]) {
  backend.conversation.messages = messages
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.service.Open.mockClear()
    backend.resumed.length = 0
    stored()
    user = userEvent.setup()
  })

  const open = async () => {
    render(
      <ChatView
        conversationId="c1"
        createConversation={() => Promise.resolve('c1')}
        onConversationCreated={vi.fn()}
        onShowSources={vi.fn()}
      />,
    )
    await waitFor(() => {
      expect(screen.getByText('Summarise my week')).toBeVisible()
    })
  }
  const thread = () => within(screen.getByRole('region', { name: 'Conversation' }))
  const shownUnderTheAnswer = async (text: string) => {
    await waitFor(() => {
      expect(thread().getByText(text)).toBeVisible()
    })
  }
  const buttonShown = (name: string) => {
    expect(screen.getByRole('button', { name })).toBeVisible()
  }
  const noButton = (name: string) => {
    expect(screen.queryByRole('button', { name })).toBeNull()
  }

  Scenario('a reopened failed answer shows its error and offers to retry', ({ Given, When, Then, And }) => {
    Given('a conversation whose last answer failed with the error code {string}', (_ctx, code: string) => {
      stored(question('Summarise my week'), failedAnswer(code))
    })
    When('the conversation is opened', open)
    Then('the message {string} is shown under the answer', (_ctx, text: string) => shownUnderTheAnswer(text))
    And('a {string} button is shown', (_ctx, name: string) => {
      buttonShown(name)
    })
  })

  Scenario('Retry resumes the failed answer, which is written again', ({ Given, And, When, Then }) => {
    Given('a conversation whose last answer failed with the error code {string}', (_ctx, code: string) => {
      stored(question('Summarise my week'), failedAnswer(code))
    })
    And('the conversation is opened', open)
    When('I click {string}', async (_ctx, name: string) => {
      await user.click(await screen.findByRole('button', { name }))
    })
    Then('the conversation is resumed', async () => {
      await waitFor(() => {
        expect(backend.resumed).toEqual(['c1'])
      })
    })
    And('the message {string} is no longer shown', async (_ctx, text: string) => {
      await waitFor(() => {
        expect(screen.queryByText(text)).toBeNull()
      })
    })
    And('a {string} button is shown', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name: new RegExp(name) })).toBeVisible()
    })
  })

  Scenario('after the turn limit, the action reads "Continue"', ({ Given, When, Then, And }) => {
    Given(
      'a conversation whose last answer failed with the error code {string} and {string} = {string}',
      (_ctx, code: string, key: string, value: string) => {
        stored(question('Summarise my week'), failedAnswer(code, { [key]: value }))
      },
    )
    When('the conversation is opened', open)
    Then('the message {string} is shown under the answer', (_ctx, text: string) => shownUnderTheAnswer(text))
    And('a {string} button is shown', (_ctx, name: string) => {
      buttonShown(name)
    })
    And('no {string} button is shown', (_ctx, name: string) => {
      noButton(name)
    })
  })

  Scenario('a stopped answer reads "Stopped." and offers to retry', ({ Given, When, Then, And }) => {
    Given('a conversation whose last answer failed with the error code {string}', (_ctx, code: string) => {
      stored(question('Summarise my week'), failedAnswer(code))
    })
    When('the conversation is opened', open)
    Then('the message {string} is shown under the answer', (_ctx, text: string) => shownUnderTheAnswer(text))
    And('a {string} button is shown', (_ctx, name: string) => {
      buttonShown(name)
    })
  })

  Scenario('an older failed answer offers nothing to resume', ({ Given, When, Then, And }) => {
    Given(
      'a conversation whose first answer failed with the error code {string}, then answered {string}',
      (_ctx, code: string, answer: string) => {
        stored(question('Summarise my week'), failedAnswer(code), question('Try again, please'), {
          role: 'assistant',
          text: answer,
          at,
        })
      },
    )
    When('the conversation is opened', open)
    Then('the message {string} is shown under the answer', (_ctx, text: string) => shownUnderTheAnswer(text))
    And('neither a {string} nor a {string} button is shown', (_ctx, first: string, second: string) => {
      noButton(first)
      noButton(second)
    })
  })
})
