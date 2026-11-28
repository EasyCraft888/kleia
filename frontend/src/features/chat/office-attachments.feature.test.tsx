import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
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
  sheets?: { sheet: string; shown: number; total: number }[]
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

const feature = await loadFeature('./office-attachments.feature')

const office: Record<string, string> = {
  docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
  xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
}

function document(name: string, size: number, extra: Partial<Info> = {}): Info {
  const ext = name.split('.').pop() ?? ''
  return { id: `id-${name}`, name, mediaType: office[ext] ?? 'application/zip', size, kind: 'office', ...extra }
}

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario }) => {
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
  const opensBlindFr = () => open([], 'fr')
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
  const attachCutWorkbook = (_ctx: unknown, name: string, sheet: string, shown: number, total: number) =>
    attach({ name, attachment: document(name, 4096, { sheets: [{ sheet, shown, total }] }) })
  const attachLegacy = (_ctx: unknown, name: string, format: string) =>
    attach({ name, error: { code: 'attachment.legacy_office', params: { name, format } } })
  const reads = (_ctx: unknown, name: string, text: string) => {
    expect(chip(name)).toHaveTextContent(text)
  }
  const noWarning = (_ctx: unknown, name: string) => {
    expect(within(chip(name)).queryByRole('status')).toBeNull()
  }

  Scenario('an Office document can be sent to any model', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no PDF', opensBlind)
    When('I attach {string}, a Word document of {int} bytes', (_ctx, name: string, size: number) =>
      attach({ name, attachment: document(name, size) }),
    )
    Then('the chip {string} shows {string} and no warning', (_ctx, name: string, detail: string) => {
      expect(chip(name)).toHaveTextContent(detail)
      noWarning(_ctx, name)
    })
    And('{string} is enabled', sendEnabled)
  })

  Scenario(
    'a sheet cut to the row limit is told on the chip, without blocking the send',
    ({ Given, When, Then, And }) => {
      Given('an open conversation whose model reads no PDF', opensBlind)
      When('I attach {string}, a workbook whose sheet {string} is cut to {int} of {int} rows', attachCutWorkbook)
      Then('the chip {string} reads {string}', reads)
      And('the chip {string} has no warning', noWarning)
      And('{string} is enabled', sendEnabled)
    },
  )

  Scenario('the notice of a cut sheet is translated', ({ Given, When, Then }) => {
    Given('an open conversation whose model reads no PDF, in {string}', opensBlindFr)
    When('I attach {string}, a workbook whose sheet {string} is cut to {int} of {int} rows', attachCutWorkbook)
    Then('the chip {string} reads {string}', reads)
  })

  Scenario('the card of a sent spreadsheet tells its cut sheets', ({ Given, Then }) => {
    Given(
      'an open conversation whose turn {string} holds {string} whose sheet {string} was cut to {int} of {int} rows',
      async (_ctx, text: string, name: string, sheet: string, shown: number, total: number) => {
        backend.state.messages = [
          {
            role: 'user',
            text,
            attachments: [document(name, 4096, { available: true, sheets: [{ sheet, shown, total }] })],
          },
        ]
        await opensBlind()
        await screen.findByText(text)
      },
    )
    Then('the card {string} reads {string}', (_ctx, name: string, text: string) => {
      const card = screen.getByTitle(name).closest('li')
      expect(card).toHaveTextContent(text)
    })
  })

  ScenarioOutline(
    'a legacy Office file is refused, asking for the newer format (<format>)',
    ({ Given, When, Then }, variables) => {
      Given('an open conversation whose model reads no PDF', opensBlind)
      When('I attach "<file>", refused as a legacy "<format>" file', () =>
        attachLegacy(undefined, String(variables['file']), String(variables['format'])),
      )
      Then('the chip "<file>" reads "<message>"', () => {
        reads(undefined, String(variables['file']), String(variables['message']))
      })
    },
  )

  Scenario('the refusal of a legacy file is translated', ({ Given, When, Then }) => {
    Given('an open conversation whose model reads no PDF, in {string}', opensBlindFr)
    When('I attach {string}, refused as a legacy {string} file', attachLegacy)
    Then('the chip {string} reads {string}', reads)
  })

  Scenario('a document Kleia cannot read shows the message of its code', ({ Given, When, Then }) => {
    Given('an open conversation whose model reads no PDF', opensBlind)
    When('I attach {string}, refused with {string}', (_ctx, name: string, code: string) =>
      attach({ name, error: { code, params: { name } } }),
    )
    Then('the chip {string} reads {string}', reads)
  })

  Scenario(
    'a document no module reads is refused naming its type under its translated name',
    ({ Given, When, Then }) => {
      Given('an open conversation whose model reads no PDF', opensBlind)
      When('I attach {string}, refused because no module reads its type {string}', (_ctx, name: string, type: string) =>
        attach({ name, error: { code: 'document_analysis.not_configured', params: { type } } }),
      )
      Then(
        'the chip {string} names the type {string}, never its code {string}',
        (_ctx, name: string, label: string, code: string) => {
          const text = chip(name).textContent
          expect(text).toContain(label)
          expect(text.replace(name, '')).not.toContain(code)
        },
      )
    },
  )
})
