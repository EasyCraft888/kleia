import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { afterAll, beforeAll, expect, vi } from 'vitest'
import { App } from './App'

// In-memory task file behind the generated bindings, a conversation whose
// assistant turn holds a tasks tool call, and the tasks:changed event.
const backend = vi.hoisted(() => {
  interface Task {
    id: string
    title: string
    done: boolean
    due?: string
    priority: string
  }
  const state: {
    tasks: Task[]
    toolCall: Record<string, unknown> | undefined
    calls: string[]
    next: number
  } = { tasks: [], toolCall: undefined, calls: [], next: 10 }
  const listeners = new Set<() => void>()
  const changed = () => {
    listeners.forEach((l) => {
      l()
    })
  }
  const notFound = () =>
    Promise.reject(new Error('tasks.not_found', { cause: JSON.stringify({ code: 'tasks.not_found' }) }))
  const find = (id: string) => state.tasks.find((t) => t.id === id)
  return {
    state,
    listeners,
    changed,
    reset() {
      state.tasks = []
      state.toolCall = undefined
      state.calls.length = 0
      state.next = 10
      listeners.clear()
    },
    conversations: {
      List: () =>
        Promise.resolve([
          { id: 'c1', title: 'My tasks', pinned: false, tainted: false, updatedAt: '2026-11-21T09:00:00Z' },
        ]),
      Search: () => Promise.resolve([]),
    },
    chat: {
      Open: () =>
        Promise.resolve({
          id: 'c1',
          title: 'My tasks',
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: [
            { role: 'user', text: 'What is left to do?' },
            {
              role: 'assistant',
              text: 'Here is the list.',
              toolCalls: state.toolCall === undefined ? [] : [state.toolCall],
            },
          ],
        }),
      Send: () => Promise.resolve(),
      Cancel: () => Promise.resolve(true),
    },
    tasks: {
      List: (status: string) => {
        state.calls.push(`list ${status}`)
        const all = state.tasks.map((t) => ({ ...t }))
        return Promise.resolve(status === 'all' ? all : all.filter((t) => t.done === (status === 'done')))
      },
      Add: (draft: { title: string; due?: string; priority?: string }) => {
        state.calls.push(`add ${draft.title} ${draft.due ?? ''} ${draft.priority ?? ''}`)
        const task: Task = {
          id: `t${String(state.next++)}`,
          title: draft.title,
          done: false,
          priority: draft.priority ?? 'normal',
        }
        if (draft.due !== undefined && draft.due !== '') {
          task.due = draft.due
        }
        state.tasks.push(task)
        changed()
        return Promise.resolve({ ...task })
      },
      SetDone: (id: string, done: boolean) => {
        state.calls.push(`${done ? 'complete' : 'reopen'} ${id}`)
        const task = find(id)
        if (task === undefined) {
          return notFound()
        }
        task.done = done
        changed()
        return Promise.resolve({ ...task })
      },
      Update: () => Promise.resolve(),
      Delete: (id: string) => {
        state.calls.push(`delete ${id}`)
        if (find(id) === undefined) {
          return notFound()
        }
        state.tasks = state.tasks.filter((t) => t.id !== id)
        changed()
        return Promise.resolve()
      },
    },
  }
})

vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice',
  () => backend.conversations,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/tasksservice', () => backend.tasks)
// The user has no project: the Tasks panel reads them for its filter.
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => ({
  List: () => Promise.resolve([]),
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: () => void) => {
      if (name !== 'tasks:changed') {
        return () => undefined
      }
      backend.listeners.add(listener)
      return () => backend.listeners.delete(listener)
    },
  },
}))

const feature = await loadFeature('./tasks-view.feature')

const panel = (name = 'Tasks') => screen.findByRole('complementary', { name })
const thread = () => screen.getByRole('main')
const panelItem = async (title: string) => within(await panel()).findByRole('listitem', { name: title })
const box = (title: string) => ({ name: `Done: ${title}` })

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  // Today is November 21, 2026: only the date is fixed, the timers run.
  beforeAll(() => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date(2026, 10, 21, 10, 0) })
  })
  afterAll(() => {
    vi.useRealTimers()
  })
  // The background runs before the scenario's own hook: it resets the
  // backend, the hook only the user.
  BeforeEachScenario(() => {
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    expect(backend.state.calls.filter((c) => c.startsWith('update'))).toEqual([])
  })

  const openPanel = async () => {
    if (screen.queryByRole('navigation', { name: 'Sidebar' }) === null) {
      render(<App />)
    }
    const nav = await screen.findByRole('navigation', { name: 'Sidebar' })
    await user.click(within(nav).getByRole('button', { name: /^Tasks/ }))
    await panel()
  }
  const showDone = async () => {
    await user.click(within(await panel()).getByRole('switch', { name: 'Show done tasks' }))
  }
  const listed = async (_ctx: unknown, title: string) => {
    expect(await panelItem(title)).toBeVisible()
  }
  const noLongerListed = async (_ctx: unknown, title: string) => {
    const side = await panel()
    await waitFor(() => {
      expect(within(side).queryByRole('listitem', { name: title })).toBeNull()
    })
  }
  const tick = async (_ctx: unknown, title: string) => {
    await user.click(within(await panelItem(title)).getByRole('checkbox', box(title)))
  }
  const called = (call: string) => async () => {
    await waitFor(() => {
      expect(backend.state.calls).toContain(call)
    })
  }
  const toolCall = (name: string, data: unknown, result = 'Done.') => {
    backend.state.toolCall = { id: 'c1t1', name, args: {}, status: 'success', result, data }
  }
  const listedByAssistant = (_ctx: unknown, a: string, b: string) => {
    toolCall('tasks.list', {
      tasks: backend.state.tasks.filter((t) => t.id === a || t.id === b).map((t) => ({ ...t })),
    })
  }
  const openConversation = async () => {
    render(<App />)
    await user.click(await screen.findByRole('button', { name: /^My tasks/ }))
    await screen.findByText('Here is the list.')
  }
  const threadItem = (title: string) => within(thread()).findByRole('listitem', { name: title })
  const tickedInThread = async (_ctx: unknown, title: string) => {
    const item = await threadItem(title)
    await waitFor(() => {
      expect(within(item).getByRole('checkbox', box(title))).toBeChecked()
    })
  }

  Background(({ Given }) => {
    Given(
      'my tasks are:',
      (_ctx, rows: { id: string; title: string; done: string; due: string; priority: string }[]) => {
        backend.reset()
        backend.state.tasks = rows.map((r) => ({
          id: r.id,
          title: r.title,
          done: r.done === 'yes',
          priority: r.priority,
          ...(r.due === '' ? {} : { due: r.due }),
        }))
      },
    )
  })

  Scenario('the tasks panel opens from the sidebar with the open tasks', ({ When, Then, And }) => {
    When('I open {string} in the sidebar', openPanel)
    Then(
      'the side panel {string} lists {string}, {string} and {string}',
      async (_ctx, name: string, ...titles: string[]) => {
        const side = within(await panel(name))
        await waitFor(() => {
          const list = side.getByRole('list', { name: 'Tasks' })
          expect(
            within(list)
              .getAllByRole('listitem')
              .map((li) => li.getAttribute('aria-label')),
          ).toEqual(titles)
        })
      },
    )
    And('{string} is not listed', noLongerListed)
  })

  Scenario('the done tasks are shown on demand', ({ Given, When, Then }) => {
    Given('the side panel {string} is open', openPanel)
    When('I choose to show the done tasks', showDone)
    Then('{string} is listed, ticked', async (_ctx, title: string) => {
      expect(within(await panelItem(title)).getByRole('checkbox', box(title))).toBeChecked()
    })
  })

  Scenario('due dates and priorities are shown', ({ When, Then, And }) => {
    When('I open {string} in the sidebar', openPanel)
    Then(
      '{string} is shown overdue, due {string}, with the priority {string}',
      async (_ctx, title: string, due: string, priority: string) => {
        const item = within(await panelItem(title))
        expect(item.getByText('Overdue')).toBeVisible()
        expect(item.getByText(due)).toBeVisible()
        expect(item.getByText(priority)).toBeVisible()
      },
    )
    And('{string} is shown due {string}', async (_ctx, title: string, due: string) => {
      const item = within(await panelItem(title))
      expect(item.getByText(due)).toBeVisible()
      expect(item.queryByText('Overdue')).toBeNull()
    })
    And('{string} shows the priority {string}', async (_ctx, title: string, priority: string) => {
      expect(within(await panelItem(title)).getByText(priority)).toBeVisible()
    })
  })

  Scenario('ticking a task completes it', ({ Given, When, Then, And }) => {
    Given('the side panel {string} is open', openPanel)
    When('I tick {string}', tick)
    Then('the task {string} is marked done', (_ctx, id: string) => called(`complete ${id}`)())
    And('{string} is no longer listed', noLongerListed)
  })

  Scenario('unticking a done task reopens it', ({ Given, When, Then, And }) => {
    Given('the side panel {string} is open, showing the done tasks', async () => {
      await openPanel()
      await showDone()
    })
    When('I untick {string}', tick)
    Then('the task {string} is reopened', (_ctx, id: string) => called(`reopen ${id}`)())
    And('{string} is listed, not ticked', async (_ctx, title: string) => {
      const item = await panelItem(title)
      await waitFor(() => {
        expect(within(item).getByRole('checkbox', box(title))).not.toBeChecked()
      })
    })
  })

  Scenario('quick add with a due date and a priority', ({ Given, When, Then, And }) => {
    Given('the side panel {string} is open', openPanel)
    When(
      'I quickly add {string} due {string} with the priority {string}',
      async (_ctx, title: string, due: string, priority: string) => {
        const side = within(await panel())
        // jsdom does no layout: a click in the side panel lands on its
        // resize handle too, which takes the focus. The fields are focused
        // as a click would, then typed into.
        const type = async (field: HTMLElement, text: string) => {
          field.focus()
          await user.keyboard(text)
        }
        await type(side.getByRole('textbox', { name: 'New task' }), title)
        await type(side.getByLabelText('Due date'), due)
        await user.click(side.getByRole('radio', { name: priority }))
        await user.click(side.getByRole('button', { name: 'Add the task' }))
      },
    )
    Then(
      'the task {string} is added due {string} with the priority {string}',
      (_ctx, title: string, due: string, priority: string) => called(`add ${title} ${due} ${priority}`)(),
    )
    And('{string} is listed', listed)
  })

  Scenario('deleting a task', ({ Given, When, Then, And }) => {
    Given('the side panel {string} is open', openPanel)
    When('I delete {string}', async (_ctx, title: string) => {
      await user.click(within(await panelItem(title)).getByRole('button', { name: `Delete “${title}”` }))
    })
    Then('the task {string} is deleted', (_ctx, id: string) => called(`delete ${id}`)())
    And('{string} is no longer listed', noLongerListed)
  })

  Scenario('a refused action shows its translated message', ({ Given, When, Then, And }) => {
    Given('the side panel {string} is open', openPanel)
    And('the task {string} no longer exists in the task file', async (_ctx, id: string) => {
      await panelItem('Call the notary')
      backend.state.tasks = backend.state.tasks.filter((t) => t.id !== id)
    })
    When('I tick {string}', tick)
    Then('the side panel {string} shows the error {string}', async (_ctx, name: string, message: string) => {
      expect(await within(await panel(name)).findByRole('alert')).toHaveTextContent(message)
    })
  })

  Scenario('a list of the assistant shows the tasks in the thread', ({ Given, When, Then, And }) => {
    Given('a conversation where the assistant listed {string} and {string}', listedByAssistant)
    When('I open the conversation', openConversation)
    Then('the thread lists {string} and {string}', async (_ctx, a: string, b: string) => {
      expect(await threadItem(a)).toBeVisible()
      expect(await threadItem(b)).toBeVisible()
    })
    And('{string} is not listed in the thread', (_ctx, title: string) => {
      expect(within(thread()).queryByRole('listitem', { name: title })).toBeNull()
    })
  })

  Scenario('ticking a task in the thread completes it', ({ Given, When, Then, And }) => {
    Given('a conversation where the assistant listed {string} and {string}', listedByAssistant)
    And('the conversation is open', openConversation)
    When('I tick {string} in the thread', async (_ctx, title: string) => {
      await user.click(within(await threadItem(title)).getByRole('checkbox', box(title)))
    })
    Then('the task {string} is marked done', (_ctx, id: string) => called(`complete ${id}`)())
    And('{string} is ticked in the thread', tickedInThread)
  })

  Scenario('an action of the assistant refreshes every view', ({ Given, When, Then, And }) => {
    Given('a conversation where the assistant listed {string} and {string}', listedByAssistant)
    And('the conversation is open', openConversation)
    And('the side panel {string} is open', async () => {
      await openPanel()
      await panelItem('Call the notary')
      await threadItem('Call the notary')
    })
    When('the assistant completes {string}', (_ctx, id: string) => {
      const task = backend.state.tasks.find((t) => t.id === id)
      if (task !== undefined) {
        task.done = true
      }
      backend.changed()
    })
    Then('{string} is ticked in the thread', tickedInThread)
    And('{string} is no longer listed', noLongerListed)
  })

  Scenario('a deletion of the assistant is a compact line in the thread', ({ Given, When, Then }) => {
    Given('a conversation where the assistant deleted {string}', (_ctx, id: string) => {
      toolCall('tasks.delete', { id })
    })
    When('I open the conversation', openConversation)
    Then('the thread says {string}', async (_ctx, text: string) => {
      expect(await within(thread()).findByText(text)).toBeVisible()
    })
  })

  Scenario('a result without usable data keeps the text of the tool block', ({ Given, When, Then, And }) => {
    Given(
      'a conversation where the list of the assistant returned unreadable data and the text {string}',
      (_ctx, text: string) => {
        toolCall('tasks.list', { tasks: 'not a list' }, text)
      },
    )
    When('I open the conversation', openConversation)
    And('I expand the block {string}', async (_ctx, name: string) => {
      await user.click(await screen.findByRole('button', { name: `Details of ${name}` }))
    })
    Then('the result {string} is shown as text', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
      expect(within(thread()).queryByRole('list', { name: 'Tasks' })).toBeNull()
    })
  })
})
