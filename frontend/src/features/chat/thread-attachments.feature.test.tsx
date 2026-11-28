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
  available: boolean
  pages?: number
  durationSeconds?: number
}

const backend = vi.hoisted(() => {
  const state: { messages: unknown[]; running: boolean; refuse: unknown } = {
    messages: [],
    running: false,
    refuse: undefined,
  }
  // Each step is a test and mock calls are cleared between tests: the calls
  // are recorded here.
  const calls = { opened: [] as string[], saved: [] as string[], cancelled: [] as string[] }
  const refused = () =>
    state.refuse === undefined ? Promise.resolve() : Promise.reject(new Error('refused', { cause: state.refuse }))
  return {
    state,
    calls,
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
      Cancel: vi.fn((id: string) => {
        calls.cancelled.push(id)
        return Promise.resolve(true)
      }),
      OpenAttachment: vi.fn((conversation: string, id: string) => {
        calls.opened.push(`${conversation}/${id}`)
        return refused()
      }),
      SaveAttachment: vi.fn((conversation: string, id: string) => {
        calls.saved.push(`${conversation}/${id}`)
        return refused()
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
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./thread-attachments.feature')

const MEDIA: Record<string, [string, string]> = {
  png: ['image', 'image/png'],
  jpg: ['image', 'image/jpeg'],
  pdf: ['pdf', 'application/pdf'],
  mp3: ['audio', 'audio/mpeg'],
}

function info(name: string, extra: Partial<Info> = {}): Info {
  const [kind, mediaType] = MEDIA[name.split('.').pop() ?? ''] ?? ['text', 'text/plain']
  return { id: `id-${name}`, name, mediaType, size: 1200, kind, available: true, ...extra }
}

const url = (name: string) => `/attachments/id-${name}?name=${encodeURIComponent(name)}`

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.state.messages = []
    backend.state.running = false
    backend.state.refuse = undefined
    backend.calls.opened.length = 0
    backend.calls.saved.length = 0
    backend.calls.cancelled.length = 0
    user = userEvent.setup()
  })

  const reopen = async (text: string, attachments: Info[], options: { running?: boolean; locale?: 'fr' } = {}) => {
    backend.state.messages = [
      { role: 'user', text, at: '2026-11-22T09:00:00Z', attachments },
      { role: 'assistant', text: 'Seen.' },
    ]
    backend.state.running = options.running ?? false
    const view = (
      <ChatView
        conversationId="c1"
        createConversation={() => Promise.resolve('c1')}
        onConversationCreated={vi.fn()}
        onShowSources={vi.fn()}
      />
    )
    if (options.locale === undefined) {
      render(view)
    } else {
      renderInLocale(view, options.locale)
    }
    await screen.findByText(text)
  }
  const threeFiles = (_ctx: unknown, text: string, a: string, b: string, c: string) =>
    reopen(text, [info(a), info(b), info(c)])
  const goneFiles = (_ctx: unknown, text: string, a: string, b: string) =>
    reopen(text, [info(a, { available: false }), info(b, { available: false })])
  const thread = () => screen.getByRole('region', { name: 'Conversation' })
  const card = (name: string) => {
    const item = within(thread()).getByTitle(name).closest('li')
    if (item === null) {
      throw new Error(`no card ${name}`)
    }
    return item
  }
  const thumbnails = () => within(thread()).getByRole('list', { name: /^(Images)$/ })
  const lightbox = () => screen.getByRole('dialog')
  const showsImage = (_ctx: unknown, name: string) => {
    const dialog = lightbox()
    expect(within(dialog).getByRole('heading', { name })).toBeVisible()
    expect(within(dialog).getByRole('img', { name })).toHaveAttribute('src', url(name))
  }
  // A card's button by the text it shows.
  const button = (name: string, label: string) => {
    const found = within(card(name)).getByText(label).closest('button')
    if (found === null) {
      throw new Error(`no ${label} on ${name}`)
    }
    return found
  }
  const clickOn = async (_ctx: unknown, label: string, name: string) => {
    await user.click(button(name, label))
  }
  const announced = (_ctx: unknown, text: string) => {
    const region = within(lightbox()).getByText(text)
    expect(region).toHaveAttribute('aria-live', 'polite')
  }
  const unavailableThumbnail = (_ctx: unknown, name: string, text: string) => {
    const item = within(thumbnails()).getByTitle(name)
    expect(item).toHaveTextContent(text)
    expect(item.querySelector('img')).toBeNull()
    expect(within(thumbnails()).queryByRole('button')).toBeNull()
  }
  const cardReads = (_ctx: unknown, name: string, text: string) => {
    expect(card(name)).toHaveTextContent(text)
  }

  Scenario('a reopened conversation shows the attachments of a turn above its text', ({ Given, Then, And }) => {
    Given('a reopened conversation whose turn {string} holds {string}, {string} and {string}', threeFiles)
    Then('the turn {string} shows its attachments above its text', (_ctx, text: string) => {
      const bubble = within(thread()).getByText(text)
      for (const list of [thumbnails(), within(thread()).getByRole('list', { name: 'Files' })]) {
        expect(list.compareDocumentPosition(bubble) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
      }
    })
    And(
      'the images {string} and {string} are thumbnails from the attachment route, loaded lazily',
      (_ctx, a: string, b: string) => {
        const images = thumbnails().querySelectorAll('img')
        expect([...images].map((i) => i.getAttribute('src'))).toEqual([url(a), url(b)])
        for (const image of images) {
          expect(image).toHaveAttribute('loading', 'lazy')
        }
      },
    )
    And('the thumbnail buttons are named {string} and {string}', (_ctx, a: string, b: string) => {
      expect(
        within(thumbnails())
          .getAllByRole('button')
          .map((button) => button.getAttribute('aria-label')),
      ).toEqual([a, b])
    })
    And(
      'the file {string} is a card with the icon of the kind {string}, its name and {string}',
      (_ctx, name: string, kind: string, size: string) => {
        const item = card(name)
        expect(item.querySelector(`[data-kind="${kind}"]`)).not.toBeNull()
        expect(item.querySelector('img')).toBeNull()
        expect(within(item).getByText(name)).toBeVisible()
        expect(item).toHaveTextContent(size)
      },
    )
    And(
      'the buttons of the card {string} are named {string} and {string}',
      (_ctx, name: string, open: string, save: string) => {
        expect(
          within(card(name))
            .getAllByRole('button')
            .map((b) => b.getAttribute('aria-label')),
        ).toEqual([open, save])
      },
    )
  })

  Scenario('a card shows the page count or the duration when known', ({ Given, Then, And }) => {
    Given(
      'a reopened conversation whose turn {string} holds {string} of {int} pages and {string} of {int} seconds',
      (_ctx, text: string, pdf: string, pages: number, audio: string, seconds: number) =>
        reopen(text, [info(pdf, { pages }), info(audio, { durationSeconds: seconds })]),
    )
    Then('the card {string} reads {string}', cardReads)
    And('the card {string} reads {string}', cardReads)
  })

  Scenario(
    'a thumbnail opens the image in the lightbox, with previous and next among the images',
    ({ Given, When, Then, And }) => {
      Given('a reopened conversation whose turn {string} holds {string}, {string} and {string}', threeFiles)
      When('I click the thumbnail {string}', async (_ctx, name: string) => {
        await user.click(within(thumbnails()).getByRole('button', { name: `Open image ${name}` }))
      })
      Then('the lightbox shows the full image {string}, from the attachment route, with its name', showsImage)
      And('{string} is announced', announced)
      When('I click {string}', async (_ctx, label: string) => {
        await user.click(within(lightbox()).getByRole('button', { name: label }))
      })
      Then('the lightbox shows {string}', showsImage)
      And('the position {string} is announced', announced)
      When('I go back with {string}', async (_ctx, label: string) => {
        await user.click(within(lightbox()).getByRole('button', { name: label }))
      })
      Then('the lightbox is back on {string}', showsImage)
      When('I press the Right arrow key', async () => {
        await user.keyboard('{ArrowRight}')
      })
      Then('the lightbox has moved to {string}', showsImage)
      When('I press the Left arrow key', async () => {
        await user.keyboard('{ArrowLeft}')
      })
      Then('the lightbox has moved back to {string}', showsImage)
    },
  )

  Scenario('Esc closes the lightbox and does not stop the agent', ({ Given, When, Then, And }) => {
    Given(
      'a reopened conversation whose turn {string} holds {string}, {string} and {string}, while the agent runs',
      (_ctx, text: string, a: string, b: string, c: string) =>
        reopen(text, [info(a), info(b), info(c)], { running: true }),
    )
    When('I click the thumbnail {string}', async (_ctx, name: string) => {
      await user.click(within(thumbnails()).getByRole('button', { name: `Open image ${name}` }))
      expect(lightbox()).toBeVisible()
    })
    And('I press Escape', async () => {
      await user.keyboard('{Escape}')
    })
    Then('the lightbox is closed', async () => {
      await waitFor(() => {
        expect(screen.queryByRole('dialog')).toBeNull()
      })
    })
    And('the agent was not stopped', () => {
      expect(backend.calls.cancelled).toEqual([])
    })
    When('I press Escape again', async () => {
      await user.keyboard('{Escape}')
    })
    Then('the agent is stopped', () => {
      expect(backend.calls.cancelled).toEqual(['c1'])
    })
  })

  Scenario('Open and Save as act on the file of the card', ({ Given, When, Then }) => {
    Given('a reopened conversation whose turn {string} holds {string}, {string} and {string}', threeFiles)
    When('I click {string} on the card {string}', clickOn)
    Then('Kleia is asked to open {string} of this conversation', (_ctx, name: string) => {
      expect(backend.calls.opened).toEqual([`c1/id-${name}`])
    })
    When('I choose {string} on the card {string}', clickOn)
    Then('Kleia is asked to save {string} of this conversation', (_ctx, name: string) => {
      expect(backend.calls.saved).toEqual([`c1/id-${name}`])
    })
  })

  Scenario('a Markdown file is read in the app, rendered', ({ Given, When, Then }) => {
    const fetched: string[] = []
    Given(
      'a reopened conversation whose turn {string} holds the Markdown file {string} reading {string}',
      async (_ctx, text: string, name: string, content: string) => {
        // The asset route answers the attachment; the Wails runtime's own
        // calls go through fetch too and never settle, as in the setup.
        vi.stubGlobal(
          'fetch',
          vi.fn((input: unknown) => {
            if (typeof input !== 'string' || !input.startsWith('/attachments/')) {
              return new Promise(() => undefined)
            }
            fetched.push(input)
            return Promise.resolve(new Response(content, { headers: { 'content-type': 'text/plain; charset=utf-8' } }))
          }),
        )
        await reopen(text, [info(name)])
      },
    )
    When('I click {string} on the card {string}', clickOn)
    Then(
      'the reader {string} shows {string} in bold, read from the attachment route',
      async (_ctx, name: string, text: string) => {
        const dialog = await screen.findByRole('dialog', { name })
        expect((await within(dialog).findByText(text)).tagName).toBe('STRONG')
        expect(fetched).toEqual([`/attachments/id-${name}`])
      },
    )
    When('I switch the reader to {string}', async (_ctx, view: string) => {
      await user.click(within(screen.getByRole('dialog')).getByRole('radio', { name: view }))
    })
    Then('the reader {string} shows the source {string}', (_ctx, name: string, source: string) => {
      expect(within(screen.getByRole('dialog', { name })).getByText(source)).toBeVisible()
      vi.unstubAllGlobals()
    })
  })

  Scenario("Escape in the reader's find bar closes the bar, not the reader", ({ Given, When, And, Then }) => {
    Given(
      'a reopened conversation whose turn {string} holds the Markdown file {string} reading {string}',
      async (_ctx, text: string, name: string, content: string) => {
        vi.stubGlobal(
          'fetch',
          vi.fn((input: unknown) =>
            typeof input === 'string' && input.startsWith('/attachments/')
              ? Promise.resolve(new Response(content, { headers: { 'content-type': 'text/plain; charset=utf-8' } }))
              : new Promise(() => undefined),
          ),
        )
        await reopen(text, [info(name)])
      },
    )
    When('I click {string} on the card {string}', clickOn)
    And('I search the reader for {string} and press Escape', async (_ctx, query: string) => {
      const dialog = await screen.findByRole('dialog')
      await within(dialog).findByText('roses')
      await user.click(within(dialog).getByRole('button', { name: 'Find in document' }))
      await user.type(within(dialog).getByRole('searchbox'), query)
      await user.keyboard('{Escape}')
    })
    Then('the find bar is closed and the reader {string} is still open', (_ctx, name: string) => {
      const dialog = screen.getByRole('dialog', { name })
      expect(within(dialog).queryByRole('searchbox')).toBeNull()
      expect(dialog).toBeVisible()
      vi.unstubAllGlobals()
    })
  })

  Scenario('a failed action shows the message of its code', ({ Given, When, Then, And }) => {
    Given('a reopened conversation whose turn {string} holds {string}, {string} and {string}', threeFiles)
    And('opening a file fails with {string} for {string}', (_ctx, code: string, name: string) => {
      backend.state.refuse = { code, params: { name } }
    })
    When('I click {string} on the card {string}', clickOn)
    Then('the alert {string} is shown', async (_ctx, text: string) => {
      expect(await within(thread()).findByRole('alert')).toHaveTextContent(text)
    })
  })

  Scenario('an attachment whose bytes are gone reads "File no longer available"', ({ Given, Then, And }) => {
    Given('a reopened conversation whose turn {string} holds {string} and {string}, no longer stored', goneFiles)
    Then('the thumbnail {string} is replaced by {string}', unavailableThumbnail)
    And('the card {string} reads {string}', cardReads)
    And('{string} and {string} are disabled on the card {string}', (_ctx, open: string, save: string, name: string) => {
      expect(button(name, open)).toBeDisabled()
      expect(button(name, save)).toBeDisabled()
    })
  })

  Scenario('a thumbnail whose image does not load reads "File no longer available"', ({ Given, When, Then }) => {
    Given('a reopened conversation whose turn {string} holds {string}, {string} and {string}', threeFiles)
    When('the image of {string} fails to load', (_ctx, name: string) => {
      const image = within(thumbnails())
        .getByRole('button', { name: `Open image ${name}` })
        .querySelector('img')
      if (image === null) {
        throw new Error(`no thumbnail ${name}`)
      }
      fireEvent.error(image)
    })
    Then('the thumbnail {string} is replaced by {string}', (_ctx, name: string, text: string) => {
      const item = within(thumbnails()).getByTitle(name)
      expect(item).toHaveTextContent(text)
      expect(item.querySelector('img')).toBeNull()
    })
  })

  Scenario('the attachments of the thread are translated', ({ Given, Then, And }) => {
    Given(
      'a reopened conversation whose turn {string} holds {string} and {string}, no longer stored, in {string}',
      (_ctx, text: string, a: string, b: string) =>
        reopen(text, [info(a, { available: false }), info(b, { available: false })], { locale: 'fr' }),
    )
    Then('the thumbnail {string} is replaced by {string}', (_ctx, name: string, text: string) => {
      expect(within(screen.getByRole('list', { name: 'Images' })).getByTitle(name)).toHaveTextContent(text)
    })
    And('the card {string} reads {string}', cardReads)
    And('the card {string} offers {string} and {string}', (_ctx, name: string, open: string, save: string) => {
      expect(button(name, open)).toBeVisible()
      expect(button(name, save)).toBeVisible()
    })
  })
})
