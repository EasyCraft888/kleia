import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

interface Question {
  id: string
  conversation: string
  chain: string[]
  tainted: boolean
  message: string
  schema: unknown
  ui?: unknown
  askedAt: string
}

const backend = vi.hoisted(() => {
  const state = {
    questions: [] as Question[],
    answers: [] as unknown[][],
    refusal: undefined as unknown,
  }
  return {
    state,
    questions: {
      Pending: () => Promise.resolve(state.questions),
      Answer: (id: string, action: string, content: unknown) => {
        if (state.refusal !== undefined && action === 'accept') {
          return Promise.reject(new Error('question.invalid_answer', { cause: state.refusal }))
        }
        state.answers.push(content === null ? [id, action] : [id, action, content])
        return Promise.resolve()
      },
    },
    chat: {
      Open: () => Promise.resolve({ id: 'c1', title: '', tainted: false, running: true, messages: [], currency: 'EUR' }),
      Send: () => Promise.resolve(),
      Cancel: () => Promise.resolve(true),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/questionservice', () => backend.questions)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)

const feature = await loadFeature('./ask-user.feature')

const view = (
  <ChatView
    conversationId="c1"
    createConversation={() => Promise.resolve('c1')}
    onConversationCreated={() => undefined}
    onShowSources={() => undefined}
  />
)
const card = () => screen.getByRole('region', { name: /Question from the assistant|Question de l'assistant/ })
const open = async () => {
  render(view)
  await screen.findByRole('region', { name: 'Question from the assistant' })
}
const chooseAndSend = async (_ctx: unknown, option: string, field: string, button: string) => {
  const trigger = within(card()).getByRole('combobox', { name: field })
  trigger.focus()
  await userEvent.keyboard('{Enter}')
  await userEvent.click(await screen.findByRole('option', { name: option }))
  await userEvent.click(within(card()).getByRole('button', { name: button }))
}

describeFeature(feature, ({ Background, Scenario }) => {
  Background(({ Given }) => {
    Given(
      'the assistant asks {string} with a required choice {string} among {string} and {string}',
      (_ctx, message: string, title: string, a: string, b: string) => {
        backend.state.answers = []
        backend.state.refusal = undefined
        backend.state.questions = [
          {
            id: 'q1',
            conversation: 'c1',
            chain: ['agent:agent'],
            tainted: false,
            message,
            schema: {
              type: 'object',
              required: ['room'],
              properties: { room: { type: 'string', title, enum: [a, b] } },
            },
            askedAt: '2026-11-21T10:00:00Z',
          },
        ]
      },
    )
  })

  Scenario('the question is shown inline with who asks', ({ When, Then, And }) => {
    When('the conversation is open', open)
    Then('the question {string} is shown, asked by {string}', (_ctx, message: string, by: string) => {
      expect(within(card()).getByText(message)).toBeVisible()
      expect(within(card()).getByText(by)).toBeVisible()
    })
    And('it has the field {string}', (_ctx, field: string) => {
      expect(within(card()).getByRole('combobox', { name: field })).toBeVisible()
    })
  })

  Scenario('send an answer', ({ When, And, Then }) => {
    When('the conversation is open', open)
    And('I choose {string} for {string} and click {string}', chooseAndSend)
    Then('the question is answered "accept" with {"room": "B"}', async () => {
      await waitFor(() => {
        expect(backend.state.answers).toEqual([['q1', 'accept', { room: 'B' }]])
      })
    })
  })

  Scenario('decline the question', ({ When, And, Then }) => {
    When('the conversation is open', open)
    And('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(within(card()).getByRole('button', { name }))
    })
    Then('the question is answered {string}', async (_ctx, action: string) => {
      await waitFor(() => {
        expect(backend.state.answers).toEqual([['q1', action]])
      })
    })
  })

  Scenario('the backend refuses the answer field by field', ({ Given, When, And, Then }) => {
    Given('the backend refuses the answer with {string} on {string}', (_ctx, keyword: string, path: string) => {
      backend.state.refusal = {
        code: 'question.invalid_answer',
        fields: [{ instancePath: path, keyword, params: { allowedValues: 'A, B' } }],
      }
    })
    When('the conversation is open', open)
    And('I choose {string} for {string} and click {string}', chooseAndSend)
    Then('the error {string} is shown in the question', async (_ctx, text: string) => {
      await waitFor(() => {
        expect(card()).toHaveTextContent(text)
      })
    })
  })

  Scenario('a plugin asking in a tainted conversation is flagged', ({ Given, When, Then, And }) => {
    Given('the question comes from the plugin {string} in a tainted conversation', (_ctx, plugin: string) => {
      const q = backend.state.questions[0]
      if (q !== undefined) {
        q.chain = ['agent:agent', `plugin:${plugin}`]
        q.tainted = true
      }
    })
    When('the conversation is open', open)
    Then('the question is asked by {string}', (_ctx, by: string) => {
      expect(within(card()).getByText(by)).toBeVisible()
    })
    And('the warning {string} is shown', (_ctx, text: string) => {
      expect(card()).toHaveTextContent(text)
    })
  })

  Scenario('the question is translated', ({ When, Then }) => {
    When('the conversation is open in {string}', async () => {
      renderInLocale(view, 'fr')
      await screen.findByRole('region', { name: "Question de l'assistant" })
    })
    Then('the buttons read {string} and {string}', (_ctx, a: string, b: string) => {
      expect(within(card()).getByRole('button', { name: a })).toBeVisible()
      expect(within(card()).getByRole('button', { name: b })).toBeVisible()
    })
  })

  const replace = (message: string, schema: unknown, ui?: unknown) => {
    backend.state.questions = [
      {
        id: 'q2',
        conversation: 'c1',
        chain: ['agent:agent'],
        tainted: false,
        message,
        schema,
        ui,
        askedAt: '2026-11-21T10:00:00Z',
      },
    ]
  }

  Scenario('choose several values', ({ Given, When, Then }) => {
    Given(
      'the question instead asks {string} with the choices {string} among {string}, {string} and {string}',
      (_ctx, message: string, title: string, a: string, b: string, c: string) => {
        replace(message, {
          type: 'object',
          properties: { days: { type: 'array', title, uniqueItems: true, items: { type: 'string', enum: [a, b, c] } } },
        })
      },
    )
    When('the conversation is open', open)
    Then('the field {string} reads {string}', (_ctx, field: string, hint: string) => {
      const group = within(card()).getByRole('group', { name: field })
      expect(within(group).getAllByRole('checkbox')).toHaveLength(3)
      expect(card()).toHaveTextContent(hint)
    })
    When('I tick {string} then {string} and click {string}', async (_ctx, a: string, b: string, button: string) => {
      await userEvent.click(within(card()).getByRole('checkbox', { name: a }))
      await userEvent.click(within(card()).getByRole('checkbox', { name: b }))
      await userEvent.click(within(card()).getByRole('button', { name: button }))
    })
    Then('the question is answered "accept" with {"days": ["Mon", "Wed"]}', async () => {
      await waitFor(() => {
        expect(backend.state.answers).toEqual([['q2', 'accept', { days: ['Mon', 'Wed'] }]])
      })
    })
  })

  Scenario('a default inside a section is sent', ({ Given, When, Then }) => {
    Given(
      'the question instead asks {string} with a section {string} whose field {string} defaults to {int}',
      (_ctx, message: string, section: string, field: string, value: number) => {
        replace(message, {
          type: 'object',
          properties: {
            trip: {
              type: 'object',
              title: section,
              properties: { nights: { type: 'integer', title: field, default: value } },
            },
          },
        })
      },
    )
    When('the conversation is open', open)
    Then('the section {string} is shown', (_ctx, section: string) => {
      expect(within(card()).getByRole('group', { name: section })).toBeVisible()
    })
    When('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(within(card()).getByRole('button', { name }))
    })
    Then('the question is answered "accept" with {"trip": {"nights": 2}}', async () => {
      await waitFor(() => {
        expect(backend.state.answers).toEqual([['q2', 'accept', { trip: { nights: 2 } }]])
      })
    })
  })

  Scenario('a long text is asked in a text area with its placeholder', ({ Given, When, And, Then }) => {
    Given(
      'the question instead asks {string} with a field {string} shown as a text area reading {string}',
      (_ctx, message: string, title: string, placeholder: string) => {
        replace(
          message,
          { type: 'object', properties: { notes: { type: 'string', title } } },
          { fields: { notes: { widget: 'textarea', placeholder } } },
        )
      },
    )
    When('the conversation is open', open)
    And('I type {string} in the text area {string} and click {string}', async (_ctx, text: string, field: string, button: string) => {
      const area = within(card()).getByRole('textbox', { name: field })
      expect(area.tagName).toBe('TEXTAREA')
      expect(area).toHaveAttribute('placeholder', 'Dietary needs, access…')
      await userEvent.type(area, text)
      await userEvent.click(within(card()).getByRole('button', { name: button }))
    })
    Then('the question is answered "accept" with {"notes": "No nuts"}', async () => {
      await waitFor(() => {
        expect(backend.state.answers).toEqual([['q2', 'accept', { notes: 'No nuts' }]])
      })
    })
  })

  Scenario('a choice is shown as radio buttons', ({ Given, When, And, Then }) => {
    Given(
      'the question instead asks {string} with a choice {string} among {string} and {string} shown as radio buttons',
      (_ctx, message: string, title: string, a: string, b: string) => {
        replace(
          message,
          { type: 'object', properties: { room: { type: 'string', title, enum: [a, b] } } },
          { fields: { room: { widget: 'radio' } } },
        )
      },
    )
    When('the conversation is open', open)
    And('I pick the radio button {string} and click {string}', async (_ctx, option: string, button: string) => {
      const group = within(card()).getByRole('radiogroup', { name: 'Room' })
      await userEvent.click(within(group).getByRole('radio', { name: option }))
      await userEvent.click(within(card()).getByRole('button', { name: button }))
    })
    Then('the question is answered "accept" with {"room": "B"}', async () => {
      await waitFor(() => {
        expect(backend.state.answers).toEqual([['q2', 'accept', { room: 'B' }]])
      })
    })
  })
})
