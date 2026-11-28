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
  available?: boolean
  pages?: number
  noText?: boolean
  overflow?: { size: number; limit: number; lines: number; keptLines: number }
}

interface Result {
  name: string
  attachment?: Info
  error?: { code: string; params?: Record<string, string> }
}

const backend = vi.hoisted(() => {
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>()
  const state: { reads: string[]; next: unknown[]; messages: unknown[] } = { reads: [], next: [], messages: [] }
  return {
    listeners,
    state,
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
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn(() => Promise.resolve(true)),
      PickFiles: vi.fn(() => Promise.resolve(state.next)),
      RemoveAttachment: vi.fn(() => Promise.resolve()),
    },
    models: {
      Selection: vi.fn(() =>
        Promise.resolve({
          provider: 'p',
          model: 'm',
          local: false,
          capabilities: { reads: state.reads, maxImageBytes: 0, maxImages: 0 },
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

const feature = await loadFeature('./pdf-attachments.feature')

function pdf(name: string, size: number, extra: Partial<Info> = {}): Info {
  return { id: `id-${name}`, name, mediaType: 'application/pdf', size, kind: 'pdf', ...extra }
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.state.next = []
    backend.state.messages = []
    user = userEvent.setup()
  })

  const open = async (reads: string[], locale?: 'fr') => {
    backend.state.reads = reads
    const view = (
      <ChatView
        conversationId="c1"
        createConversation={() => Promise.resolve('c9')}
        onConversationCreated={vi.fn()}
        onShowSources={vi.fn()}
      />
    )
    if (locale === undefined) {
      render(view)
    } else {
      renderInLocale(view, locale)
    }
    await waitFor(() => {
      expect(backend.models.Selection).toHaveBeenCalledWith('c1')
    })
  }
  const opensBlind = () => open([])
  const opensReading = () => open(['image', 'pdf'])
  const chip = (name: string) => {
    const item = screen.getByTitle(name).closest('li')
    if (item === null) {
      throw new Error(`no chip ${name}`)
    }
    return item
  }
  const attach = async (...results: Result[]) => {
    backend.state.next = results
    await user.click(screen.getByRole('button', { name: /^(Attach files|Joindre des fichiers)$/ }))
    for (const r of results) {
      await screen.findByTitle(r.name)
    }
  }
  const send = () => screen.getByRole('button', { name: /^(Send|Envoyer)$/ })
  const sendEnabled = async () => {
    await waitFor(() => {
      expect(send()).toBeEnabled()
    })
  }
  const sendDisabled = async () => {
    await waitFor(() => {
      expect(send()).toBeDisabled()
    })
  }
  const switchTo = (reads: string[]) => async () => {
    backend.state.reads = reads
    await act(async () => {
      backend.emit('conversations:changed')
      await Promise.resolve()
    })
  }
  const attachScan = (_ctx: unknown, name: string, size: number, pages: number) =>
    attach({ name, attachment: pdf(name, size, { pages, noText: true }) })
  const warns = async (_ctx: unknown, name: string, text: string) => {
    await waitFor(() => {
      expect(within(chip(name)).getByRole('status')).toHaveTextContent(text)
    })
  }
  const noWarning = async (_ctx: unknown, name: string) => {
    await waitFor(() => {
      expect(within(chip(name)).queryByRole('status')).toBeNull()
    })
  }

  Scenario(
    'the chip of a PDF shows its page count, and it can be sent to a model that reads no PDF',
    ({ Given, When, Then, And }) => {
      Given('an open conversation whose model reads no PDF', opensBlind)
      When(
        'I attach {string}, a PDF of {int} bytes and {int} pages',
        (_ctx, name: string, size: number, pages: number) => attach({ name, attachment: pdf(name, size, { pages }) }),
      )
      Then('the chip {string} shows {string} and no warning', (_ctx, name: string, detail: string) => {
        expect(chip(name)).toHaveTextContent(detail)
        expect(within(chip(name)).queryByRole('status')).toBeNull()
      })
      And('{string} is enabled', sendEnabled)
    },
  )

  Scenario('a PDF without selectable text warns until the model reads PDFs', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no PDF', opensBlind)
    When('I attach {string}, a PDF of {int} bytes and {int} pages, without selectable text', attachScan)
    Then('the chip {string} warns {string}', warns)
    And('{string} is disabled', sendDisabled)
    When('the conversation switches to a model that reads PDFs', switchTo(['pdf']))
    Then('the chip {string} has no warning', noWarning)
    And('{string} is enabled', sendEnabled)
  })

  Scenario('the warning is translated', ({ Given, When, Then }) => {
    Given('an open conversation whose model reads no PDF, in {string}', () => open([], 'fr'))
    When('I attach {string}, a PDF of {int} bytes and {int} pages, without selectable text', attachScan)
    Then('the chip {string} warns {string}', warns)
  })

  Scenario('the text budget does not apply to a PDF the model reads natively', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads PDFs', opensReading)
    When(
      'I attach {string}, a PDF of {int} pages whose text is over the budget of {int} bytes',
      (_ctx, name: string, pages: number, limit: number) =>
        attach({
          name,
          attachment: pdf(name, 54, { pages, overflow: { size: 3483, limit, lines: 299, keptLines: 88 } }),
        }),
    )
    Then('the chip {string} offers no choice', (_ctx, name: string) => {
      expect(within(chip(name)).queryByRole('button', { name: `Send truncated: ${name}` })).toBeNull()
    })
    And('{string} is enabled', sendEnabled)
    When('the conversation switches to a model that reads no PDF', switchTo([]))
    Then('the chip {string} offers {string}', async (_ctx, name: string, label: string) => {
      expect(await within(chip(name)).findByRole('button', { name: label })).toBeVisible()
    })
    And('{string} is disabled', sendDisabled)
  })

  Scenario('a refused PDF shows the message of its code', ({ Given, When, Then }) => {
    Given('an open conversation whose model reads no PDF', opensBlind)
    When('I attach {string}, refused with {string}', (_ctx, name: string, code: string) =>
      attach({ name, error: { code, params: { name } } }),
    )
    Then('the chip {string} reads {string}', (_ctx, name: string, text: string) => {
      expect(chip(name)).toHaveTextContent(text)
    })
  })

  Scenario('the card of a sent PDF shows its page count', ({ Given, Then }) => {
    Given(
      'an open conversation whose turn {string} holds {string} of {int} pages',
      async (_ctx, text: string, name: string, pages: number) => {
        backend.state.messages = [{ role: 'user', text, attachments: [pdf(name, 1200, { pages, available: true })] }]
        await opensBlind()
        await screen.findByText(text)
      },
    )
    Then('the card {string} reads {string}', (_ctx, name: string, detail: string) => {
      const card = screen.getByTitle(name).closest('li')
      expect(card).toHaveTextContent(detail)
    })
  })
})
