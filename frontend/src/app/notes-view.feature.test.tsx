import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { afterAll, beforeAll, expect, vi } from 'vitest'
import { App } from './App'

// In-memory notes folder behind the generated bindings, a conversation whose
// assistant turn holds a notes tool call, and the notes:changed event.
const backend = vi.hoisted(() => {
  interface Note {
    id: string
    title: string
    created: string
    updated: string
    body: string
  }
  const state: {
    notes: Note[]
    toolCall: Record<string, unknown> | undefined
    calls: string[]
    clock: number
  } = { notes: [], toolCall: undefined, calls: [], clock: 0 }
  const listeners = new Set<() => void>()
  const changed = () => {
    listeners.forEach((l) => {
      l()
    })
  }
  const refuse = (code: string) => Promise.reject(new Error(code, { cause: JSON.stringify({ code }) }))
  const find = (id: string) => state.notes.find((n) => n.id === id)
  // Every write gets a later date, as the store gives it.
  const now = () => `2026-11-22T09:00:${String(state.clock++).padStart(2, '0')}Z`
  const summary = ({ id, title, created, updated }: Note) => ({ id, title, created, updated })
  const sorted = () => [...state.notes].sort((a, b) => b.updated.localeCompare(a.updated))
  return {
    state,
    changed,
    now,
    listeners,
    reset() {
      state.notes = []
      state.toolCall = undefined
      state.calls.length = 0
      state.clock = 0
      listeners.clear()
    },
    conversations: {
      List: () =>
        Promise.resolve([
          { id: 'c1', title: 'My notes', pinned: false, tainted: false, updatedAt: '2026-11-22T09:00:00Z' },
        ]),
      Search: () => Promise.resolve([]),
    },
    chat: {
      Open: () =>
        Promise.resolve({
          id: 'c1',
          title: 'My notes',
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: [
            { role: 'user', text: 'Look at my notes' },
            {
              role: 'assistant',
              text: 'Here they are.',
              toolCalls: state.toolCall === undefined ? [] : [state.toolCall],
            },
          ],
        }),
      Send: () => Promise.resolve(),
      Cancel: () => Promise.resolve(true),
    },
    notes: {
      List: () => Promise.resolve(sorted().map(summary)),
      Search: (query: string) => {
        const q = query.toLowerCase()
        return Promise.resolve(
          sorted()
            .filter((n) => n.title.toLowerCase().includes(q) || n.body.toLowerCase().includes(q))
            .map((n) => ({ ...summary(n), snippet: n.body })),
        )
      },
      Get: (id: string) => {
        const note = find(id)
        return note === undefined ? refuse('notes.not_found') : Promise.resolve({ ...note })
      },
      Create: (title: string, body: string) => {
        state.calls.push(`create ${title} | ${body}`)
        const at = now()
        const note = { id: `n${String(state.notes.length + 10)}`, title, created: at, updated: at, body }
        state.notes.push(note)
        changed()
        return Promise.resolve({ ...note })
      },
      Delete: (id: string) => {
        state.calls.push(`delete ${id}`)
        if (find(id) === undefined) {
          return refuse('notes.not_found')
        }
        state.notes = state.notes.filter((n) => n.id !== id)
        changed()
        return Promise.resolve()
      },
      Update: (id: string, title: string | null, body: string | null, base: string) => {
        state.calls.push(`update ${id} ${base} | ${body ?? ''}`)
        const note = find(id)
        if (note === undefined) {
          return refuse('notes.not_found')
        }
        if (note.updated !== base) {
          return refuse('notes.conflict')
        }
        Object.assign(note, { updated: now() }, title === null ? {} : { title }, body === null ? {} : { body })
        changed()
        return Promise.resolve({ ...note })
      },
    },
  }
})

vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice',
  () => backend.conversations,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/notesservice', () => backend.notes)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: () => void) => {
      if (name !== 'notes:changed') {
        return () => undefined
      }
      backend.listeners.add(listener)
      return () => backend.listeners.delete(listener)
    },
  },
}))

const feature = await loadFeature('./notes-view.feature')

const panel = (name = 'Notes') => screen.findByRole('complementary', { name })
const thread = () => screen.getByRole('main')
const textField = async () => within(await panel()).findByRole('textbox', { name: 'Text of the note (Markdown)' })

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  // Today is November 22, 2026: only the date is fixed, the timers run.
  beforeAll(() => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date(2026, 10, 22, 10, 0) })
  })
  afterAll(() => {
    vi.useRealTimers()
  })
  BeforeEachScenario(() => {
    user = userEvent.setup()
  })

  // jsdom does no layout: a click in the side panel lands on its resize
  // handle too, which takes the focus. Fields are focused as a click would,
  // then typed into.
  const typeIn = async (field: HTMLElement, text: string, replace = false) => {
    field.focus()
    if (replace) {
      await user.clear(field)
      field.focus()
    }
    await user.keyboard(text)
  }
  const openPanel = async () => {
    if (screen.queryByRole('navigation', { name: 'Sidebar' }) === null) {
      render(<App />)
    }
    const nav = await screen.findByRole('navigation', { name: 'Sidebar' })
    await user.click(within(nav).getByRole('button', { name: /^Notes/ }))
    await panel()
  }
  const openNote = async (_ctx: unknown, title: string) => {
    await user.click(await within(await panel()).findByRole('button', { name: `Open “${title}”` }))
  }
  const openInEditor = async (_ctx: unknown, title: string) => {
    await openPanel()
    await openNote(_ctx, title)
    await waitFor(async () => {
      expect(await within(await panel()).findByRole('textbox', { name: 'Title' })).toHaveValue(title)
    })
  }
  const changeText = async (_ctx: unknown, text: string) => {
    await typeIn(await textField(), text, true)
  }
  const click = async (_ctx: unknown, name: string) => {
    await user.click(within(await panel()).getByRole('button', { name }))
  }
  const listed = async (_ctx: unknown, titles: string) => {
    const side = within(await panel())
    await waitFor(() => {
      const list = side.getByRole('list', { name: 'Notes' })
      expect(
        within(list)
          .getAllByRole('listitem')
          .map((li) => li.getAttribute('aria-label'))
          .join(', '),
      ).toBe(titles)
    })
  }
  const saved = async (_ctx: unknown, id: string, base: string, text: string) => {
    await waitFor(() => {
      expect(backend.state.calls).toContain(`update ${id} ${base} | ${text}`)
    })
  }
  const noUnsaved = async (_ctx: unknown, text: string) => {
    const side = within(await panel())
    await waitFor(() => {
      expect(side.queryByText(text)).toBeNull()
    })
  }
  const asked = async (_ctx: unknown, question: string) => {
    expect(await screen.findByRole('alertdialog', { name: question })).toBeVisible()
  }
  // A confirmation dialog hides the rest of the window from assistive
  // technologies: the text is looked up behind it too.
  const showsText = async (_ctx: unknown, text: string) => {
    const side = await screen.findByRole('complementary', { name: 'Notes', hidden: true })
    const field = await within(side).findByRole('textbox', { name: 'Text of the note (Markdown)', hidden: true })
    await waitFor(() => {
      expect(field).toHaveValue(text)
    })
  }
  const assistantChanges = (_ctx: unknown, id: string, body: string) => {
    const note = backend.state.notes.find((n) => n.id === id)
    if (note !== undefined) {
      Object.assign(note, { body, updated: backend.now() })
    }
    backend.changed()
  }
  const toolCall = (name: string, data: unknown, result = 'Done.') => {
    backend.state.toolCall = { id: 'c1t1', name, args: {}, status: 'success', known: true, result, data }
  }
  const openConversation = async () => {
    render(<App />)
    await user.click(await screen.findByRole('button', { name: /^My notes/ }))
    await screen.findByText('Here they are.')
  }

  Background(({ Given }) => {
    Given('my notes are:', (_ctx, rows: { id: string; title: string; updated: string; body: string }[]) => {
      backend.reset()
      backend.state.notes = rows.map((r) => ({ ...r, created: '2026-11-01T08:00:00Z' }))
    })
  })

  Scenario('the notes panel opens from the sidebar with the notes, the most recent first', ({ When, Then, And }) => {
    When('I open {string} in the sidebar', openPanel)
    Then('the notes listed are {string}', listed)
    And('{string} shows the date {string}', async (_ctx, title: string, date: string) => {
      const item = await within(await panel()).findByRole('listitem', { name: title })
      expect(within(item).getByText(date)).toBeVisible()
    })
  })

  Scenario('the search filters the notes', ({ Given, When, Then }) => {
    Given('the side panel {string} is open', openPanel)
    When('I search the notes for {string}', async (_ctx, query: string) => {
      await typeIn(within(await panel()).getByRole('searchbox', { name: 'Search the notes' }), query)
    })
    Then('the notes listed are {string}', listed)
  })

  Scenario('editing and saving a note', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    When('I change its text to {string} and click {string}', async (_ctx, text: string, name: string) => {
      await changeText(_ctx, text)
      await click(_ctx, name)
    })
    Then('the note {string} is saved, based on {string}, with the text {string}', saved)
    And('the editor does not show {string}', noUnsaved)
  })

  Scenario('the keyboard shortcut saves the note', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    And('I changed its text to {string}', changeText)
    When('I press Ctrl+S', async () => {
      ;(await textField()).focus()
      await user.keyboard('{Control>}s{/Control}')
    })
    Then('the note {string} is saved, based on {string}, with the text {string}', saved)
  })

  Scenario('the preview renders the Markdown', ({ Given, When, Then }) => {
    Given('the note {string} is open in the editor', openInEditor)
    When('I switch to {string}', async (_ctx, mode: string) => {
      await user.click(within(await panel()).getByRole('radio', { name: mode }))
    })
    Then('the preview shows {string} in bold', async (_ctx, text: string) => {
      expect((await within(await panel()).findByText(text)).tagName).toBe('STRONG')
      expect(within(await panel()).queryByRole('textbox', { name: 'Text of the note (Markdown)' })).toBeNull()
    })
  })

  Scenario('the split view shows the text beside its live preview', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    When('I switch to {string}', async (_ctx, mode: string) => {
      await user.click(within(await panel()).getByRole('radio', { name: mode }))
    })
    And('I changed its text to {string}', changeText)
    Then('the live preview shows {string} in bold', async (_ctx, text: string) => {
      const preview = within(await panel()).getByRole('region', { name: 'Preview' })
      expect((await within(preview).findByText(text)).tagName).toBe('STRONG')
    })
    And('the editor still shows the text {string}', showsText)
  })

  Scenario('creating a note', ({ Given, When, Then, And }) => {
    Given('the side panel {string} is open', openPanel)
    When('I create the note {string} with the text {string}', async (_ctx, title: string, text: string) => {
      await click(_ctx, 'New note')
      await typeIn(await within(await panel()).findByRole('textbox', { name: 'Title' }), title)
      await typeIn(await textField(), text)
      await click(_ctx, 'Save')
    })
    Then('the note {string} is created with the text {string}', async (_ctx, title: string, text: string) => {
      await waitFor(() => {
        expect(backend.state.calls).toContain(`create ${title} | ${text}`)
      })
    })
    And('the editor does not show {string}', noUnsaved)
  })

  Scenario('leaving a note with unsaved changes asks first', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    And('I changed its text to {string}', changeText)
    When('I go back to all the notes', async () => {
      await click(undefined, 'All notes')
    })
    Then('I am asked {string}', asked)
    And('the editor still shows the text {string}', showsText)
  })

  Scenario('discarding the unsaved changes', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    And('I changed its text to {string}', changeText)
    And('I went back to all the notes', async () => {
      await click(undefined, 'All notes')
    })
    When('I choose {string}', async (_ctx, name: string) => {
      await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name }))
    })
    Then('the notes listed are {string}', listed)
    And('the note {string} was not saved', (_ctx, id: string) => {
      expect(backend.state.calls.filter((c) => c.startsWith(`update ${id}`))).toEqual([])
    })
  })

  Scenario('closing the panel with unsaved changes asks first', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    And('I changed its text to {string}', changeText)
    When('I close the side panel', async () => {
      await user.click(within(await panel()).getByRole('button', { name: 'Close panel' }))
    })
    Then('I am asked {string}', asked)
  })

  Scenario('a note changed meanwhile is not overwritten', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    And('I changed its text to {string}', changeText)
    And('the assistant changed the text of the note {string} to {string}', assistantChanges)
    When('I click {string}', click)
    Then('the editor says {string}', async (_ctx, message: string) => {
      expect(await within(await panel()).findByRole('alert')).toHaveTextContent(message)
    })
    And('the editor still shows the text {string}', showsText)
  })

  Scenario('reloading after a conflict shows the current note', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    And('I changed its text to {string}', changeText)
    And('the assistant changed the text of the note {string} to {string}', assistantChanges)
    And('I clicked {string}', async (_ctx, name: string) => {
      await click(_ctx, name)
      await within(await panel()).findByRole('alert')
    })
    When('I click {string} and confirm {string}', async (_ctx, name: string, confirm: string) => {
      await click(_ctx, name)
      await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: confirm }))
    })
    Then('the editor shows the text {string}', showsText)
  })

  Scenario('a change of the assistant refreshes the list', ({ Given, When, Then }) => {
    Given('the side panel {string} is open', async () => {
      await openPanel()
      await listed(undefined, 'Call the notary, Garden')
    })
    When('the assistant creates the note {string}', (_ctx, title: string) => {
      const at = backend.now()
      backend.state.notes.push({ id: 'n9', title, created: at, updated: at, body: '' })
      backend.changed()
    })
    Then('the notes listed are {string}', listed)
  })

  Scenario('a change of the assistant reloads a note open without changes', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    When('the assistant changes the text of the note {string} to {string}', assistantChanges)
    Then('the editor shows the text {string}', showsText)
    And('the editor does not show {string}', noUnsaved)
  })

  Scenario('a note read by the assistant opens in the panel from the thread', ({ Given, When, Then, And }) => {
    Given('a conversation where the assistant read the note {string}', (_ctx, id: string) => {
      const note = backend.state.notes.find((n) => n.id === id)
      toolCall('notes.read', { ...note })
    })
    And('the conversation is open', openConversation)
    When('I click {string} on the note {string} in the thread', async (_ctx, name: string, title: string) => {
      const card = await within(thread()).findByRole('article', { name: title })
      await user.click(within(card).getByRole('button', { name }))
    })
    Then('the side panel {string} shows the note {string} in the editor', async (_ctx, name: string, title: string) => {
      const side = within(await panel(name))
      await waitFor(() => {
        expect(side.getByRole('textbox', { name: 'Title' })).toHaveValue(title)
      })
    })
  })

  Scenario('a search of the assistant lists the hits in the thread', ({ Given, When, Then }) => {
    Given('a conversation where the assistant searched the notes for {string}', (_ctx, query: string) => {
      const hits = backend.state.notes
        .filter((n) => n.body.includes(query))
        .map(({ body, ...n }) => ({ ...n, snippet: body }))
      toolCall('notes.search', { hits })
    })
    When('I open the conversation', openConversation)
    Then('the thread lists the note {string} with {string}', async (_ctx, title: string, snippet: string) => {
      const item = await within(thread()).findByRole('listitem', { name: title })
      expect(within(item).getByText(snippet)).toBeVisible()
    })
  })

  Scenario('a result without usable data keeps the text of the tool block', ({ Given, When, Then, And }) => {
    Given(
      'a conversation where the list of the assistant returned unreadable data and the text {string}',
      (_ctx, text: string) => {
        toolCall('notes.list', { notes: 'not a list' }, text)
      },
    )
    When('I open the conversation', openConversation)
    And('I expand the block {string}', async (_ctx, name: string) => {
      // A built-in tool reads as its action; its details name the tool (F1-8).
      await user.click(await screen.findByRole('button', { name: /^Details of / }))
      expect(await screen.findByText(name)).toBeVisible()
    })
    Then('the result {string} is shown as text', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
      expect(within(thread()).queryByRole('list', { name: 'Notes' })).toBeNull()
    })
  })

  Scenario('a refused action shows its translated message', ({ Given, When, Then, And }) => {
    Given('the side panel {string} is open', openPanel)
    And('the note {string} no longer exists', async (_ctx, id: string) => {
      await within(await panel()).findByRole('button', { name: 'Open “Call the notary”' })
      backend.state.notes = backend.state.notes.filter((n) => n.id !== id)
    })
    When('I open the note {string}', openNote)
    Then('the side panel {string} shows the error {string}', async (_ctx, name: string, message: string) => {
      expect(await within(await panel(name)).findByRole('alert')).toHaveTextContent(message)
    })
  })

  const deleteAndChoose = async (_ctx: unknown, button: string, choice: string, question: string) => {
    await click(undefined, button)
    const dialog = await screen.findByRole('alertdialog', { name: question })
    await user.click(within(dialog).getByRole('button', { name: choice }))
    await waitFor(() => {
      expect(screen.queryByRole('alertdialog')).toBeNull()
    })
  }

  Scenario('deleting a note after confirming', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    And('I changed its text to {string}', changeText)
    When('I click {string} and choose {string} in {string}', deleteAndChoose)
    Then('the notes listed are {string}', listed)
    And('the note {string} was deleted', (_ctx, id: string) => {
      expect(backend.state.calls).toContain(`delete ${id}`)
    })
  })

  Scenario('cancelling the deletion keeps the note', ({ Given, When, Then, And }) => {
    Given('the note {string} is open in the editor', openInEditor)
    When('I click {string} and choose {string} in {string}', deleteAndChoose)
    Then('the note {string} was not deleted', (_ctx, id: string) => {
      expect(backend.state.calls).not.toContain(`delete ${id}`)
    })
    And('the editor still shows the text {string}', showsText)
  })

  Scenario('the scratchpad of the assistant stays folded and is saved as a note', ({ Given, When, Then, And }) => {
    Given(
      'a conversation where the assistant wrote the scratchpad {string} on {string}',
      (_ctx, content: string, updated: string) => {
        backend.state.toolCall = {
          id: 'c1t1',
          name: 'scratchpad.write',
          args: { content },
          status: 'success',
          known: true,
          result: 'Scratchpad saved (16 bytes).',
          data: { content, updated, size: new TextEncoder().encode(content).length },
        }
      },
    )
    When('I open the conversation', openConversation)
    Then('the block {string} is folded and says {string}', async (_ctx, _tool: string, text: string) => {
      // scratchpad.write reads as its action (F1-8).
      expect(await screen.findByRole('button', { name: 'Details of Wrote the scratchpad' })).toHaveAttribute(
        'aria-expanded',
        'false',
      )
      expect(within(thread()).getByText(text)).toBeVisible()
    })
    When('I click {string} under the scratchpad', async (_ctx, name: string) => {
      await user.click(within(thread()).getByRole('button', { name }))
    })
    Then('the note {string} is created with the text {string}', async (_ctx, title: string, text: string) => {
      await waitFor(() => {
        expect(backend.state.calls).toContain(`create ${title} | ${text}`)
      })
    })
    And('the side panel {string} shows the note {string} in the editor', async (_ctx, name: string, title: string) => {
      const side = within(await panel(name))
      await waitFor(() => {
        expect(side.getByRole('textbox', { name: 'Title' })).toHaveValue(title)
      })
    })
  })

  Scenario('an empty scratchpad offers nothing to save', ({ Given, When, Then }) => {
    Given('a conversation where the assistant read an empty scratchpad', () => {
      toolCall('scratchpad.read', { content: '', updated: '0001-01-01T00:00:00Z', size: 0 }, 'The scratchpad is empty.')
    })
    When('I open the conversation', openConversation)
    Then('the thread offers no {string}', async (_ctx, name: string) => {
      await screen.findByRole('button', { name: 'Details of Read the scratchpad' })
      expect(within(thread()).queryByRole('button', { name })).toBeNull()
    })
  })
})
