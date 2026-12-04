import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { toast } from 'sonner'
import { expect, vi } from 'vitest'
import { ConversationList } from '@/features/conversations'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { App } from './App'

// In-memory backend behind the generated bindings.
const backend = vi.hoisted(() => {
  interface Row {
    id: string
    title: string
    pinned: boolean
    tainted: boolean
    updatedAt: string
  }
  const listeners = new Set<() => void>()
  let rows: Row[] = []
  let next = 0
  // The next call of this method fails with this error code (F1-10), as a
  // Wails binding does: a RuntimeError whose cause is the payload.
  let failing: { method: string; code: string } | undefined
  const fails = (method: string) => {
    if (failing?.method !== method) {
      return undefined
    }
    const { code } = failing
    failing = undefined
    return Promise.reject(new Error(code, { cause: { code, params: {} } }))
  }
  const changed = () => {
    listeners.forEach((l) => {
      l()
    })
  }
  const sorted = () =>
    [...rows].sort((a, b) => Number(b.pinned) - Number(a.pinned) || b.updatedAt.localeCompare(a.updatedAt))
  return {
    listeners,
    reset() {
      rows = []
      next = 0
      failing = undefined
      listeners.clear()
    },
    failNext(method: string, code: string) {
      failing = { method, code }
    },
    add(title: string, tainted = false) {
      next++
      rows.push({
        id: `c${String(next)}`,
        title,
        pinned: false,
        tainted,
        updatedAt: new Date(2026, 10, 21, 9, next).toISOString(),
      })
    },
    service: {
      List: () => Promise.resolve(sorted()),
      Search: (q: string) => Promise.resolve(sorted().filter((r) => r.title.toLowerCase().includes(q.toLowerCase()))),
      Create: () => {
        const failure = fails('Create')
        if (failure !== undefined) {
          return failure
        }
        next++
        const row = {
          id: `c${String(next)}`,
          title: '',
          pinned: false,
          tainted: false,
          updatedAt: new Date().toISOString(),
        }
        rows.push(row)
        changed()
        return Promise.resolve(row)
      },
      SetPinned: (id: string, pinned: boolean) => {
        const failure = fails('SetPinned')
        if (failure !== undefined) {
          return failure
        }
        rows = rows.map((r) => (r.id === id ? { ...r, pinned } : r))
        changed()
        return Promise.resolve()
      },
      Rename: (id: string, title: string) => {
        const failure = fails('Rename')
        if (failure !== undefined) {
          return failure
        }
        rows = rows.map((r) => (r.id === id ? { ...r, title } : r))
        changed()
        return Promise.resolve()
      },
      Delete: (id: string) => {
        const failure = fails('Delete')
        if (failure !== undefined) {
          return failure
        }
        rows = rows.filter((r) => r.id !== id)
        changed()
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice', () => backend.service)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: () => void) => {
      if (name !== 'conversations:changed') {
        return () => undefined
      }
      backend.listeners.add(listener)
      return () => backend.listeners.delete(listener)
    },
  },
}))

const feature = await loadFeature('./conversations.feature')

const list = () => screen.getByRole('group', { name: 'Conversations' })
const section = (name: string) => within(list()).getByRole('region', { name })
const row = (title: string) => within(list()).getByRole('button', { name: new RegExp(`^${title}`) })

// Radix menus open from the keyboard (pointer events are partial in jsdom).
async function openActions(title: string) {
  const trigger = await waitFor(() => screen.getByRole('button', { name: `Actions for “${title}”` }))
  trigger.focus()
  await userEvent.keyboard('{Enter}')
}

async function startApp() {
  render(<App />)
  await waitFor(() => {
    expect(list()).toBeInTheDocument()
  })
}

async function listedUnder(title: string, name: string) {
  await waitFor(() => {
    expect(within(section(name)).getByRole('button', { name: new RegExp(`^${title}`) })).toBeVisible()
  })
}

async function isActive(title: string) {
  await waitFor(() => {
    expect(row(title)).toHaveAttribute('aria-current', 'page')
  })
}

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    // sonner keeps its toasts in a module-global store.
    toast.dismiss()
    backend.reset()
    user = userEvent.setup()
  })

  Scenario('create a conversation', ({ Given, When, Then, And }) => {
    Given('there is no conversation', startApp)
    When('I start a new conversation', async () => {
      await user.click(screen.getByRole('button', { name: 'New conversation' }))
    })
    Then('{string} is listed under {string}', (_ctx, title: string, name: string) => listedUnder(title, name))
    And('{string} is the active conversation', (_ctx, title: string) => isActive(title))
  })

  Scenario('open a conversation', ({ Given, When, Then, And }) => {
    Given('the conversations {string} and {string}', async (_ctx, a: string, b: string) => {
      backend.add(a)
      backend.add(b)
      await startApp()
    })
    When('I open {string}', async (_ctx, title: string) => {
      await user.click(await waitFor(() => row(title)))
    })
    Then('{string} is the active conversation', (_ctx, title: string) => isActive(title))
    And('the conversation header shows {string}', (_ctx, title: string) => {
      expect(within(screen.getByRole('main')).getByRole('heading', { level: 1 })).toHaveTextContent(title)
    })
  })

  Scenario('pin a conversation', ({ Given, When, Then, And }) => {
    Given('the conversations {string} and {string}', async (_ctx, a: string, b: string) => {
      backend.add(a)
      backend.add(b)
      await startApp()
    })
    When('I pin {string}', async (_ctx, title: string) => {
      await openActions(title)
      await user.click(await screen.findByRole('menuitem', { name: 'Pin' }))
    })
    Then('{string} is listed under {string}', (_ctx, title: string, name: string) => listedUnder(title, name))
    And('{string} is listed under {string}', (_ctx, title: string, name: string) => listedUnder(title, name))
  })

  Scenario('rename a conversation', ({ Given, When, Then }) => {
    Given('the conversations {string} and {string}', async (_ctx, a: string, b: string) => {
      backend.add(a)
      backend.add(b)
      await startApp()
    })
    When('I rename {string} to {string}', async (_ctx, title: string, renamed: string) => {
      await openActions(title)
      await user.click(await screen.findByRole('menuitem', { name: 'Rename' }))
      const input = await screen.findByRole('textbox', { name: 'Conversation title' })
      await user.clear(input)
      // No click: jsdom has no layout, the resize handle would catch it.
      await user.type(input, `${renamed}{Enter}`, { skipClick: true })
    })
    Then('{string} is listed under {string}', (_ctx, title: string, name: string) => listedUnder(title, name))
  })

  const twoConversations = async (_ctx: unknown, a: string, b: string) => {
    backend.add(a)
    backend.add(b)
    await startApp()
  }
  const askToDelete = async (title: string) => {
    await openActions(title)
    await user.click(await screen.findByRole('menuitem', { name: 'Delete' }))
    return screen.findByRole('alertdialog', { name: `Delete “${title}”?` })
  }
  const notListed = async (title: string) => {
    await waitFor(() => {
      expect(within(list()).queryByRole('button', { name: new RegExp(`^${title}`) })).not.toBeInTheDocument()
    })
  }

  Scenario('delete a conversation after confirming', ({ Given, When, Then, And }) => {
    Given('the conversations {string} and {string}', twoConversations)
    When('I delete {string} and confirm', async (_ctx, title: string) => {
      const dialog = await askToDelete(title)
      await user.click(within(dialog).getByRole('button', { name: 'Delete' }))
    })
    Then('{string} is no longer listed', (_ctx, title: string) => notListed(title))
    And('{string} is listed under {string}', (_ctx, title: string, name: string) => listedUnder(title, name))
  })

  Scenario('cancelling the deletion keeps the conversation', ({ Given, When, Then }) => {
    Given('the conversations {string} and {string}', twoConversations)
    When('I delete {string} and cancel', async (_ctx, title: string) => {
      const dialog = await askToDelete(title)
      await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
      await waitFor(() => {
        expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
      })
    })
    Then('{string} is listed under {string}', (_ctx, title: string, name: string) => listedUnder(title, name))
  })

  Scenario('deleting the active conversation goes back to an empty chat', ({ Given, And, When, Then }) => {
    Given('the conversations {string} and {string}', twoConversations)
    And('I opened {string}', async (_ctx, title: string) => {
      await user.click(await waitFor(() => row(title)))
      await isActive(title)
    })
    When('I delete {string} and confirm', async (_ctx, title: string) => {
      const dialog = await askToDelete(title)
      await user.click(within(dialog).getByRole('button', { name: 'Delete' }))
    })
    Then('{string} is no longer listed', (_ctx, title: string) => notListed(title))
    And('the conversation header shows {string}', async (_ctx, title: string) => {
      await waitFor(() => {
        expect(within(screen.getByRole('main')).getByRole('heading', { level: 1 })).toHaveTextContent(title)
      })
    })
  })

  Scenario('search a conversation with ⌘K', ({ Given, When, And, Then }) => {
    Given('the conversations {string} and {string}', async (_ctx, a: string, b: string) => {
      backend.add(a)
      backend.add(b)
      await startApp()
    })
    When('I press ⌘K and search {string}', async (_ctx, query: string) => {
      await user.keyboard('{Meta>}k{/Meta}')
      await user.type(await screen.findByPlaceholderText('Search conversations…'), query)
    })
    And('I choose {string} in the results', async (_ctx, title: string) => {
      await user.click(await screen.findByRole('option', { name: title }))
    })
    Then('{string} is the active conversation', (_ctx, title: string) => isActive(title))
  })

  Scenario('a tainted conversation is flagged', ({ Given, Then }) => {
    Given('the tainted conversation {string}', async (_ctx, title: string) => {
      backend.add(title, true)
      await startApp()
    })
    Then('{string} carries the {string} icon', async (_ctx, title: string, label: string) => {
      await waitFor(() => {
        expect(within(row(title)).getByRole('img', { name: label })).toBeVisible()
      })
    })
  })

  ScenarioOutline('dates are relative and localized', ({ Given, When, Then }, variables) => {
    const now = new Date(2026, 10, 21, 15, 0) // Saturday
    const dates: Record<string, Date> = {
      'today at 09:20': new Date(2026, 10, 21, 9, 20),
      yesterday: new Date(2026, 10, 20, 18, 0),
      'last Monday': new Date(2026, 10, 16, 8, 0),
    }
    let updatedAt = now
    Given('a conversation updated <when>', () => {
      updatedAt = dates[String(variables['when'])] ?? now
    })
    When('the list is shown in "<locale>"', () => {
      const locale = String(variables['locale'])
      if (!isLocale(locale)) {
        throw new Error(locale)
      }
      renderInLocale(
        <ConversationList
          conversations={[{ id: 'a', title: 'Budget', pinned: false, tainted: false, updatedAt }]}
          activeId={undefined}
          now={now}
          onOpen={vi.fn()}
          onPin={vi.fn()}
          onRename={vi.fn()}
          onExport={vi.fn()}
          onDelete={vi.fn()}
        />,
        locale,
      )
    })
    Then('its date reads "<label>"', () => {
      expect(screen.getByRole('button', { name: /^Budget/ })).toHaveTextContent(String(variables['label']))
    })
  })
  ScenarioOutline('a conversation action that fails says why', ({ Given, And, When, Then }, variables) => {
    // The binding behind each action of the list.
    const methods: Record<string, string> = {
      creating: 'Create',
      pinning: 'SetPinned',
      renaming: 'Rename',
      deleting: 'Delete',
    }
    Given('the conversations {string} and {string}', twoConversations)
    And('<operation> a conversation fails with the error code "<code>"', () => {
      const operation = String(variables['operation'])
      const method = methods[operation]
      if (method === undefined) {
        throw new Error(`unknown operation ${operation}`)
      }
      backend.failNext(method, String(variables['code']))
    })
    When('I <action>', async () => {
      const action = String(variables['action'])
      const title = /"([^"]+)"/.exec(action)?.[1] ?? ''
      if (action === 'start a new conversation') {
        await user.click(screen.getByRole('button', { name: 'New conversation' }))
      } else if (action.startsWith('pin ')) {
        await openActions(title)
        await user.click(await screen.findByRole('menuitem', { name: 'Pin' }))
      } else if (action.startsWith('rename ')) {
        const renamed = /to "([^"]+)"$/.exec(action)?.[1] ?? ''
        await openActions(title)
        await user.click(await screen.findByRole('menuitem', { name: 'Rename' }))
        const input = await screen.findByRole('textbox', { name: 'Conversation title' })
        await user.clear(input)
        await user.type(input, `${renamed}{Enter}`, { skipClick: true })
      } else if (action.startsWith('delete ')) {
        const dialog = await askToDelete(title)
        await user.click(within(dialog).getByRole('button', { name: 'Delete' }))
      } else {
        throw new Error(`unknown action ${action}`)
      }
    })
    Then('the notice "<notice>" is shown', async () => {
      expect(await screen.findByText(String(variables['notice']))).toBeVisible()
    })
  })
})
