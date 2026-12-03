import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ErrorLinksProvider, type ErrorLinks } from '@/shared/errors'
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

/** The params of a failure, written "key=value, key=value". */
function paramsOf(written: string): Record<string, string> {
  return Object.fromEntries(
    written
      .split(',')
      .map((pair) => pair.trim())
      .filter((pair) => pair !== '')
      .map((pair) => {
        const [key = '', value = ''] = pair.split('=')
        return [key, value]
      }),
  )
}

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  // The links the app gives the error messages; undefined: none.
  let links: ErrorLinks | undefined
  // The settings sections opened through a link.
  const openedSettings: string[] = []
  BeforeEachScenario(() => {
    backend.service.Open.mockClear()
    backend.resumed.length = 0
    stored()
    links = undefined
    openedSettings.length = 0
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    vi.useRealTimers()
  })

  const open = async () => {
    const view = (
      <ChatView
        conversationId="c1"
        createConversation={() => Promise.resolve('c1')}
        onConversationCreated={vi.fn()}
        onShowSources={vi.fn()}
      />
    )
    render(links === undefined ? view : <ErrorLinksProvider value={links}>{view}</ErrorLinksProvider>)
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
  const failedWith = (code: string, params: string) => {
    stored(question('Summarise my week'), failedAnswer(code, paramsOf(params)))
  }
  const appOpensSettings = () => {
    links = {
      openSettings: (section) => {
        openedSettings.push(section)
      },
    }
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

  Scenario(
    'a refused key links to the provider settings instead of offering to retry',
    ({ Given, And, When, Then }) => {
      Given(
        'a conversation whose last answer failed with the error code {string} and the params {string}',
        (_ctx, code: string, params: string) => {
          failedWith(code, params)
        },
      )
      And('the app can open the settings', appOpensSettings)
      And('the conversation is opened', open)
      When('I click {string}', async (_ctx, name: string) => {
        await user.click(await screen.findByRole('button', { name }))
      })
      Then('the settings open at {string}', (_ctx, section: string) => {
        expect(openedSettings).toEqual([section])
      })
      And('the message {string} is shown under the answer', (_ctx, text: string) => shownUnderTheAnswer(text))
      And('no {string} button is shown', (_ctx, name: string) => {
        noButton(name)
      })
    },
  )

  Scenario(
    'an unknown model links to the provider settings instead of offering to retry',
    ({ Given, And, When, Then }) => {
      Given(
        'a conversation whose last answer failed with the error code {string} and the params {string}',
        (_ctx, code: string, params: string) => {
          failedWith(code, params)
        },
      )
      And('the app can open the settings', appOpensSettings)
      When('the conversation is opened', open)
      Then('the message {string} is shown under the answer', (_ctx, text: string) => shownUnderTheAnswer(text))
      And('an {string} button is shown', (_ctx, name: string) => {
        buttonShown(name)
      })
      And('no {string} button is shown', (_ctx, name: string) => {
        noButton(name)
      })
    },
  )

  ScenarioOutline('a cause that may pass offers to retry', ({ Given, When, Then, And }, variables) => {
    Given('a conversation whose last answer failed with the error code "<code>" and the params "<params>"', () => {
      failedWith(String(variables['code']), String(variables['params']))
    })
    When('the conversation is opened', open)
    Then('the message "<message>" is shown under the answer', () => shownUnderTheAnswer(String(variables['message'])))
    And('a "Retry" button is shown', () => {
      buttonShown('Retry')
    })
  })

  Scenario('a rate-limited answer is retried only when the user clicks "Retry"', ({ Given, And, When, Then }) => {
    // The delay, in seconds, the provider asked for.
    let retryAfterSeconds = 0
    Given(
      'a conversation whose last answer failed with the error code {string} and the params {string}',
      (_ctx, code: string, params: string) => {
        failedWith(code, params)
        retryAfterSeconds = Number(paramsOf(params)['retry_after'])
        // A clock the test moves past the delay the provider asked for; it
        // still runs on its own, so the rendering waits keep working.
        vi.useFakeTimers({ shouldAdvanceTime: true })
        user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) })
      },
    )
    And('the conversation is opened', open)
    And('nothing was resumed on its own', async () => {
      // Past the delay the provider asked for: a retry scheduled from it
      // would have run by now.
      await vi.advanceTimersByTimeAsync((retryAfterSeconds + 1) * 1000)
      expect(backend.resumed).toEqual([])
    })
    When('I click {string}', async (_ctx, name: string) => {
      await user.click(await screen.findByRole('button', { name }))
    })
    Then('the conversation is resumed once', async () => {
      await waitFor(() => {
        expect(backend.resumed).toEqual(['c1'])
      })
    })
  })

  Scenario(
    'an answer that timed out says the provider did not answer in time and offers to retry',
    ({ Given, When, Then, And }) => {
      Given(
        'a conversation whose last answer failed with the error code {string} and the params {string}',
        (_ctx, code: string, params: string) => {
          failedWith(code, params)
        },
      )
      When('the conversation is opened', open)
      Then('the message {string} is shown under the answer', (_ctx, text: string) => shownUnderTheAnswer(text))
      And('a {string} button is shown', (_ctx, name: string) => {
        buttonShown(name)
      })
    },
  )
})
