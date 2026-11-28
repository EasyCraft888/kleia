import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

interface Info {
  id: string
  name: string
  mediaType: string
  size: number
  kind: string
  lines?: number
  overflow?: { size: number; limit: number; lines: number; keptLines: number }
  derived?: { mode: string; lines?: number; chunks?: number }
}

const backend = vi.hoisted(() => {
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>()
  const state: { next: unknown[]; refuse: unknown; estimate: unknown; fallback: unknown; messages: unknown[] } = {
    next: [],
    refuse: undefined,
    estimate: undefined,
    fallback: undefined,
    messages: [],
  }
  // Each step is a test and mock calls are cleared between tests: the calls
  // are recorded here.
  const calls = {
    sent: [] as unknown[][],
    removed: [] as string[],
    summarized: [] as string[],
    cancelled: [] as string[],
  }
  return {
    listeners,
    state,
    calls,
    emit(name: string, data?: unknown) {
      listeners.get(name)?.forEach((l) => {
        l({ data })
      })
    },
    chat: {
      Open: vi.fn(() =>
        Promise.resolve({
          id: 'c1',
          title: '',
          tainted: false,
          running: false,
          messages: state.messages,
          currency: 'EUR',
        }),
      ),
      Send: vi.fn((...args: unknown[]) => {
        calls.sent.push(args)
        const refusal = state.refuse
        state.refuse = undefined
        return refusal === undefined ? Promise.resolve() : Promise.reject(new Error('refused', { cause: refusal }))
      }),
      Cancel: vi.fn(() => Promise.resolve(true)),
      PickFiles: vi.fn(() => Promise.resolve(state.next)),
      RemoveAttachment: vi.fn((id: string) => {
        calls.removed.push(id)
        return Promise.resolve()
      }),
      EstimateSummary: vi.fn((_c: string, _id: string, _name: string, selected: boolean) =>
        Promise.resolve(selected && state.fallback !== undefined ? state.fallback : state.estimate),
      ),
      Summarize: vi.fn((_conversation: string, id: string, _name: string, selected: boolean) => {
        calls.summarized.push(selected ? `${id} (selected)` : id)
        return Promise.resolve()
      }),
      CancelSummary: vi.fn((id: string) => {
        calls.cancelled.push(id)
        return Promise.resolve(true)
      }),
    },
    models: {
      Selection: vi.fn(() =>
        Promise.resolve({
          provider: 'p',
          model: 'm',
          local: false,
          capabilities: { reads: [], maxImageBytes: 0, maxImages: 0 },
        }),
      ),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      const set = backend.listeners.get(name) ?? new Set()
      set.add(listener)
      backend.listeners.set(name, set)
      return () => set.delete(listener)
    },
  },
}))

const feature = await loadFeature('./text-attachments.feature')

const TEXT = 'text/plain; charset=utf-8'

function text(name: string, size: number, lines: number, extra: Partial<Info> = {}): Info {
  return { id: `id-${name}`, name, mediaType: TEXT, size, kind: 'text', lines, ...extra }
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.state.next = []
    backend.state.refuse = undefined
    backend.state.estimate = undefined
    backend.state.fallback = undefined
    backend.state.messages = []
    backend.calls.sent.length = 0
    backend.calls.removed.length = 0
    backend.calls.summarized.length = 0
    backend.calls.cancelled.length = 0
    user = userEvent.setup()
  })

  let rerender: (id: string) => void = () => undefined
  const view = (id: string) => (
    <ChatView
      conversationId={id}
      createConversation={() => Promise.resolve('c9')}
      onConversationCreated={vi.fn()}
      onShowSources={vi.fn()}
    />
  )
  const open = async (locale?: 'fr') => {
    if (locale === undefined) {
      const r = render(view('c1'))
      rerender = (id) => {
        r.rerender(view(id))
      }
    } else {
      renderInLocale(view('c1'), locale)
    }
    await waitFor(() => {
      expect(backend.models.Selection).toHaveBeenCalledWith('c1')
    })
  }
  const opens = () => open()
  // A chip is found by the full name of its file, in the composer.
  const chip = (name: string) => {
    const list = screen.getByRole('list', { name: /^(Attachments|Pièces jointes)$/ })
    const item = within(list).getByTitle(name).closest('li')
    if (item === null) {
      throw new Error(`no chip ${name}`)
    }
    return item
  }
  const card = (name: string) => {
    const list = screen.getByRole('list', { name: 'Files' })
    const item = within(list).getByTitle(name).closest('li')
    if (item === null) {
      throw new Error(`no card ${name}`)
    }
    return item
  }
  const attach = async (info: Info) => {
    backend.state.next = [{ name: info.name, attachment: info }]
    await user.click(screen.getByRole('button', { name: /^(Attach files|Joindre des fichiers)$/ }))
    await screen.findByTitle(info.name)
  }
  const attachLong = (_ctx: unknown, name: string, lines: number, limit: number, kept: number) =>
    attach(text(name, lines * 10, lines, { overflow: { size: lines * 10, limit, lines, keptLines: kept } }))
  const attachShort = (_ctx: unknown, name: string, size: number, lines: number) => attach(text(name, size, lines))
  const send = () => screen.getByRole('button', { name: /^(Send|Envoyer)$/ })
  const choose = async (_ctx: unknown, name: string) => {
    await user.click(await screen.findByRole('button', { name }))
  }
  const reads = async (_ctx: unknown, name: string, shown: string) => {
    await waitFor(() => {
      expect(chip(name)).toHaveTextContent(shown)
    })
  }
  const offers = async (_ctx: unknown, name: string, a: string, b: string, c: string) => {
    const item = chip(name)
    const first = await within(item).findByRole('button', { name: a })
    first.focus()
    await user.tab()
    expect(within(item).getByRole('button', { name: b })).toHaveFocus()
    await user.tab()
    expect(within(item).getByRole('button', { name: c })).toHaveFocus()
  }
  const progress = (name: string, data: Record<string, unknown>) => {
    act(() => {
      backend.emit('attachments:summary', { id: `id-${name}`, name, ...data })
    })
  }
  const sentWith = async (_ctx: unknown, name: string, overflow: string) => {
    await waitFor(() => {
      expect(backend.calls.sent).toEqual([['c1', '', '', [{ id: `id-${name}`, name, overflow }]]])
    })
  }
  const cardReads = async (_ctx: unknown, name: string, shown: string) => {
    await waitFor(() => {
      expect(card(name)).toHaveTextContent(shown)
    })
  }
  const estimate = (
    model: string,
    local: boolean,
    cost: number,
    priced = true,
    provider = local ? 'ollama' : 'anthropic',
  ) => ({
    provider,
    model,
    local,
    chunks: 8,
    steps: 9,
    inputTokens: 12054,
    outputTokens: 6300,
    cost,
    priced,
    currency: 'EUR',
  })
  const localEstimate = (_ctx: unknown, _tokens: number, model: string) => {
    backend.state.estimate = estimate(model, true, 0)
  }

  Scenario('a text file is sent to a model that reads no images', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opens)
    When('I attach {string}, a text of {int} bytes and {int} lines', attachShort)
    Then('the chip {string} shows {string} and no warning', (_ctx, name: string, detail: string) => {
      expect(chip(name)).toHaveTextContent(detail)
      expect(within(chip(name)).queryByRole('status')).toBeNull()
    })
    And('{string} is enabled', () => {
      expect(send()).toBeEnabled()
    })
  })

  Scenario(
    'a text over the budget offers three choices, and blocks sending until one is made',
    ({ Given, When, Then, And }) => {
      Given('an open conversation whose model reads no images', opens)
      When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
      Then('the chip {string} reads {string}', reads)
      And('the chip {string} offers {string}, {string} and {string}, in that order, from the keyboard', offers)
      And('{string} is disabled, with the hint {string}', (_ctx, _name: string, hint: string) => {
        expect(send()).toBeDisabled()
        expect(send()).toHaveAccessibleDescription(hint)
      })
    },
  )

  Scenario('Send truncated shows on the chip, then on the card of the sent message', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opens)
    When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
    And('I choose {string}', choose)
    Then('the chip {string} reads {string}', reads)
    And('{string} is enabled', () => {
      expect(send()).toBeEnabled()
    })
    When('I click {string}', async () => {
      await user.click(send())
    })
    Then('the message is sent with {string} and the choice {string}', sentWith)
    And('the card of {string} in the thread reads {string}', cardReads)
  })

  Scenario(
    'Summarize shows its estimate and its progress, can be cancelled, then is sent',
    ({ Given, When, Then, And }) => {
      Given('an open conversation whose model reads no images', opens)
      And(
        'summarizing costs {int} input tokens with the remote model {string}, at {int} euro cents',
        (_ctx, _tokens: number, model: string, cents: number) => {
          backend.state.estimate = estimate(model, false, cents / 100)
        },
      )
      When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
      And('I choose {string}', choose)
      Then('the chip {string} reads {string}', reads)
      And('{string} is disabled', () => {
        expect(send()).toBeDisabled()
      })
      When('I confirm with {string}', choose)
      And('the summary of {string} reaches step {int} of {int}', (_ctx, name: string, done: number, total: number) => {
        expect(backend.calls.summarized).toEqual([`id-${name}`])
        progress(name, { state: 'running', done, total })
      })
      Then('the chip {string} shows the progress {string}', reads)
      And('the attachments announce {string}', (_ctx, text: string) => {
        const region = document.querySelector('[aria-live="polite"]')
        expect(region).toHaveTextContent(text)
      })
      When('I cancel with {string}', choose)
      Then('the summary of {string} is cancelled', (_ctx, name: string) => {
        expect(backend.calls.cancelled).toEqual([`id-${name}`])
      })
      When('the backend tells the summary of {string} was cancelled', (_ctx, name: string) => {
        progress(name, { state: 'cancelled', done: 0, total: 0 })
      })
      Then('the chip {string} offers {string}, {string} and {string}, in that order, from the keyboard', offers)
      When('I summarize again and confirm with {string}', async (_ctx, name: string) => {
        await choose(undefined, name)
        await choose(undefined, name)
      })
      And('the summary of {string} is done from {int} chunks', (_ctx, name: string, chunks: number) => {
        progress(name, { state: 'done', done: 0, total: 0, derived: { mode: 'summary', chunks } })
      })
      Then('the chip {string} says {string}', reads)
      When('I click {string}', async () => {
        await user.click(send())
      })
      Then('the message is sent with {string} and the choice {string}', sentWith)
      And('the card of {string} in the thread reads {string}', cardReads)
    },
  )

  Scenario('a local model summarizes for free', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opens)
    And(
      'summarizing costs {int} input tokens with the local model {string}',
      (_ctx, _tokens: number, model: string) => {
        backend.state.estimate = estimate(model, true, 0)
      },
    )
    When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
    And('I choose {string}', choose)
    Then('the chip {string} reads {string}', reads)
  })

  Scenario('a failed summary shows its code, and the choices again', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opens)
    And(
      'summarizing costs {int} input tokens with the local model {string}',
      (_ctx, _tokens: number, model: string) => {
        backend.state.estimate = estimate(model, true, 0)
      },
    )
    When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
    And('I choose {string}', choose)
    And('I confirm with {string}', choose)
    And('the summary of {string} fails with {string}', (_ctx, name: string, code: string) => {
      progress(name, { state: 'failed', done: 0, total: 0, error: { code, params: { name } } })
    })
    Then('the chip {string} alerts {string}', (_ctx, name: string, message: string) => {
      expect(within(chip(name)).getByRole('alert')).toHaveTextContent(message)
    })
    And('the chip {string} offers {string}, {string} and {string}, in that order, from the keyboard', offers)
  })

  Scenario('Remove, among the choices, frees the file', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opens)
    When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
    And('I choose {string}', choose)
    Then('{string} is freed', (_ctx, name: string) => {
      expect(backend.calls.removed).toEqual([`id-${name}`])
    })
    And('the composer shows no attachment', async () => {
      await waitFor(() => {
        expect(screen.queryByRole('list', { name: 'Attachments' })).toBeNull()
      })
    })
  })

  Scenario("a send refused over the model's budget gives the chip its choices", ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opens)
    When('I attach {string}, a text of {int} bytes and {int} lines', attachShort)
    And(
      'I click {string}, and the send is refused as {string} over the budget of {int} bytes, {int} of its {int} lines fitting',
      async (_ctx, _button: string, name: string, limit: number, kept: number, lines: number) => {
        backend.state.refuse = {
          code: 'attachment.over_budget',
          params: { name, size: '3000', limit: String(limit), lines: String(lines), keptLines: String(kept) },
        }
        await user.click(send())
      },
    )
    Then('the chip {string} offers {string}, {string} and {string}, in that order, from the keyboard', offers)
    When('I choose {string}', choose)
    Then('the chip {string} reads {string}', reads)
  })

  Scenario('the cards of a reopened conversation say how their texts were sent', ({ Given, Then, And }) => {
    Given(
      'an open conversation holding {string} of {int} lines sent truncated to {int}, and {string} sent summarized',
      async (_ctx, a: string, lines: number, kept: number, b: string) => {
        backend.state.messages = [
          {
            role: 'user',
            text: 'Read them',
            attachments: [
              { ...text(a, lines * 10, lines, { derived: { mode: 'truncated', lines: kept } }), available: true },
              { ...text(b, 3000, 300, { derived: { mode: 'summary', chunks: 2 } }), available: true },
            ],
          },
        ]
        await open()
        await screen.findByText('Read them')
      },
    )
    Then(
      'the card of {string} in the thread reads {string} and {string}',
      async (_ctx, name: string, a: string, b: string) => {
        await cardReads(undefined, name, a)
        expect(card(name)).toHaveTextContent(b)
      },
    )
    And('the card of {string} in the thread reads {string}', cardReads)
  })

  Scenario('the choices are translated', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images, in {string}', async () => {
      await open('fr')
    })
    When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
    Then('the chip {string} offers {string}, {string} and {string}, in that order, from the keyboard', offers)
    And(
      'the chip {string} shows the buttons {string}, {string} and {string}',
      (_ctx, name: string, a: string, b: string, c: string) => {
        const labels = within(chip(name))
          .getAllByRole('button')
          .map((button) => button.textContent)
        expect(labels).toEqual([a, b, c])
      },
    )
    When('I choose {string}', choose)
    Then('the chip {string} reads {string}', reads)
  })
  Scenario('the focus follows the steps of the choice', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opens)
    And('summarizing costs {int} input tokens with the local model {string}', localEstimate)
    When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
    And('I press Enter on {string}', async (_ctx, name: string) => {
      screen.getByRole('button', { name }).focus()
      await user.keyboard('{Enter}')
    })
    Then('the focus moves to {string}, the confirmation', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(screen.getByRole('button', { name })).toHaveFocus()
      })
      expect(screen.getByRole('button', { name: 'Back: server.log' })).toBeInTheDocument()
    })
    When('I press Enter on it', async () => {
      await user.keyboard('{Enter}')
    })
    Then('the focus moves to {string}', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(screen.getByRole('button', { name })).toHaveFocus()
      })
    })
    When('the summary of {string} is done from {int} chunks', (_ctx, name: string, chunks: number) => {
      progress(name, { state: 'done', done: 0, total: 0, derived: { mode: 'summary', chunks } })
    })
    Then("the focus lands on {string}, the chip's own Remove", async (_ctx, name: string) => {
      await waitFor(() => {
        expect(screen.getByRole('button', { name })).toHaveFocus()
      })
    })
  })

  Scenario('a remote model missing from the price grid has an unknown cost', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opens)
    And(
      'summarizing costs {int} input tokens with the unpriced remote model {string}',
      (_ctx, _tokens: number, model: string) => {
        backend.state.estimate = estimate(model, false, 0, false, 'openrouter')
      },
    )
    When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
    And('I choose {string}', choose)
    Then('the chip {string} reads {string}', reads)
  })

  Scenario(
    "when the local model fails, the user may retry with the conversation's model, at its own estimate",
    ({ Given, When, Then, And }) => {
      Given('an open conversation whose model reads no images', opens)
      And(
        'summarizing costs {int} input tokens with the local model {string}, or at {int} euro cents with {string}',
        (_ctx, _tokens: number, local: string, cents: number, remote: string) => {
          backend.state.estimate = estimate(local, true, 0)
          backend.state.fallback = estimate(remote, false, cents / 100)
        },
      )
      When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
      And('I choose {string}', choose)
      And('I confirm with {string}', choose)
      And('the summary of {string} fails with {string}', (_ctx, name: string, code: string) => {
        progress(name, { state: 'failed', done: 0, total: 0, error: { code, params: { name } } })
      })
      Then('the chip {string} offers {string}', async (_ctx, name: string, button: string) => {
        expect(await within(chip(name)).findByRole('button', { name: button })).toBeInTheDocument()
      })
      When('I choose {string}', choose)
      Then('the chip {string} reads {string}', reads)
      When('I confirm with {string}', choose)
      Then("the summary is made by the conversation's model", async () => {
        await waitFor(() => {
          expect(backend.calls.summarized).toEqual(['id-server.log', 'id-server.log (selected)'])
        })
      })
    },
  )

  Scenario('opening another conversation cancels a summary being made', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opens)
    And('summarizing costs {int} input tokens with the local model {string}', localEstimate)
    When('I attach {string}, a text of {int} lines over the budget of {int} bytes, {int} of which fit', attachLong)
    And('I choose {string}', choose)
    And('I confirm with {string}', choose)
    And('I open another conversation', async () => {
      await waitFor(() => {
        expect(backend.calls.summarized).toHaveLength(1)
      })
      act(() => {
        rerender('c2')
      })
    })
    Then('the summary of {string} is cancelled', (_ctx, name: string) => {
      expect(backend.calls.cancelled).toEqual([`id-${name}`])
    })
    And('{string} is freed', (_ctx, name: string) => {
      expect(backend.calls.removed).toEqual([`id-${name}`])
    })
  })
})
