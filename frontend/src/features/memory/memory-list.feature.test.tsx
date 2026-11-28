import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import type { ComponentType } from 'react'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'

// A memory as the MemoryService binding returns it: the JSON of
// wails.MemoryView.
interface MemoryView {
  id: string
  text: string
  createdAt: string
}

// Kleia's side: the MemoryService binding (List, Delete). Each step is a
// test and mock calls are cleared between tests: what the list asked is
// recorded here.
const backend = vi.hoisted(() => {
  const state = {
    memories: [] as MemoryView[],
    failures: new Map<string, string>(),
    listed: 0,
    deleted: [] as string[],
  }
  return {
    state,
    service: {
      List: () => {
        state.listed++
        return Promise.resolve(state.memories.map((m) => ({ ...m })))
      },
      Delete: (id: string) => {
        state.deleted.push(id)
        state.memories = state.memories.filter((m) => m.id !== id)
        const code = state.failures.get(id)
        if (code !== undefined) {
          return Promise.reject(new Error(code, { cause: { code, params: { id } } }))
        }
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/memoryservice', () => backend.service)

// The memory feature is delivered by E9-4: until its index exists, loading
// it fails inside the step that opens the list, not when this file loads.
interface MemoryFeature {
  MemoryList: ComponentType
}
async function memoryFeature(): Promise<MemoryFeature> {
  const index = './index'
  try {
    return (await import(/* @vite-ignore */ index)) as MemoryFeature
  } catch (cause) {
    throw new Error('features/memory/index.ts with export MemoryList: not delivered (E9-4)', { cause })
  }
}

const feature = await loadFeature('./memory-list.feature')

function cell(row: Record<string, string>, column: string): string {
  const value = row[column]
  if (value === undefined) {
    throw new Error(`the table has no column ${column}`)
  }
  return value
}

function holds(_ctx: unknown, rows: Record<string, string>[]) {
  backend.state.memories = rows.map((r) => ({
    id: cell(r, 'id'),
    text: cell(r, 'text'),
    createdAt: cell(r, 'saved at'),
  }))
}

async function open() {
  const { MemoryList } = await memoryFeature()
  renderInLocale(<MemoryList />, 'en')
}

/** The row of the list showing this memory. */
async function row(text: string): Promise<HTMLElement> {
  await screen.findByText(text)
  const found = screen
    .getAllByRole('listitem', { hidden: true })
    .find((item) => within(item).queryByText(text) !== null)
  if (found === undefined) {
    throw new Error(`no row of the list shows ${text}`)
  }
  return found
}

function confirmation(): HTMLElement {
  return screen.queryByRole('alertdialog') ?? screen.getByRole('dialog')
}

describeFeature(feature, ({ BeforeEachScenario, Scenario }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    backend.state.memories = []
    backend.state.failures.clear()
    backend.state.listed = 0
    backend.state.deleted = []
    user = userEvent.setup()
  })

  const askToDelete = async (_ctx: unknown, text: string) => {
    await open()
    await user.click(within(await row(text)).getByRole('button', { name: /^Delete/ }))
  }
  const confirm = async (_ctx: unknown, name: string) => {
    await user.click(within(confirmation()).getByRole('button', { name }))
  }
  // The list is still there, without this memory.
  const gone = async (_ctx: unknown, text: string) => {
    await waitFor(() => {
      expect(screen.getAllByRole('listitem', { hidden: true }).length).toBeGreaterThan(0)
      expect(screen.queryByText(text)).toBeNull()
    })
  }

  Scenario('the list shows the text and the saved date of each memory', ({ Given, When, Then }) => {
    Given('Kleia holds the memories', holds)
    When('the user opens the memory list', open)
    Then('the list shows', async (_ctx, rows: Record<string, string>[]) => {
      for (const r of rows) {
        const shown = within(await row(cell(r, 'text')))
        expect(shown.getByText(cell(r, 'saved on'), { exact: false })).toBeVisible()
      }
      expect(screen.getAllByRole('listitem', { hidden: true })).toHaveLength(rows.length)
    })
  })

  Scenario('deleting a memory asks for confirmation first', ({ Given, When, Then, And }) => {
    Given('Kleia holds the memories', holds)
    And('the user opened the memory list', open)
    When('the user clicks {string} on the memory {string}', async (_ctx, name: string, text: string) => {
      await user.click(within(await row(text)).getByRole('button', { name: new RegExp(`^${name}`) }))
    })
    Then('a confirmation {string} shows {string}', (_ctx, title: string, text: string) => {
      const dialog = within(confirmation())
      expect(dialog.getByText(title)).toBeVisible()
      expect(dialog.getByText(text, { exact: false })).toBeVisible()
    })
    And('no memory is deleted yet', () => {
      expect(backend.state.deleted).toEqual([])
      expect(screen.getAllByRole('listitem', { hidden: true })).toHaveLength(backend.state.memories.length)
    })
  })

  Scenario('confirming the deletion removes the memory from the list', ({ Given, When, Then, And }) => {
    Given('Kleia holds the memories', holds)
    And('the user asked to delete the memory {string}', askToDelete)
    When('the user confirms with {string}', confirm)
    Then('Kleia was asked to delete the memory {string} only', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(backend.state.deleted).toEqual([id])
      })
    })
    And('the list no longer shows {string}', gone)
    And('the list still shows {string}', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
    })
  })

  Scenario('without any memory, the list says so', ({ Given, When, Then }) => {
    Given('Kleia holds no memory', () => {
      backend.state.memories = []
    })
    When('the user opens the memory list', open)
    Then('the list shows {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
      expect(screen.queryByRole('listitem')).toBeNull()
    })
  })

  Scenario('a memory that no longer exists is reported, then the list reloads', ({ Given, When, Then, And }) => {
    Given('Kleia holds the memories', holds)
    And(
      'the memory {string} was deleted elsewhere, so deleting it fails with the code {string}',
      (_ctx, id: string, code: string) => {
        backend.state.failures.set(id, code)
      },
    )
    And('the user asked to delete the memory {string}', askToDelete)
    When('the user confirms with {string}', confirm)
    Then('the error {string} is shown', async (_ctx, message: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(message)
    })
    And('the list was reloaded from Kleia', async () => {
      await waitFor(() => {
        expect(backend.state.listed).toBeGreaterThanOrEqual(2)
      })
    })
    And('the list no longer shows {string}', gone)
  })
})
