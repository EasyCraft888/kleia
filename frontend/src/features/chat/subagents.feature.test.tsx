import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ChatView } from './components/ChatView'

// The thread of a conversation, fed by the agent events as the backend
// emits them (wails AgentEvent): a delegate call returns at once, its
// sub-agent's confirmations carry the delegate call id, its end comes as
// subagent_ended.

const backend = vi.hoisted(() => {
  const listeners = new Set<(event: { data: unknown }) => void>()
  // Each step is a test and mock calls are cleared between tests: the
  // cancels are recorded here.
  const cancels: [string, string][] = []
  return {
    listeners,
    cancels,
    emit(data: object) {
      listeners.forEach((l) => {
        l({ data: { conversation: 'c1', ...data } })
      })
    },
    service: {
      Open: () =>
        Promise.resolve({ id: 'c1', title: 'x', tainted: false, running: false, messages: [], currency: 'EUR' }),
      Send: () => Promise.resolve(),
      Cancel: () => Promise.resolve(true),
      CancelSubAgent: (conversation: string, callId: string) => {
        cancels.push([conversation, callId])
        return Promise.resolve(true)
      },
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

const feature = await loadFeature('./subagents.feature')

const view = (
  <ChatView
    conversationId="c1"
    createConversation={() => Promise.resolve('c1')}
    onConversationCreated={() => undefined}
    onShowSources={() => undefined}
  />
)

const callId = (name: string) => `delegate-${name}`
const approvalId = (name: string) => `approval-${name}`

/** The assistant delegates to each sub-agent; each delegate call returns at once. */
const delegate = (...names: string[]) => delegateOn(undefined, ...names)

/** The assistant delegates to sub-agents on a model (the delegate data names it). */
const delegateOn = async (model: string | undefined, ...names: string[]) => {
  render(view)
  await waitFor(() => {
    expect(backend.listeners.size).toBe(1)
  })
  act(() => {
    for (const name of names) {
      const args = { name, task: `Work on ${name}`, tools: ['notes.create'] }
      backend.emit({
        kind: 'tool_call_started',
        toolCall: { id: callId(name), name: 'core.delegate', args, known: true, object: name },
      })
    }
    for (const name of names) {
      backend.emit({
        kind: 'tool_call_finished',
        toolCall: {
          id: callId(name),
          name: 'core.delegate',
          status: 'success',
          result: `sub-agent ${name} started`,
          data: model === undefined ? { name, state: 'running' } : { name, state: 'running', model },
        },
      })
    }
  })
}

/** A sub-agent asks to confirm a tool: the request carries its delegate call. */
const asks = (name: string, tool: string) => {
  backend.emit({
    kind: 'approval_requested',
    approval: {
      id: approvalId(name),
      tool,
      callId: callId(name),
      chain: ['agent:agent', `subagent:${name}`],
      scopes: ['once'],
    },
  })
}

/** The delegate block of a sub-agent: the block whose action names it, "Starting sub-agent · <name>" (F1-8). */
const block = (name: string): HTMLElement => {
  const [object] = screen.getAllByText(name)
  const found = object?.closest<HTMLElement>('[data-status]') ?? null
  if (found === null) {
    throw new Error(`no delegate block for ${name}`)
  }
  return found
}

const shows = async (_ctx: unknown, name: string, status: string) => {
  await waitFor(() => {
    expect(within(block(name)).getByText(status)).toBeVisible()
  })
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.cancels.length = 0
  })
  const delegatedOn = (_ctx: unknown, name: string, model: string) => delegateOn(model, name)
  const step = (name: string, tool: string) => {
    act(() => {
      backend.emit({ kind: 'subagent_step', step: { callId: callId(name), name, tool } })
    })
  }
  const stepReads = async (_ctx: unknown, name: string, label: string) => {
    await waitFor(() => {
      expect(within(block(name)).getByText(label)).toBeVisible()
    })
  }

  Scenario(
    'a delegate block stays running until its sub-agent ends, then shows its answer',
    ({ Given, Then, When }) => {
      Given('an open conversation where the assistant delegated to {string}', (_ctx, name: string) => delegate(name))
      Then('the delegate block of {string} stays {string}', shows)
      When('the sub-agent {string} ends with the answer {string}', (_ctx, name: string, answer: string) => {
        act(() => {
          backend.emit({
            kind: 'subagent_ended',
            subAgent: { callId: callId(name), name, status: 'success', result: answer, untrusted: false },
          })
        })
      })
      Then('the delegate block of {string} shows {string}', shows)
      When('I expand the delegate block of {string}', async (_ctx, name: string) => {
        await userEvent.click(within(block(name)).getByRole('button', { name: /^Details of/ }))
      })
      Then('the result {string} is shown', (_ctx, text: string) => {
        expect(screen.getByText(text)).toBeVisible()
      })
    },
  )

  Scenario('a confirmation asked by a sub-agent lands on its delegate block', ({ Given, When, Then }) => {
    Given('an open conversation where the assistant delegated to {string}', (_ctx, name: string) => delegate(name))
    When('the sub-agent {string} asks to confirm {string}', (_ctx, name: string, tool: string) => {
      act(() => {
        asks(name, tool)
      })
    })
    Then('the delegate block of {string} shows {string}', shows)
    When('the confirmation of {string} is answered', (_ctx, name: string) => {
      act(() => {
        backend.emit({ kind: 'approval_resolved', approval: { id: approvalId(name), verdict: 'approved' } })
      })
    })
    Then('the delegate block of {string} is {string} again', shows)
  })

  Scenario(
    'two sub-agents asking for the same tool each mark their own delegate block',
    ({ Given, When, Then, And }) => {
      Given(
        'an open conversation where the assistant delegated to {string} and {string}',
        (_ctx, a: string, b: string) => delegate(a, b),
      )
      When(
        'the sub-agents {string} then {string} ask to confirm {string}',
        (_ctx, first: string, second: string, tool: string) => {
          act(() => {
            asks(first, tool)
            asks(second, tool)
          })
        },
      )
      Then(
        'the delegate blocks of {string} and {string} both show {string}',
        async (_ctx, a: string, b: string, status: string) => {
          await shows(_ctx, a, status)
          await shows(_ctx, b, status)
        },
      )
      When('the confirmation of {string} is answered', (_ctx, name: string) => {
        act(() => {
          backend.emit({ kind: 'approval_resolved', approval: { id: approvalId(name), verdict: 'approved' } })
        })
      })
      Then('the delegate block of {string} shows {string}', shows)
      And('the delegate block of {string} still shows {string}', shows)
    },
  )

  Scenario('a sub-agent stopped because the answer ended says so on its delegate block', ({ Given, When, Then }) => {
    Given('an open conversation where the assistant delegated to {string}', (_ctx, name: string) => delegate(name))
    When('the sub-agent {string} is stopped because the answer ended', (_ctx, name: string) => {
      act(() => {
        backend.emit({
          kind: 'subagent_ended',
          subAgent: {
            callId: callId(name),
            name,
            status: 'cancelled',
            untrusted: false,
            error: { code: 'subagent.stopped_answer_ended' },
          },
        })
      })
    })
    Then('the delegate block of {string} shows {string}', shows)
  })

  Scenario(
    "while it works, the delegate block shows the sub-agent's name, model, step and a Cancel button",
    ({ Given, Then, And }) => {
      Given('an open conversation where the assistant delegated to {string} on {string}', delegatedOn)
      Then(
        'the delegate block of {string} reads {string}, {string} and {string}',
        async (_ctx, name: string, a: string, b: string, c: string) => {
          await waitFor(() => {
            // The name is also the object of the block's action (F1-8):
            // the row, under the header, holds the last one.
            for (const text of [a, b, c]) {
              expect(within(block(name)).getAllByText(text).at(-1)).toBeVisible()
            }
          })
        },
      )
      And('the delegate block of {string} offers the button {string}', (_ctx, name: string, label: string) => {
        expect(within(block(name)).getByRole('button', { name: label })).toBeVisible()
      })
    },
  )

  Scenario('the step of a sub-agent follows its calls and its confirmations', ({ Given, When, Then }) => {
    Given('an open conversation where the assistant delegated to {string} on {string}', delegatedOn)
    When('the sub-agent {string} runs {string}', (_ctx, name: string, tool: string) => {
      step(name, tool)
    })
    Then('the step of {string} reads {string}', stepReads)
    When('the call of {string} returns', (_ctx, name: string) => {
      step(name, '')
    })
    Then('the step of {string} is back to {string}', stepReads)
    When('the sub-agent {string} asks to confirm {string}', (_ctx, name: string, tool: string) => {
      act(() => {
        asks(name, tool)
      })
    })
    Then('the step of {string} turns to {string}', stepReads)
  })

  Scenario('Cancel asks to cancel that sub-agent alone, by its delegate call', ({ Given, When, Then }) => {
    Given('an open conversation where the assistant delegated to {string} on {string}', delegatedOn)
    When('I click {string}', async (_ctx, label: string) => {
      await userEvent.click(screen.getByRole('button', { name: label }))
    })
    Then(
      'the sub-agent of the delegate call of {string} is cancelled in the conversation {string}',
      async (_ctx, name: string, conversation: string) => {
        await waitFor(() => {
          expect(backend.cancels).toEqual([[conversation, callId(name)]])
        })
      },
    )
  })

  Scenario(
    'a sub-agent cancelled by the user says so, without its model, step or Cancel button',
    ({ Given, When, Then, And }) => {
      Given('an open conversation where the assistant delegated to {string} on {string}', delegatedOn)
      When('the sub-agent {string} ends cancelled by the user', (_ctx, name: string) => {
        act(() => {
          backend.emit({
            kind: 'subagent_ended',
            subAgent: {
              callId: callId(name),
              name,
              status: 'cancelled',
              untrusted: false,
              error: { code: 'subagent.cancelled_by_user' },
            },
          })
        })
      })
      Then('the delegate block of {string} shows {string}', shows)
      And(
        'the delegate block of {string} no longer shows {string}, a step or a Cancel button',
        (_ctx, name: string, model: string) => {
          const b = within(block(name))
          expect(b.queryByText(model)).toBeNull()
          expect(b.queryByText('Thinking')).toBeNull()
          expect(b.queryByRole('button', { name: /^Cancel sub-agent/ })).toBeNull()
        },
      )
    },
  )
})
