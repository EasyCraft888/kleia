import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ChatView } from './components/ChatView'

interface StoredMessage {
  role: string
  text: string
  at: string
  index: number
  toolCalls?: { id: string; name: string; args: string; status: string; result: string }[]
}

const backend = vi.hoisted(() => {
  // The conversation the backend opens; each scenario sets it.
  const conversation = { messages: [] as unknown[] }
  // Each step is a test and mock calls are cleared between tests: the edits
  // and the openings are recorded here.
  const edited: [string, number, string][] = []
  const opened: string[] = []
  // The error code the backend refuses the edits with; undefined: accepted.
  const refusal = { code: undefined as string | undefined }
  return {
    conversation,
    edited,
    opened,
    refusal,
    service: {
      Open: vi.fn((id: string) => {
        opened.push(id)
        return Promise.resolve({
          id: 'c1',
          title: 'My files',
          tainted: false,
          running: false,
          messages: conversation.messages,
          currency: 'EUR',
        })
      }),
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn(() => Promise.resolve(true)),
      Resume: vi.fn(() => Promise.resolve()),
      Edit: vi.fn((id: string, index: number, text: string) => {
        edited.push([id, index, text])
        if (refusal.code !== undefined) {
          return Promise.reject(new Error('refused', { cause: { code: refusal.code, params: {} } }))
        }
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

const feature = await loadFeature('./edit-message.feature')

const at = '2026-12-03T09:00:00Z'

/**
 * The conversation as the backend stores it, from the table of the feature:
 * each message carries its position in the stored history. An answer with a
 * tool call is stored as three messages (the call, the tool's result, the
 * answer) shown as one turn, so the positions skip as they do in the backend.
 */
function storedConversation(table: Record<string, string>[]): StoredMessage[] {
  let index = 0
  return table.map((row) => {
    const message: StoredMessage = { role: row['author'] ?? '', text: row['text'] ?? '', at, index }
    const tool = row['tool call'] ?? ''
    if (tool === '') {
      index += 1
      return message
    }
    message.toolCalls = [
      { id: `call-${String(index)}`, name: tool, args: '{}', status: 'success', result: 'a.md, b.md' },
    ]
    index += 3
    return message
  })
}

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  // The saved conversation: the Background sets it for every scenario.
  let messages: StoredMessage[] = []
  BeforeEachScenario(() => {
    backend.edited.length = 0
    backend.opened.length = 0
    backend.refusal.code = undefined
    user = userEvent.setup()
  })

  Background(({ Given }) => {
    Given('a saved conversation:', (_ctx, table: Record<string, string>[]) => {
      messages = storedConversation(table)
      backend.conversation.messages = messages
    })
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
      expect(screen.getByText('List my files')).toBeVisible()
    })
  }
  const thread = () => within(screen.getByRole('region', { name: 'Conversation' }))
  const editor = () => screen.getByRole('textbox', { name: 'Edit your message' })
  /** The user's messages in order: the n-th one offers the n-th "Edit". */
  const ordinalOf = (text: string) => {
    const ordinal = messages.filter((message) => message.role === 'user').findIndex((message) => message.text === text)
    if (ordinal < 0) {
      throw new Error(`no message "${text}" from the user`)
    }
    return ordinal
  }
  const indexOf = (text: string) => {
    const message = messages.find((stored) => stored.role === 'user' && stored.text === text)
    if (message === undefined) {
      throw new Error(`no message "${text}" from the user`)
    }
    return message.index
  }
  const clickEdit = async (name: string, text: string) => {
    const buttons = await thread().findAllByRole('button', { name })
    const button = buttons[ordinalOf(text)]
    if (button === undefined) {
      throw new Error(`no "${name}" button on the message "${text}"`)
    }
    await user.click(button)
  }
  const editing = async (text: string, replacement: string) => {
    await clickEdit('Edit', text)
    await user.clear(editor())
    await user.type(editor(), replacement)
  }
  const shows = async (...texts: string[]) => {
    await waitFor(() => {
      for (const text of texts) {
        expect(thread().getByText(text)).toBeVisible()
      }
    })
  }
  const sentAgain = async (original: string, text: string) => {
    await waitFor(() => {
      expect(backend.edited).toEqual([['c1', indexOf(original), text]])
    })
  }

  Scenario(
    'Edit opens the message in an editor, with no notice when no tool call follows it',
    ({ Given, When, Then, And }) => {
      Given('the conversation is opened', open)
      When('I click {string} on my message {string}', (_ctx, name: string, text: string) => clickEdit(name, text))
      Then('the editor {string} holds {string} and has the focus', async (_ctx, label: string, text: string) => {
        const box = await screen.findByRole('textbox', { name: label })
        expect(box).toHaveValue(text)
        expect(box).toHaveFocus()
      })
      And('the note {string} is not shown', (_ctx, text: string) => {
        expect(screen.queryByText(text)).toBeNull()
      })
    },
  )

  Scenario('the editor says that the actions taken after the message are not undone', ({ Given, When, Then }) => {
    Given('the conversation is opened', open)
    When('I click {string} on my message {string}', (_ctx, name: string, text: string) => clickEdit(name, text))
    Then('the note {string} is shown', async (_ctx, text: string) => {
      const shown = await screen.findByRole('note')
      expect(shown).toHaveTextContent(text)
      expect(shown).toBeVisible()
    })
  })

  Scenario(
    'sending the edit replaces the message and everything after it, and the assistant answers again',
    ({ Given, And, When, Then }) => {
      Given('the conversation is opened', open)
      And('I am editing my message {string} to read {string}', (_ctx, text: string, replacement: string) =>
        editing(text, replacement),
      )
      When('I click {string} in the editor', async (_ctx, name: string) => {
        await user.click(thread().getByRole('button', { name }))
      })
      Then('my message {string} is sent again as {string}', (_ctx, original: string, text: string) =>
        sentAgain(original, text),
      )
      And(
        'the conversation shows {string}, {string} and {string}',
        (_ctx, first: string, second: string, third: string) => shows(first, second, third),
      )
      And('the conversation no longer shows {string} nor {string}', async (_ctx, first: string, second: string) => {
        await waitFor(() => {
          expect(thread().queryByText(first)).toBeNull()
          expect(thread().queryByText(second)).toBeNull()
        })
      })
      And('the assistant is at work', () => {
        expect(screen.getByRole('status', { name: 'The assistant is working' })).toBeInTheDocument()
      })
    },
  )

  Scenario(
    'no message can be edited while the assistant works, and an open editor closes when it starts',
    ({ Given, And, When, Then }) => {
      Given('the conversation is opened', open)
      And('I am editing my message {string} to read {string}', (_ctx, text: string, replacement: string) =>
        editing(text, replacement),
      )
      When('I send {string} from the composer', async (_ctx, text: string) => {
        await user.type(screen.getByRole('textbox', { name: 'Message to the assistant' }), `${text}{Enter}`)
        await waitFor(() => {
          expect(screen.getByRole('status', { name: 'The assistant is working' })).toBeInTheDocument()
        })
      })
      Then('no editor is open', () => {
        expect(screen.queryByRole('textbox', { name: 'Edit your message' })).toBeNull()
      })
      And('no {string} button is shown', (_ctx, name: string) => {
        expect(screen.queryByRole('button', { name })).toBeNull()
      })
    },
  )

  Scenario('Escape leaves the editor without sending anything', ({ Given, And, When, Then }) => {
    Given('the conversation is opened', open)
    And('I am editing my message {string} to read {string}', (_ctx, text: string, replacement: string) =>
      editing(text, replacement),
    )
    When('I press Escape', async () => {
      await user.keyboard('{Escape}')
    })
    Then('nothing is sent again', () => {
      expect(backend.edited).toEqual([])
    })
    And('the conversation shows {string} and {string}', (_ctx, first: string, second: string) => shows(first, second))
    And('no editor is open', () => {
      expect(screen.queryByRole('textbox', { name: 'Edit your message' })).toBeNull()
    })
  })

  Scenario('Enter sends the edit and Shift+Enter starts a new line', ({ Given, And, When, Then }) => {
    Given('the conversation is opened', open)
    And('I am editing my message {string} to read {string}', (_ctx, text: string, replacement: string) =>
      editing(text, replacement),
    )
    And('I hold Shift, press Enter and type {string}', async (_ctx, line: string) => {
      await user.type(editor(), `{Shift>}{Enter}{/Shift}${line}`)
    })
    When('I press Enter', async () => {
      await user.keyboard('{Enter}')
    })
    Then(
      'my message {string} is sent again on two lines, {string} and {string}',
      (_ctx, original: string, first: string, second: string) => sentAgain(original, `${first}\n${second}`),
    )
  })

  Scenario('a refused edit shows its error and the conversation as saved', ({ Given, And, When, Then }) => {
    Given('the conversation is opened', open)
    And('the edits are refused with the error code {string}', (_ctx, code: string) => {
      backend.refusal.code = code
    })
    And('I am editing my message {string} to read {string}', (_ctx, text: string, replacement: string) =>
      editing(text, replacement),
    )
    When('I click {string} in the editor', async (_ctx, name: string) => {
      await user.click(thread().getByRole('button', { name }))
    })
    Then('the message {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
    And('the conversation shows {string} and {string}', async (_ctx, first: string, second: string) => {
      await shows(first, second)
      expect(backend.opened).toEqual(['c1', 'c1'])
    })
  })
})
