import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import { useEffect, useState } from 'react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

interface Result {
  name: string
  attachment?: { id: string; name: string; mediaType: string; size: number; kind: string }
  error?: { code: string; params?: Record<string, string> }
}

const backend = vi.hoisted(() => {
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>()
  const state: { reads: string[]; next: Promise<Result[]>; refuse: unknown } = {
    reads: ['image'],
    next: Promise.resolve([]),
    refuse: undefined,
  }
  // Each step is a test and mock calls are cleared between tests: the calls
  // are recorded here.
  const calls = { picked: [] as [string, string[]][], sent: [] as unknown[][], removed: [] as string[] }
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
      Open: vi.fn(() => Promise.resolve({ id: 'c1', title: '', tainted: false, running: false, messages: [], currency: 'EUR' })),
      Send: vi.fn((...args: unknown[]) => {
        calls.sent.push(args)
        // A failed binding call: a RuntimeError whose cause is the payload.
        return state.refuse === undefined ? Promise.resolve() : Promise.reject(new Error('refused', { cause: state.refuse }))
      }),
      Cancel: vi.fn(() => Promise.resolve(true)),
      PickFiles: vi.fn((batch: string, accepted: string[]) => {
        calls.picked.push([batch, accepted])
        return state.next
      }),
      RemoveAttachment: vi.fn((id: string) => {
        calls.removed.push(id)
        return Promise.resolve()
      }),
    },
    models: {
      Selection: vi.fn(() =>
        Promise.resolve({ provider: 'p', model: 'm', local: false, capabilities: { reads: state.reads, maxImageBytes: 0, maxImages: 0 } }),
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

const feature = await loadFeature('./attachments.feature')

// The app around the chat: the user can open another conversation, or the
// settings (the chat unmounts).
const app: { open: (id: string | undefined) => void; leave: () => void } = { open: () => undefined, leave: () => undefined }

function Harness({ initial }: { initial: string | undefined }) {
  const [id, setId] = useState(initial)
  const [shown, setShown] = useState(true)
  useEffect(() => {
    app.open = setId
    app.leave = () => {
      setShown(false)
    }
  }, [])
  return shown ? (
    <ChatView conversationId={id} createConversation={() => Promise.resolve('c9')} onConversationCreated={setId} onShowSources={vi.fn()} />
  ) : null
}

const KINDS: Record<string, string> = { image: 'image/png', text: 'text/plain; charset=utf-8', pdf: 'application/pdf' }

function attachedFile(name: string, kind: string, size: number): Result {
  return { name, attachment: { id: `id-${name}`, name, mediaType: KINDS[kind] ?? 'application/octet-stream', size, kind } }
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.state.next = Promise.resolve([])
    backend.state.refuse = undefined
    backend.calls.picked.length = 0
    backend.calls.sent.length = 0
    backend.calls.removed.length = 0
    user = userEvent.setup()
  })

  const open = async (reads: string[], locale?: 'fr', initial: string | null = 'c1') => {
    backend.state.reads = reads
    const view = <Harness initial={initial ?? undefined} />
    if (locale === undefined) {
      render(view)
    } else {
      renderInLocale(view, locale)
    }
    await waitFor(() => {
      expect(backend.models.Selection).toHaveBeenCalledWith(initial ?? '')
    })
  }
  const opensReading = () => open(['image'])
  const opensBlind = () => open([])
  // A chip is found by the full name of its file (the title of its name).
  const chip = (name: string) => {
    const item = screen.getByTitle(name).closest('li')
    if (item === null) {
      throw new Error(`no chip ${name}`)
    }
    return item
  }
  const chipNames = () => within(screen.getByRole('list', { name: 'Attachments' })).getAllByRole('listitem').map((i) => i.querySelector('[title]')?.getAttribute('title'))
  const attachButton = () => screen.getByRole('button', { name: /^(Attach files|Joindre des fichiers)$/ })
  const attach = async (...results: Result[]) => {
    backend.state.next = Promise.resolve(results)
    await user.click(attachButton())
    for (const r of results) {
      await screen.findByTitle(r.name)
    }
  }
  const attachTwo = (_ctx: unknown, a: string, ka: string, sa: number, b: string, kb: string, sb: number) =>
    attach(attachedFile(a, ka, sa), attachedFile(b, kb, sb))
  const attachOne = (_ctx: unknown, a: string, ka: string, sa: number) => attach(attachedFile(a, ka, sa))
  const send = () => screen.getByRole('button', { name: 'Send' })
  const sendDisabled = () => {
    expect(send()).toBeDisabled()
  }
  const sendEnabled = () => {
    expect(send()).toBeEnabled()
  }
  const warns = (_ctx: unknown, name: string, text: string) => {
    expect(within(chip(name)).getByRole('status')).toHaveTextContent(text)
  }
  const pressRemove = async (_ctx: unknown, name: string) => {
    within(screen.getByRole('list')).getByRole('button', { name }).focus()
    await user.keyboard('{Enter}')
  }
  const removeButtons = (_ctx: unknown, label: string) => {
    for (const item of within(screen.getByRole('list')).getAllByRole('listitem')) {
      const name = item.querySelector('[title]')?.getAttribute('title') ?? ''
      expect(within(item).getByRole('button', { name: `${label} ${name}` })).toBeInTheDocument()
    }
  }
  const freed = (_ctx: unknown, name: string) => {
    expect(backend.calls.removed).toEqual([`id-${name}`])
  }
  const notFreed = () => {
    expect(backend.calls.removed).toEqual([])
  }
  const noChips = async () => {
    await waitFor(() => {
      expect(screen.queryByRole('list', { name: 'Attachments' })).toBeNull()
    })
  }
  const showsSize = (_ctx: unknown, name: string, size: string) => {
    expect(chip(name)).toHaveTextContent(size)
  }

  Scenario('the button opens the native dialog, from the keyboard', ({ Given, When, Then }) => {
    Given('an open conversation whose model reads images', opensReading)
    When('I move the focus from the message field with Tab', async () => {
      screen.getByRole('textbox', { name: 'Message to the assistant' }).focus()
      await user.tab()
    })
    Then('the focus is on the {string} button', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toHaveFocus()
    })
    When('I press Enter', async () => {
      await user.keyboard('{Enter}')
    })
    Then('the native file dialog opens, with no attachment accepted yet', () => {
      expect(backend.calls.picked).toHaveLength(1)
      expect(backend.calls.picked[0]?.[1]).toEqual([])
    })
  })

  Scenario('each picked file appears as a chip above the text field', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads images', opensReading)
    When('I attach {string}, {word} of {int} bytes, and {string}, {word} of {int} bytes', attachTwo)
    Then(
      'the chip {string} shows a thumbnail from the attachment route, the name {string} and {string}',
      (_ctx, name: string, shown: string, size: string) => {
        const item = chip(name)
        expect(item.querySelector('img')).toHaveAttribute('src', `/attachments/id-${name}?name=${encodeURIComponent(name)}`)
        expect(within(item).getByText(shown)).toHaveAttribute('title', name)
        expect(item).toHaveTextContent(size)
        // Above the text field.
        const field = screen.getByRole('textbox', { name: 'Message to the assistant' })
        expect(item.compareDocumentPosition(field) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
      },
    )
    And('the chip {string} shows the icon of the kind {string}, the name {string} and {string}', (_ctx, name: string, kind: string, shown: string, size: string) => {
      const item = chip(name)
      expect(item.querySelector('img')).toBeNull()
      expect(item.querySelector(`[data-kind="${kind}"]`)).not.toBeNull()
      expect(within(item).getByText(shown)).toBeVisible()
      expect(item).toHaveTextContent(size)
    })
    And('each chip has a {string} button named after its file', removeButtons)
  })

  Scenario('a chip shows loading while its file is registered', ({ Given, When, Then, And }) => {
    let resolve: (results: Result[]) => void = () => undefined
    Given('an open conversation whose model reads images', opensReading)
    When('I pick {string} and the dialog closes', async (_ctx, name: string) => {
      backend.state.next = new Promise((r) => {
        resolve = r
      })
      await user.click(attachButton())
      const batch = backend.calls.picked[0]?.[0]
      act(() => {
        backend.emit('attachments:picking', { batch, names: [name] })
      })
    })
    Then('the chip {string} is shown as loading, and {string} is announced', (_ctx, name: string, announced: string) => {
      expect(chip(name)).toHaveAttribute('aria-busy', 'true')
      expect(screen.getByText(announced)).toHaveAttribute('aria-live', 'polite')
    })
    And('{string} is disabled', sendDisabled)
    And('the {string} button is disabled until the files are registered', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toBeDisabled()
    })
    When('{string} is registered as an image of {int} bytes', async (_ctx, name: string, size: number) => {
      await act(async () => {
        resolve([attachedFile(name, 'image', size)])
        await Promise.resolve()
      })
    })
    Then('the chip {string} shows {string}', async (_ctx, name: string, size: string) => {
      await waitFor(() => {
        expect(chip(name)).toHaveAttribute('aria-busy', 'false')
      })
      expect(chip(name)).toHaveTextContent(size)
      expect(screen.getAllByRole('listitem')).toHaveLength(1)
      expect(attachButton()).toBeEnabled()
    })
  })

  Scenario('a refused file shows the message of its code, and the others are kept', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads images', opensReading)
    When(
      'I attach {string}, {word} of {int} bytes, and {string}, refused with {string}',
      (_ctx, a: string, kind: string, size: number, b: string, code: string) =>
        attach(attachedFile(a, kind, size), { name: b, error: { code, params: { name: b, size: '40000000', limit: '33554432' } } }),
    )
    Then('the chip {string} reads {string}', (_ctx, name: string, text: string) => {
      expect(within(chip(name)).getByRole('alert')).toHaveTextContent(text)
    })
    And('the chip {string} shows {string}', showsSize)
  })

  Scenario('Send is enabled with attachments and no text, and sending clears the chips', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads images', opensReading)
    When('I attach {string}, {word} of {int} bytes', attachOne)
    Then('{string} is enabled', sendEnabled)
    When('I click {string}', async () => {
      await user.click(send())
    })
    Then('the message is sent with no text and the attachment {string}', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(backend.calls.sent).toEqual([['c1', '', '', [{ id: `id-${name}`, name }]]])
      })
    })
    And('the composer shows no attachment', noChips)
  })

  Scenario('Remove frees the file, from the keyboard', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads images', opensReading)
    When('I attach {string}, {word} of {int} bytes, and {string}, {word} of {int} bytes', attachTwo)
    And('I press Enter on {string}', pressRemove)
    Then('{string} is freed', freed)
    And('the composer shows only {string}', (_ctx, name: string) => {
      expect(chipNames()).toEqual([name])
    })
    And('the focus is on the {string} button', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toHaveFocus()
    })
  })

  Scenario('a model that cannot read images blocks sending until the chip is removed', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opensBlind)
    When('I attach {string}, {word} of {int} bytes', attachOne)
    Then('the chip {string} warns {string}', warns)
    And('{string} is disabled', sendDisabled)
    When('I press Enter on {string}', pressRemove)
    Then('{string} is disabled only for the empty message', async () => {
      sendDisabled()
      await user.type(screen.getByRole('textbox', { name: 'Message to the assistant' }), 'Hello')
      sendEnabled()
    })
  })

  Scenario('changing the model lifts the warning', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images', opensBlind)
    When('I attach {string}, {word} of {int} bytes', attachOne)
    Then('the chip {string} warns {string}', warns)
    When('the conversation switches to a model that reads images', async () => {
      backend.state.reads = ['image']
      await act(async () => {
        backend.emit('conversations:changed')
        await Promise.resolve()
      })
    })
    Then('the chip {string} has no warning', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(within(chip(name)).queryByRole('status')).toBeNull()
      })
    })
    And('{string} is enabled', sendEnabled)
  })

  Scenario('a kind Kleia cannot send yet blocks sending', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads images', opensReading)
    When('I attach {string}, {word} of {int} bytes', attachOne)
    Then('the chip {string} warns {string}', warns)
    And('{string} is disabled', sendDisabled)
  })

  Scenario('the attachments are translated', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads no images, in {string}', () => open([], 'fr'))
    When('I attach {string}, {word} of {int} bytes, and {string}, {word} of {int} bytes', attachTwo)
    Then('the {string} button is shown', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toBeVisible()
    })
    And('the chip {string} warns {string}', warns)
    And('the chip {string} warns {string} as well', warns)
    And('each chip has a {string} button named after its file', removeButtons)
  })

  Scenario('a refused send keeps the attachments', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads images', opensReading)
    When('I attach {string}, {word} of {int} bytes', attachOne)
    And('I click {string}, and the send is refused with {string}', async (_ctx, _name: string, code: string) => {
      backend.state.refuse = { code, params: { id: 'id-photo.png' } }
      await user.click(send())
    })
    Then('the message {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
    And('the chip {string} shows {string}', showsSize)
    And('{string} is not freed', notFreed)
  })

  Scenario('the attachments do not follow the user into another conversation', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads images', opensReading)
    When('I attach {string}, {word} of {int} bytes', attachOne)
    And('I open another conversation', () => {
      act(() => {
        app.open('c2')
      })
    })
    Then('{string} is freed', freed)
    And('the composer shows no attachment', noChips)
  })

  Scenario('leaving the chat frees the attachments', ({ Given, When, Then, And }) => {
    Given('an open conversation whose model reads images', opensReading)
    When('I attach {string}, {word} of {int} bytes', attachOne)
    And('I leave the chat for the settings', () => {
      act(() => {
        app.leave()
      })
    })
    Then('{string} is freed', freed)
  })

  Scenario('the first message keeps its attachments when it creates the conversation', ({ Given, When, Then, And }) => {
    Given('no open conversation, with a model that reads images', () => open(['image'], undefined, null))
    When('I attach {string}, {word} of {int} bytes', attachOne)
    And('I click {string}', async () => {
      await user.click(send())
    })
    Then(
      'the message is sent to the new conversation with no text and the attachment {string}',
      async (_ctx, name: string) => {
        await waitFor(() => {
          expect(backend.calls.sent).toEqual([['c9', '', '', [{ id: `id-${name}`, name }]]])
        })
      },
    )
    And('{string} is not freed', notFreed)
    And('the composer shows no attachment', noChips)
  })
})
