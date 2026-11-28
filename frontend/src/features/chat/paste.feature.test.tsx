import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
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
  overflow?: { size: number; limit: number; lines: number; keptLines: number }
}

interface Result {
  name: string
  attachment?: Info
  error?: { code: string; params?: Record<string, string> }
}

interface Registered {
  name: string
  mediaType: string
  data: string
  accepted: string[]
}

const backend = vi.hoisted(() => {
  const state: {
    pasteTextChars: number
    maxFileBytes: number
    respond: (name: string, data: string) => Result | undefined
  } = { pasteTextChars: 5000, maxFileBytes: 32 << 20, respond: () => undefined }
  // Mock calls are cleared between steps: the calls are recorded here.
  const calls = { registered: [] as Registered[], removed: [] as [string, string][], sent: [] as unknown[][] }
  return {
    state,
    calls,
    chat: {
      Open: vi.fn(() =>
        Promise.resolve({ id: 'c1', title: '', tainted: false, running: false, messages: [], currency: 'EUR' }),
      ),
      Send: vi.fn((...args: unknown[]) => {
        calls.sent.push(args)
        return Promise.resolve()
      }),
      Cancel: vi.fn(() => Promise.resolve(true)),
      AttachBytes: vi.fn((name: string, mediaType: string, data: string, accepted: string[]) => {
        calls.registered.push({ name, mediaType, data, accepted })
        return Promise.resolve(state.respond(name, data) ?? attachedFile(name, data))
      }),
      AttachmentLimits: vi.fn(() =>
        Promise.resolve({
          pasteTextChars: state.pasteTextChars,
          maxFileBytes: state.maxFileBytes,
          maxMessageBytes: 64 << 20,
        }),
      ),
      RemoveAttachment: vi.fn((id: string, name: string) => {
        calls.removed.push([id, name])
        return Promise.resolve()
      }),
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

  function attachedFile(name: string, data: string): Result {
    const ext = name.slice(name.lastIndexOf('.'))
    const kinds: Record<string, [string, string]> = {
      '.png': ['image', 'image/png'],
      '.jpg': ['image', 'image/jpeg'],
      '.pdf': ['pdf', 'application/pdf'],
    }
    const [kind, mediaType] = kinds[ext] ?? ['text', 'text/plain; charset=utf-8']
    return { name, attachment: { id: `id-${name}`, name, mediaType, size: atob(data).length, kind } }
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./paste.feature')

/** The header of a PNG: Kleia names an image after its bytes. */
const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3])

/** A screenshot in the clipboard: WebKit names it "image.png". */
function screenshot(): File {
  return new File([PNG], 'image.png', { type: 'image/png' })
}

function unreadable(name: string): File {
  const file = new File([], name, { type: 'application/pdf' })
  Object.defineProperty(file, 'arrayBuffer', { value: () => Promise.reject(new Error('gone')) })
  return file
}

/** The clipboard data of a paste event: its files, its plain text and its HTML. */
function clipboard(files: File[], text = '', html = ''): Partial<DataTransfer> {
  const items = [
    ...files.map((f) => ({ kind: 'file', type: f.type, getAsFile: () => f })),
    ...(text === '' ? [] : [{ kind: 'string', type: 'text/plain', getAsFile: () => null }]),
  ]
  return {
    types: [...(files.length > 0 ? ['Files'] : []), ...(text === '' ? [] : ['text/plain'])],
    files: files as unknown as FileList,
    items: items as unknown as DataTransferItemList,
    getData: (type: string) => ({ 'text/plain': text, 'text/html': html })[type] ?? '',
  }
}

function bytesOf(data: string): Uint8Array {
  return Uint8Array.from(atob(data), (c) => c.charCodeAt(0))
}

// Mock calls are cleared between steps: the reads of the clipboard are recorded here.
const clipboardReads: string[] = []
const clipboardAccess = {
  read: () => {
    clipboardReads.push('read')
    return Promise.resolve([])
  },
  readText: () => {
    clipboardReads.push('readText')
    return Promise.resolve('')
  },
}
Object.defineProperty(navigator, 'clipboard', { value: clipboardAccess, configurable: true })

describeFeature(feature, ({ Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  // Whether the field was left to paste the text itself.
  let leftToField = false
  BeforeEachScenario(() => {
    backend.state.pasteTextChars = 5000
    backend.state.maxFileBytes = 32 << 20
    backend.state.respond = () => undefined
    backend.calls.registered.length = 0
    backend.calls.removed.length = 0
    backend.calls.sent.length = 0
    clipboardReads.length = 0
    leftToField = false
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    vi.useRealTimers()
    Reflect.deleteProperty(document, 'execCommand')
  })

  const at = (hours: number, minutes: number) => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 10, 22, hours, minutes))
  }
  const open = async (locale?: 'fr') => {
    const view = (
      <ChatView
        conversationId="c1"
        createConversation={() => Promise.resolve('c1')}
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
      expect(backend.chat.AttachmentLimits).toHaveBeenCalled()
      expect(backend.models.Selection).toHaveBeenCalled()
    })
  }
  const opensConversation = () => open()
  const field = () => screen.getByRole<HTMLTextAreaElement>('textbox')
  const paste = (files: File[], text = '', html = '') => {
    leftToField = fireEvent.paste(field(), { clipboardData: clipboard(files, text, html) })
  }
  const chip = (name: string) => {
    const item = screen.getByTitle(name).closest('li')
    if (item === null) {
      throw new Error(`no chip ${name}`)
    }
    return item
  }
  const chipNames = () =>
    within(screen.getByRole('list', { name: /^(Attachments|Pièces jointes)$/ }))
      .getAllByRole('listitem')
      .map((i) => i.querySelector('[title]')?.getAttribute('title'))
  const shows = async (...names: string[]) => {
    await waitFor(() => {
      expect(chipNames()).toEqual(names)
      for (const name of names) {
        expect(chip(name)).not.toHaveAttribute('aria-busy', 'true')
      }
    })
  }
  const registered = (name: string) => {
    const call = backend.calls.registered.find((c) => c.name === name)
    if (call === undefined) {
      throw new Error(`${name} not registered: ${JSON.stringify(backend.calls.registered.map((c) => c.name))}`)
    }
    return call
  }
  const emptyField = () => {
    expect(field()).toHaveValue('')
  }
  const reads = async (_ctx: unknown, name: string, text: string) => {
    await waitFor(() => {
      expect(chip(name)).toHaveTextContent(text)
    })
  }
  const offers = async (_ctx: unknown, name: string, label: string) => {
    await waitFor(() => {
      expect(within(chip(name)).getByRole('button', { name: label })).toBeInTheDocument()
    })
  }
  const pastesText = (_ctx: unknown, n: number) => {
    paste([], 'x'.repeat(n))
  }
  const fieldPastes = () => {
    expect(leftToField).toBe(true)
  }

  Scenario(
    'a pasted screenshot is attached as "Pasted image" with the time of the paste',
    ({ Given, When, Then, And }) => {
      Given('an open conversation, at 14:05', async () => {
        at(14, 5)
        await opensConversation()
      })
      When('I paste a PNG screenshot into the composer', () => {
        paste([screenshot()])
        expect(leftToField).toBe(false)
      })
      Then('the composer shows {string}', async (_ctx, name: string) => {
        await shows(name)
      })
      And(
        '{string} is registered with the bytes of the screenshot, with no attachment accepted yet',
        (_ctx, name: string) => {
          const call = registered(name)
          expect(bytesOf(call.data)).toEqual(PNG)
          expect(call.mediaType).toBe('image/png')
          expect(call.accepted).toEqual([])
        },
      )
      And('the message field is empty', emptyField)
    },
  )

  Scenario('several images in one paste get distinct names', ({ Given, When, Then, And }) => {
    Given('an open conversation, at 14:05', async () => {
      at(14, 5)
      await opensConversation()
    })
    When('I paste two PNG screenshots into the composer', () => {
      paste([screenshot(), screenshot()])
    })
    Then('the composer shows {string} and {string}', async (_ctx, a: string, b: string) => {
      await shows(a, b)
    })
    And('{string} is registered with {string} already accepted', (_ctx, name: string, accepted: string) => {
      expect(registered(name).accepted).toEqual([`id-${accepted}`])
    })
  })

  Scenario('files copied in the file manager are attached under their names', ({ Given, When, Then, And }) => {
    Given('an open conversation', opensConversation)
    When(
      'I paste the files {string} and {string} copied in the file manager, with their names as text',
      (_ctx, a: string, b: string) => {
        paste(
          [
            new File(['%PDF-1.7'], a, { type: 'application/pdf' }),
            new File([new Uint8Array([0xff, 0xd8, 0xff])], b, { type: 'image/jpeg' }),
          ],
          `${a}\n${b}`,
        )
      },
    )
    Then('the composer shows {string} and {string}', async (_ctx, a: string, b: string) => {
      await shows(a, b)
    })
    And('the message field is empty', emptyField)
  })

  Scenario(
    'a paste counts the attachments already in the composer, and a refusal shows its error',
    ({ Given, When, Then, And }) => {
      Given('an open conversation, at 14:05', async () => {
        at(14, 5)
        await opensConversation()
      })
      And('the composer holds {string}', async (_ctx, name: string) => {
        paste([new File(['# notes'], name, { type: 'text/markdown' })])
        await shows(name)
      })
      When(
        'I paste a PNG screenshot into the composer, refused with {string} for {int} files and a limit of {int}',
        (_ctx, code: string, count: number, limit: number) => {
          backend.state.respond = (name) => ({
            name,
            error: { code, params: { count: String(count), limit: String(limit) } },
          })
          paste([screenshot()])
        },
      )
      Then('{string} is registered with {string} already accepted', async (_ctx, name: string, accepted: string) => {
        await waitFor(() => {
          expect(registered(name).accepted).toEqual([`id-${accepted}`])
        })
      })
      And('the chip {string} reads {string}', reads)
    },
  )

  Scenario('a file that cannot be read is refused on its chip', ({ Given, When, Then }) => {
    Given('an open conversation', opensConversation)
    When('I paste the file {string} copied in the file manager, which can no longer be read', (_ctx, name: string) => {
      paste([unreadable(name)])
    })
    Then('the chip {string} reads {string}', async (ctx, name: string, text: string) => {
      await reads(ctx, name, text)
      expect(backend.calls.registered).toEqual([])
    })
  })

  Scenario('a text longer than the setting is attached as "Pasted text"', ({ Given, When, Then, And }) => {
    let text = ''
    Given('an open conversation, where a pasted text is attached above {int} characters', async (_ctx, n: number) => {
      backend.state.pasteTextChars = n
      await opensConversation()
    })
    When('I paste a text of {int} characters into the composer', (_ctx, n: number) => {
      // Characters, not UTF-16 units: an emoji is one.
      text = 'é'.repeat(n - 1) + '🙂'
      paste([], text)
    })
    Then('the composer shows {string}', async (_ctx, name: string) => {
      await shows(name)
    })
    And('{string} is registered with the text in UTF-8', (_ctx, name: string) => {
      const call = registered(name)
      expect(new TextDecoder().decode(bytesOf(call.data))).toBe(text)
      expect(call.mediaType).toMatch(/^text\/plain/)
    })
    And('the message field is empty', emptyField)
  })

  Scenario('a shorter text pastes as before', ({ Given, When, Then, And }) => {
    Given('an open conversation, where a pasted text is attached above {int} characters', async (_ctx, n: number) => {
      backend.state.pasteTextChars = n
      await opensConversation()
    })
    When('I paste a text of {int} characters into the composer', (_ctx, n: number) => {
      paste([], 'é'.repeat(n - 1) + '🙂')
    })
    Then('the field pastes it itself', fieldPastes)
    And('nothing is registered', () => {
      expect(backend.calls.registered).toEqual([])
      expect(screen.queryByRole('list', { name: 'Attachments' })).toBeNull()
    })
  })

  Scenario('the threshold is 5,000 characters by default', ({ Given, When, Then }) => {
    Given('an open conversation', opensConversation)
    When('I paste a text of {int} characters into the composer', pastesText)
    Then('the field pastes it itself', fieldPastes)
    When('I paste a longer text of {int} characters into the composer', pastesText)
    Then('the composer shows {string}', async (_ctx, name: string) => {
      await shows(name)
    })
  })

  Scenario('a second long text gets a distinct name', ({ Given, When, Then, And }) => {
    Given('an open conversation, where a pasted text is attached above {int} characters', async (_ctx, n: number) => {
      backend.state.pasteTextChars = n
      await opensConversation()
    })
    When('I paste a text of {int} characters into the composer', async (ctx, n: number) => {
      pastesText(ctx, n)
      await shows('Pasted text.txt')
    })
    And('I paste another text of {int} characters into the composer', pastesText)
    Then('the composer shows {string} and {string}', async (_ctx, a: string, b: string) => {
      await shows(a, b)
    })
  })

  Scenario(
    'a pasted text goes back into the field with "Paste as text", at the cursor',
    ({ Given, When, Then, And }) => {
      Given('an open conversation, where a pasted text is attached above {int} characters', async (_ctx, n: number) => {
        backend.state.pasteTextChars = n
        await opensConversation()
      })
      And('I typed {string} with the cursor after {string}', async (_ctx, text: string, before: string) => {
        await user.type(field(), text)
        field().setSelectionRange(before.length, before.length)
      })
      When('I paste the text {string} into the composer', (_ctx, text: string) => {
        paste([], text)
      })
      Then('the composer shows {string}', async (_ctx, name: string) => {
        await shows(name)
      })
      And('the message field reads {string}', (_ctx, text: string) => {
        expect(field()).toHaveValue(text)
      })
      When('I choose {string}', async (_ctx, label: string) => {
        await user.click(screen.getByRole('button', { name: label }))
      })
      Then('the composer shows no attachment', () => {
        expect(screen.queryByRole('list', { name: 'Attachments' })).toBeNull()
      })
      And('{string} is freed', (_ctx, name: string) => {
        expect(backend.calls.removed).toEqual([[`id-${name}`, name]])
      })
      And('the message field reads {string}, with the cursor after {string}', (_ctx, text: string, after: string) => {
        expect(field()).toHaveValue(text)
        expect(field()).toHaveFocus()
        expect(field().selectionStart).toBe(text.indexOf(after) + after.length)
      })
    },
  )

  Scenario(
    'a pasted text over the text budget still offers its choices, and "Paste as text"',
    ({ Given, When, Then, And }) => {
      Given('an open conversation, where a pasted text is attached above {int} characters', async (_ctx, n: number) => {
        backend.state.pasteTextChars = n
        await opensConversation()
      })
      When(
        'I paste a text of {int} characters into the composer, over the text budget of {int} bytes',
        (_ctx, n: number, limit: number) => {
          backend.state.respond = (name) => ({
            name,
            attachment: {
              id: `id-${name}`,
              name,
              mediaType: 'text/plain; charset=utf-8',
              size: n,
              kind: 'text',
              overflow: { size: n, limit, lines: 1, keptLines: 0 },
            },
          })
          paste([], 'x'.repeat(n))
        },
      )
      Then('the chip {string} reads {string}', reads)
      And('the chip {string} offers {string}', offers)
    },
  )

  Scenario(
    'an image and a short text pasted together: the image is attached and the text typed in',
    ({ Given, When, Then, And }) => {
      Given('an open conversation, at 14:05', async () => {
        at(14, 5)
        await opensConversation()
      })
      When('I paste a PNG screenshot and the text {string} into the composer', (_ctx, text: string) => {
        paste([screenshot()], text)
      })
      Then('the composer shows {string}', async (_ctx, name: string) => {
        await shows(name)
      })
      And('the message field reads {string}', (_ctx, text: string) => {
        expect(field()).toHaveValue(text)
      })
    },
  )

  Scenario('an image and a long text pasted together are both attached', ({ Given, When, Then, And }) => {
    Given(
      'an open conversation, at 14:05, where a pasted text is attached above {int} characters',
      async (_ctx, n: number) => {
        at(14, 5)
        backend.state.pasteTextChars = n
        await opensConversation()
      },
    )
    When('I paste a PNG screenshot and the text {string} into the composer', (_ctx, text: string) => {
      paste([screenshot()], text)
    })
    Then('the composer shows {string} and {string}', async (_ctx, a: string, b: string) => {
      await shows(a, b)
    })
    And('the message field is empty', emptyField)
  })

  Scenario('the clipboard is read only from the paste gesture', ({ Given, When, Then }) => {
    Given('an open conversation', opensConversation)
    When('I paste a PNG screenshot into the composer', async () => {
      paste([screenshot()])
      await waitFor(() => {
        expect(backend.calls.registered).toHaveLength(1)
      })
    })
    Then('the composer never reads the clipboard itself', () => {
      expect(clipboardReads).toEqual([])
    })
  })

  Scenario('the names of pasted files are translated', ({ Given, When, Then, And }) => {
    Given(
      'an open conversation, at 09:41, in {string}, where a pasted text is attached above {int} characters',
      async (_ctx, locale: string, n: number) => {
        at(9, 41)
        backend.state.pasteTextChars = n
        await open(locale as 'fr')
      },
    )
    When('I paste a PNG screenshot and the text {string} into the composer', (_ctx, text: string) => {
      paste([screenshot()], text)
    })
    Then('the composer shows {string} and {string}', async (_ctx, a: string, b: string) => {
      await shows(a, b)
    })
    And('the chip {string} offers {string}', offers)
  })
  Scenario('a pasted file over the per-file limit is refused without being read', ({ Given, When, Then, And }) => {
    // Mock calls are cleared between steps: the reads are counted here.
    let reads = 0
    const readBytes = () => {
      reads++
      return Promise.resolve(new ArrayBuffer(0))
    }
    Given('an open conversation, where a file may hold {int} bytes', async (_ctx, n: number) => {
      backend.state.maxFileBytes = n
      await opensConversation()
    })
    When('I paste the file {string} of {int} bytes copied in the file manager', (_ctx, name: string, size: number) => {
      const file = new File([new Uint8Array(size)], name, { type: 'application/pdf' })
      Object.defineProperty(file, 'arrayBuffer', { value: readBytes })
      paste([file])
    })
    Then('the chip {string} reads {string}', async (_ctx, name: string, text: string) => {
      await waitFor(() => {
        expect(chip(name)).toHaveTextContent(text)
      })
    })
    And('{string} was never read, nor sent to Kleia', () => {
      expect(reads).toBe(0)
      expect(backend.calls.registered).toEqual([])
    })
  })

  Scenario('pasted files show loading at once, and Enter waits for them', ({ Given, When, Then, And }) => {
    let finish: () => void = () => undefined
    Given('an open conversation, at 14:05', async () => {
      at(14, 5)
      await opensConversation()
    })
    And('I typed {string}', async (_ctx, text: string) => {
      await user.type(field(), text)
    })
    When('I paste a PNG screenshot that takes time to read', () => {
      const file = screenshot()
      const bytes = new Promise<ArrayBuffer>((resolve) => {
        finish = () => {
          resolve(PNG.slice().buffer)
        }
      })
      Object.defineProperty(file, 'arrayBuffer', { value: () => bytes })
      paste([file])
    })
    Then('the chip {string} is loading at once', (_ctx, name: string) => {
      expect(chip(name)).toHaveAttribute('aria-busy', 'true')
    })
    When('I press Enter', async () => {
      await user.type(field(), '{Enter}')
    })
    Then('nothing is sent', () => {
      expect(backend.calls.sent).toEqual([])
    })
    When('the screenshot is read', () => {
      finish()
    })
    Then('the composer shows {string}', async (_ctx, name: string) => {
      await shows(name)
    })
    And('the message field reads {string}', (_ctx, text: string) => {
      expect(field()).toHaveValue(text)
    })
  })

  Scenario('a copy from a spreadsheet pastes as its text, without its picture', ({ Given, When, Then, And }) => {
    Given('an open conversation', opensConversation)
    When('I paste cells copied from a spreadsheet: a picture of them, their text and their HTML', () => {
      paste([screenshot()], 'Q3\t120\nQ4\t95', '<table><tr><td>Q3</td><td>120</td></tr></table>')
    })
    Then('the field pastes it itself', fieldPastes)
    And('nothing is registered', async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
      expect(backend.calls.registered).toEqual([])
      expect(screen.queryByRole('list', { name: 'Attachments' })).toBeNull()
    })
  })

  Scenario(
    'a text typed in by Kleia goes through the editing command, so Undo takes it back',
    ({ Given, When, Then, And }) => {
      // Mock calls are cleared between steps: the commands are recorded here.
      const commands: unknown[][] = []
      const command = (name: string, ui: boolean, value: string) => {
        commands.push([name, ui, value])
        // As the WebView does: the text is inserted at the selection, and the field told.
        const el = document.activeElement
        if (name !== 'insertText' || !(el instanceof HTMLTextAreaElement)) {
          return false
        }
        el.setRangeText(value, el.selectionStart, el.selectionEnd, 'end')
        fireEvent.input(el, { target: { value: el.value } })
        return true
      }
      Given('an open conversation, at 14:05, in a WebView with the editing command', async () => {
        at(14, 5)
        Object.defineProperty(document, 'execCommand', { value: command, configurable: true })
        await opensConversation()
      })
      When('I paste a PNG screenshot and the text {string} into the composer', (_ctx, text: string) => {
        paste([screenshot()], text)
      })
      Then('{string} is typed in through the editing command', (_ctx, text: string) => {
        expect(commands).toEqual([['insertText', false, text]])
      })
      And('the message field reads {string}', (_ctx, text: string) => {
        expect(field()).toHaveValue(text)
      })
    },
  )

  Scenario('the setting is read again when the field gets the focus', ({ Given, When, Then, And }) => {
    Given('an open conversation, where a pasted text is attached above {int} characters', async (_ctx, n: number) => {
      backend.state.pasteTextChars = n
      await opensConversation()
    })
    When('the setting is lowered to {int} characters', (_ctx, n: number) => {
      backend.state.pasteTextChars = n
    })
    And('I focus the field and paste a text of {int} characters', async (_ctx, n: number) => {
      const calls = backend.chat.AttachmentLimits.mock.calls.length
      await user.click(field())
      await waitFor(() => {
        expect(backend.chat.AttachmentLimits.mock.calls.length).toBeGreaterThan(calls)
      })
      // The answer is read before the paste.
      await new Promise((resolve) => setTimeout(resolve, 0))
      paste([], 'x'.repeat(n))
    })
    Then('the composer shows {string}', async (_ctx, name: string) => {
      await shows(name)
    })
  })
})
