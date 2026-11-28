import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, screen, waitFor } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { MemoryList } from './index'

// Kleia's side: the MemoryService (List), the ProjectService (List) and
// the ProjectItemsService (MoveMemory) bindings, and the events.
const backend = vi.hoisted(() => {
  const state = {
    projects: [] as { id: string; name: string }[],
    memories: [] as { id: string; text: string; project: string }[],
    moves: [] as [string, string][],
    listeners: new Map<string, Set<() => void>>(),
    // lists counts the project lists the panel read, served.
    lists: 0,
    // listFails: the projects cannot be read.
    listFails: false,
  }
  const project = (p: { id: string; name: string }) => ({
    ...p,
    archived: false,
    scope: '',
    folders: [],
    instructions: '',
    provider: '',
    model: '',
    createdAt: '2026-11-27T09:00:00Z',
    updatedAt: '2026-11-27T09:00:00Z',
  })
  const emit = (name: string) => {
    for (const listener of state.listeners.get(name) ?? []) listener()
  }
  return {
    state,
    emit,
    events: {
      On: (name: string, listener: () => void) => {
        const set = state.listeners.get(name) ?? new Set()
        set.add(listener)
        state.listeners.set(name, set)
        return () => set.delete(listener)
      },
    },
    memory: { List: () => Promise.resolve(state.memories.map((m) => ({ ...m, createdAt: '2026-11-27T09:00:00Z' }))) },
    projects: {
      List: async () => {
        if (state.listFails) {
          throw new Error('internal', { cause: { code: 'internal' } })
        }
        const list = state.projects.map(project)
        await Promise.resolve()
        state.lists++
        return list
      },
    },
    items: {
      MoveMemory: (id: string, to: string) => {
        state.moves.push([id, to])
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/memoryservice', () => backend.memory)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.projects)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectitemsservice', () => backend.items)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@wailsio/runtime')>()),
  Events: backend.events,
}))

const feature = await loadFeature('./memory-projects.feature')

function idOf(name: string): string {
  return backend.state.projects.find((p) => p.name === name)?.id ?? name
}

describeFeature(feature, ({ Background, BeforeEachScenario, Scenario }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    backend.state.moves = []
    backend.state.listeners.clear()
    backend.state.listFails = false
    user = userEvent.setup()
  })

  const open = async () => {
    renderInLocale(<MemoryList />, 'en')
    await screen.findByRole('combobox', { name: 'Project' })
  }

  Background(({ Given, And }) => {
    Given('the user has the projects {string} and {string}', (_ctx, a: string, b: string) => {
      backend.state.projects = [
        { id: 'p1', name: a },
        { id: 'p2', name: b },
      ]
    })
    And('the memories are', (_ctx, rows: { id: string; text: string; project: string }[]) => {
      backend.state.memories = rows.map((r) => ({
        id: r.id,
        text: r.text,
        project: r.project === '' ? '' : idOf(r.project),
      }))
    })
  })

  Scenario('the project filter keeps the memories of the chosen project', ({ Given, When, Then }) => {
    Given('the user opened the memory list', open)
    When('the user filters the memories on {string}', async (_ctx, choice: string) => {
      await user.selectOptions(screen.getByRole('combobox', { name: 'Project' }), choice)
    })
    Then('the memories listed are {string}', async (_ctx, texts: string) => {
      await waitFor(() => {
        expect(
          screen
            .getAllByRole('listitem')
            .map((li) => li.getAttribute('aria-label'))
            .join(', '),
        ).toBe(texts)
      })
    })
  })

  Scenario('the user moves a memory to a project', ({ Given, When, Then }) => {
    Given('the user opened the memory list', open)
    When('the user moves the memory {string} to {string}', async (_ctx, text: string, to: string) => {
      await user.selectOptions(await screen.findByRole('combobox', { name: `Move to a project: ${text}` }), to)
    })
    Then(
      'Kleia was asked to move the memory {string} to the project {string}',
      async (_ctx, id: string, to: string) => {
        await waitFor(() => {
          expect(backend.state.moves).toEqual([[id, idOf(to)]])
        })
      },
    )
  })
  const filterOn = async (_ctx: unknown, choice: string) => {
    await user.selectOptions(screen.getByRole('combobox', { name: 'Project' }), choice)
  }
  const listed = async (_ctx: unknown, texts: string) => {
    await waitFor(() => {
      expect(
        screen
          .getAllByRole('listitem')
          .map((li) => li.getAttribute('aria-label'))
          .join(', '),
      ).toBe(texts)
    })
  }
  const filterShows = async (_ctx: unknown, label: string) => {
    await waitFor(() => {
      const select = screen.getByRole<HTMLSelectElement>('combobox', { name: 'Project' })
      expect(select.selectedOptions[0]?.textContent).toBe(label)
    })
  }

  /** Signals a change of the projects and waits for the panel to read them again. */
  const projectsChanged = async () => {
    const before = backend.state.lists
    act(() => {
      backend.emit('projects:changed')
    })
    await waitFor(() => {
      expect(backend.state.lists).toBeGreaterThan(before)
    })
    await act(() => Promise.resolve())
  }

  Scenario('a filter on a project the user deletes falls back to every memory', ({ Given, And, When, Then }) => {
    Given('the user opened the memory list', open)
    And('the user filters the memories on {string}', filterOn)
    When('the project {string} is deleted', async (_ctx, name: string) => {
      backend.state.projects = backend.state.projects.filter((p) => p.name !== name)
      await projectsChanged()
    })
    Then('the project filter shows {string}', filterShows)
    And('the memories listed are {string}', listed)
  })

  Scenario('the project filter stays while it filters, even with no project left', ({ Given, And, When, Then }) => {
    Given('the user opened the memory list', open)
    And('the user filters the memories on {string}', filterOn)
    When('every project is deleted', async () => {
      backend.state.projects = []
      await projectsChanged()
    })
    Then('the project filter shows {string}', filterShows)
  })
  Scenario('projects that cannot be read are told, and the memories stay listed', ({ Given, When, Then, And }) => {
    Given('the projects cannot be read', () => {
      backend.state.listFails = true
    })
    When('the user opens the memory list', () => {
      renderInLocale(<MemoryList />, 'en')
    })
    Then('the message {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
    And('the memories listed are {string}', listed)
  })
})
