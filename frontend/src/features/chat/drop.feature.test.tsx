import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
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
  const state: { running: boolean; messages: unknown[]; next: Promise<Result[]> } = {
    running: false,
    messages: [],
    next: Promise.resolve([]),
  }
  // Mock calls are cleared between steps: the calls are recorded here.
  const calls = { claimed: [] as [string, string[]][], sent: [] as unknown[][], cancelled: [] as unknown[][] }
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
          running: state.running,
          messages: state.messages,
          currency: 'EUR',
        }),
      ),
      Send: vi.fn((...args: unknown[]) => {
        calls.sent.push(args)
        return Promise.resolve()
      }),
      Cancel: vi.fn((...args: unknown[]) => {
        calls.cancelled.push(args)
        return Promise.resolve(true)
      }),
      AttachDropped: vi.fn((drop: string, accepted: string[]) => {
        calls.claimed.push([drop, accepted])
        return state.next
      }),
      RemoveAttachment: vi.fn(() => Promise.resolve()),
    },
    models: {
      Selection: vi.fn(() =>
        Promise.resolve({
          provider: 'p',
          model: 'm',
          local: false,
          capabilities: { reads: ['image'], maxImageBytes: 0, maxImages: 0 },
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

const feature = await loadFeature('./drop.feature')

// The real Wails runtime listens to the page's drag events too, and looks
// up the element under the pointer, which jsdom does not lay out: a scenario
// chooses what it finds.
const pointer: { at: Element | null } = { at: null }
document.elementFromPoint = () => pointer.at

// The app around the chat: the user can leave it for the settings (the chat unmounts).
const app: { leave: () => void } = { leave: () => undefined }

function Harness({ initial }: { initial: string | undefined }) {
  const [id, setId] = useState(initial)
  const [shown, setShown] = useState(true)
  useEffect(() => {
    app.leave = () => {
      setShown(false)
    }
  }, [])
  return shown ? (
    <ChatView
      conversationId={id}
      createConversation={() => Promise.resolve('c9')}
      onConversationCreated={setId}
      onShowSources={vi.fn()}
    />
  ) : null
}

const KINDS: Record<string, string> = { image: 'image/png', text: 'text/plain; charset=utf-8' }

function attachedFile(name: string, kind: string, size: number): Result {
  return {
    name,
    attachment: { id: `id-${name}`, name, mediaType: KINDS[kind] ?? 'application/octet-stream', size, kind },
  }
}

const FILES = ['Files']
const OVERLAY = /^(Drop files to attach them|Déposez les fichiers pour les joindre)$/

describeFeature(feature, ({ Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  let drops = 0
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.state.running = false
    backend.state.messages = []
    pointer.at = null
    backend.state.next = Promise.resolve([])
    backend.calls.claimed.length = 0
    backend.calls.sent.length = 0
    backend.calls.cancelled.length = 0
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    document.documentElement.classList.remove('file-drop-target-active')
  })

  const open = async (initial: string | undefined, locale?: 'fr') => {
    const view = <Harness initial={initial} />
    if (locale === undefined) {
      render(view)
    } else {
      renderInLocale(view, locale)
    }
    await waitFor(() => {
      expect(backend.models.Selection).toHaveBeenCalledWith(initial ?? '')
    })
  }
  const opensConversation = () => open('c1')
  const thread = () => screen.getByRole('region')
  const composer = () => screen.getByRole('textbox')
  const drag = (types: string[]) => ({ dataTransfer: { types, dropEffect: 'none' } })
  const dragFiles = () => {
    fireEvent.dragEnter(thread(), drag(FILES))
    fireEvent.dragOver(thread(), drag(FILES))
  }
  const shown = (_ctx: unknown, text: string) => {
    const overlay = screen.getByText(text)
    expect(text).toMatch(OVERLAY)
    expect(overlay).toHaveAttribute('aria-hidden', 'true')
    expect(overlay.querySelector('svg')).not.toBeNull()
  }
  const hidden = async () => {
    await waitFor(() => {
      expect(screen.queryByText(OVERLAY)).toBeNull()
    })
  }
  const chip = (name: string) => {
    const item = screen.getByTitle(name).closest('li')
    if (item === null) {
      throw new Error(`no chip ${name}`)
    }
    return item
  }
  const chipNames = () =>
    within(screen.getByRole('list', { name: 'Attachments' }))
      .getAllByRole('listitem')
      .map((i) => i.querySelector('[title]')?.getAttribute('title'))
  // The user drops files: the page sees the drop, then Kleia tells the
  // names of the drop on the chat (attachments:dropped).
  const dropFiles = (...names: string[]) => {
    drops++
    fireEvent.drop(thread(), drag(FILES))
    act(() => {
      backend.emit('attachments:dropped', { drop: `drop-${String(drops)}`, names })
    })
  }
  const dropRegistered = async (name: string, kind: string, size: number) => {
    backend.state.next = Promise.resolve([attachedFile(name, kind, size)])
    dropFiles(name)
    await waitFor(() => {
      expect(chip(name)).not.toHaveAttribute('aria-busy', 'true')
    })
  }
  const pendingDrop = () => {
    let resolve: (results: Result[]) => void = () => undefined
    backend.state.next = new Promise((r) => {
      resolve = r
    })
    return (results: Result[]) => {
      resolve(results)
    }
  }

  Scenario('dragging files over the window shows the overlay, held over child elements', ({ Given, When, Then }) => {
    Given('an open conversation', opensConversation)
    When('I drag files into the window', dragFiles)
    Then('the overlay {string} is shown over the conversation', shown)
    When('the drag moves from the thread to the composer', () => {
      fireEvent.dragEnter(composer(), drag(FILES))
      fireEvent.dragLeave(thread(), drag(FILES))
    })
    Then('the overlay is still shown', () => {
      expect(screen.getByText(OVERLAY)).toBeInTheDocument()
    })
    When('the drag leaves the window', () => {
      fireEvent.dragLeave(composer(), drag(FILES))
    })
    Then('no drop overlay is shown', hidden)
  })

  Scenario('dragging text or a link inside the app shows no overlay', ({ Given, When, Then }) => {
    Given('an open conversation', opensConversation)
    When('I drag a link over the window', () => {
      fireEvent.dragEnter(thread(), drag(['text/uri-list', 'text/plain']))
      fireEvent.dragOver(thread(), drag(['text/uri-list', 'text/plain']))
    })
    Then('no drop overlay is shown', hidden)
    When('I drag selected text over the window', () => {
      fireEvent.dragEnter(composer(), drag(['text/plain']))
    })
    Then('still no drop overlay is shown', hidden)
  })

  Scenario(
    'a drag cancelled out of the window hides the overlay, even when the runtime keeps its mark',
    ({ Given, When, Then, And }) => {
      Given('an open conversation, with the runtime marking the drop target it hovers', async () => {
        pointer.at = document.documentElement
        await opensConversation()
      })
      When('I drag files into the window', dragFiles)
      Then("the window carries the runtime's drop mark", () => {
        expect(document.documentElement).toHaveClass('file-drop-target-active')
        expect(screen.getByText(OVERLAY)).toBeInTheDocument()
      })
      When('the drag is cancelled out of the window', () => {
        // Out of the window: no related target, which the runtime ignores.
        const leave = new Event('dragleave', { bubbles: true })
        Object.defineProperties(leave, { dataTransfer: { value: { types: FILES } }, relatedTarget: { value: null } })
        fireEvent(thread(), leave)
      })
      Then('no drop overlay is shown', hidden)
      And("the window no longer carries the runtime's drop mark", () => {
        expect(document.documentElement).not.toHaveClass('file-drop-target-active')
      })
    },
  )

  Scenario('a drag that ends without a drop hides the overlay', ({ Given, When, Then, And }) => {
    Given('an open conversation', opensConversation)
    When('I drag files into the window', () => {
      dragFiles()
      expect(screen.getByText(OVERLAY)).toBeInTheDocument()
    })
    And('the drag ends without a drop', () => {
      fireEvent.dragEnd(window)
    })
    Then('no drop overlay is shown', hidden)
  })

  Scenario('Esc during a file drag does not stop the agent', ({ Given, When, Then, And }) => {
    Given('an open conversation where the agent is running', async () => {
      backend.state.running = true
      await open('c1')
      await screen.findByRole('button', { name: /Stop/ })
    })
    When('I drag files into the window', () => {
      dragFiles()
      expect(screen.getByText(OVERLAY)).toBeInTheDocument()
    })
    And('I press Escape', async () => {
      await user.keyboard('{Escape}')
    })
    Then('the agent is not stopped', () => {
      expect(backend.calls.cancelled).toEqual([])
    })
  })

  Scenario('the images of the thread cannot be dragged as files', ({ Given, When, Then }) => {
    Given('an open conversation whose thread holds the image {string}', async (_ctx, name: string) => {
      backend.state.messages = [
        {
          role: 'user',
          text: 'Look',
          attachments: [{ id: `id-${name}`, name, mediaType: 'image/png', size: 1000, kind: 'image', available: true }],
        },
      ]
      await opensConversation()
      await screen.findByRole('button', { name: `Open image ${name}` })
    })
    Then('the thumbnail of {string} cannot be dragged', (_ctx, name: string) => {
      const image = screen.getByRole('button', { name: `Open image ${name}` }).querySelector('img')
      expect(image).toHaveAttribute('draggable', 'false')
    })
    When('I open the image {string}', async (_ctx, name: string) => {
      await user.click(screen.getByRole('button', { name: `Open image ${name}` }))
    })
    Then('the image of the lightbox cannot be dragged', async () => {
      const dialog = await screen.findByRole('dialog')
      expect(within(dialog).getByRole('img')).toHaveAttribute('draggable', 'false')
    })
  })

  Scenario("the platform's native drag shows the overlay too", ({ Given, When, Then }) => {
    Given('an open conversation', opensConversation)
    When('the platform reports a file drag over the window', () => {
      // The Wails runtime marks the drop target it hovers.
      act(() => {
        document.documentElement.classList.add('file-drop-target-active')
      })
    })
    Then('the overlay {string} is shown over the conversation', async (ctx, text: string) => {
      await screen.findByText(text)
      shown(ctx, text)
    })
    When('the platform reports the drag has left the window', () => {
      act(() => {
        document.documentElement.classList.remove('file-drop-target-active')
      })
    })
    Then('no drop overlay is shown', hidden)
  })

  Scenario('dropped files join the composer as chips, loading first', ({ Given, When, Then, And }) => {
    let finish: (results: Result[]) => void = () => undefined
    Given('an open conversation', opensConversation)
    When('I drag files into the window', dragFiles)
    And('I drop {string} and {string}', (_ctx, a: string, b: string) => {
      finish = pendingDrop()
      dropFiles(a, b)
    })
    Then('no drop overlay is shown', hidden)
    And('the chip {string} is shown as loading, and {string} is announced', (_ctx, name: string, announced: string) => {
      expect(chip(name)).toHaveAttribute('aria-busy', 'true')
      expect(screen.getByText(announced)).toHaveAttribute('aria-live', 'polite')
    })
    And('the drop is claimed with no attachment accepted yet', () => {
      expect(backend.calls.claimed).toEqual([[`drop-${String(drops)}`, []]])
    })
    When(
      'the drop is registered as {string}, {word} of {int} bytes, and {string}, {word} of {int} bytes',
      async (_ctx, a: string, ka: string, sa: number, b: string, kb: string, sb: number) => {
        await act(async () => {
          finish([attachedFile(a, ka, sa), attachedFile(b, kb, sb)])
          await Promise.resolve()
        })
      },
    )
    Then('the composer shows {string} and {string}', async (_ctx, a: string, b: string) => {
      await waitFor(() => {
        expect(chipNames()).toEqual([a, b])
      })
      expect(chip(a)).not.toHaveAttribute('aria-busy', 'true')
    })
  })

  Scenario('a second drop counts the attachments already in the composer', ({ Given, When, Then, And }) => {
    Given('an open conversation', opensConversation)
    When('I drop {string}, registered as an image of {int} bytes', (_ctx, name: string, size: number) =>
      dropRegistered(name, 'image', size),
    )
    And('I drop {string} and {string}', (_ctx, a: string, b: string) => {
      dropFiles(a, b)
    })
    Then('the drop is claimed with {string} already accepted', (_ctx, name: string) => {
      expect(backend.calls.claimed.at(-1)).toEqual([`drop-${String(drops)}`, [`id-${name}`]])
    })
  })

  Scenario(
    'a dropped folder and an unsupported file are refused, the other files kept',
    ({ Given, When, Then, And }) => {
      let finish: (results: Result[]) => void = () => undefined
      Given('an open conversation', opensConversation)
      When('I drop {string}, {string} and {string}', (_ctx, a: string, b: string, c: string) => {
        finish = pendingDrop()
        dropFiles(a, b, c)
      })
      And(
        '{string} is refused with {string}, {string} with {string} and {string} is an image of {int} bytes',
        async (_ctx, a: string, ca: string, b: string, cb: string, c: string, size: number) => {
          await act(async () => {
            finish([
              { name: a, error: { code: ca, params: { name: a } } },
              { name: b, error: { code: cb, params: { name: b, mediaType: 'application/octet-stream' } } },
              attachedFile(c, 'image', size),
            ])
            await Promise.resolve()
          })
        },
      )
      Then('the chip {string} reads {string}', async (_ctx, name: string, text: string) => {
        await waitFor(() => {
          expect(within(chip(name)).getByRole('alert')).toHaveTextContent(text)
        })
      })
      And('the chip {string} reads {string}', (_ctx, name: string, text: string) => {
        expect(within(chip(name)).getByRole('alert')).toHaveTextContent(text)
      })
      And('the chip {string} shows {string}', (_ctx, name: string, size: string) => {
        expect(chip(name)).toHaveTextContent(size)
      })
    },
  )

  Scenario('dropping while the agent is running adds the files and sends nothing', ({ Given, When, Then, And }) => {
    Given('an open conversation where the agent is running', async () => {
      backend.state.running = true
      await open('c1')
      await screen.findByRole('button', { name: /Stop/ })
    })
    When('I drop {string}, registered as an image of {int} bytes', (_ctx, name: string, size: number) =>
      dropRegistered(name, 'image', size),
    )
    Then('the composer shows {string}', (_ctx, name: string) => {
      expect(chipNames()).toEqual([name])
    })
    And('nothing is sent', () => {
      expect(backend.calls.sent).toEqual([])
    })
  })

  Scenario('a drop on an empty conversation is sent with the first message', ({ Given, When, Then, And }) => {
    Given('no open conversation', () => open(undefined))
    When('I drop {string}, registered as an image of {int} bytes', (_ctx, name: string, size: number) =>
      dropRegistered(name, 'image', size),
    )
    And('I click {string}', async (_ctx, name: string) => {
      await user.click(screen.getByRole('button', { name }))
    })
    Then('the message is sent to the new conversation with the attachment {string}', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(backend.calls.sent).toEqual([['c9', '', '', [{ id: `id-${name}`, name }]]])
      })
    })
  })

  Scenario('the settings screen is no drop target', ({ Given, When, Then }) => {
    Given('an open conversation', opensConversation)
    Then("the window is the chat's drop target", () => {
      expect(document.documentElement).toHaveAttribute('data-file-drop-target', 'chat')
    })
    When('I leave the chat for the settings', () => {
      act(() => {
        app.leave()
      })
    })
    Then('the window is no drop target', () => {
      expect(document.documentElement).not.toHaveAttribute('data-file-drop-target')
    })
    When('I drag files into the window', () => {
      fireEvent.dragEnter(document.body, drag(FILES))
    })
    Then('no drop overlay is shown', hidden)
  })

  Scenario('the overlay is translated', ({ Given, When, Then }) => {
    Given('an open conversation, in {string}', () => open('c1', 'fr'))
    When('I drag files into the window', dragFiles)
    Then('the overlay {string} is shown over the conversation', shown)
  })
})
