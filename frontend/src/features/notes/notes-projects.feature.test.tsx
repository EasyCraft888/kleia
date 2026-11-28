import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { NotesPanel } from './index'

// Kleia's side: the NotesService (List), the ProjectService (List) and the
// ProjectItemsService (MoveNote) bindings. A project "deleted" is an id no
// project has any more.
const backend = vi.hoisted(() => {
  const state = {
    projects: [] as { id: string; name: string }[],
    notes: [] as { id: string; title: string; project: string }[],
    moves: [] as [string, string][],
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
  return {
    state,
    notes: {
      List: () =>
        Promise.resolve(
          state.notes.map((n) => ({ ...n, created: '2026-11-27T09:00:00Z', updated: '2026-11-27T09:00:00Z' })),
        ),
      Search: () => Promise.resolve([]),
    },
    projects: { List: () => Promise.resolve(state.projects.map(project)) },
    items: {
      MoveNote: (id: string, to: string) => {
        state.moves.push([id, to])
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/notesservice', () => backend.notes)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.projects)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectitemsservice', () => backend.items)

const feature = await loadFeature('./notes-projects.feature')

function idOf(name: string): string {
  return backend.state.projects.find((p) => p.name === name)?.id ?? name
}

async function listed(): Promise<string> {
  const list = await screen.findByRole('list', { name: 'Notes' })
  return within(list)
    .getAllByRole('listitem')
    .map((li) => li.getAttribute('aria-label'))
    .join(', ')
}

describeFeature(feature, ({ Background, BeforeEachScenario, Scenario, ScenarioOutline }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    backend.state.moves = []
    user = userEvent.setup()
  })

  const open = async () => {
    renderInLocale(<NotesPanel />, 'en')
    await screen.findByRole('combobox', { name: 'Project' })
  }
  const shows = async (_ctx: unknown, notes: string) => {
    await waitFor(async () => {
      expect(await listed()).toBe(notes)
    })
  }

  Background(({ Given, And }) => {
    Given('the user has the projects {string} and {string}', (_ctx, a: string, b: string) => {
      backend.state.projects = [
        { id: 'p1', name: a },
        { id: 'p2', name: b },
      ]
    })
    And('the notes are', (_ctx, rows: { id: string; title: string; project: string }[]) => {
      backend.state.notes = rows.map((r) => ({
        id: r.id,
        title: r.title,
        project: r.project === '' ? '' : idOf(r.project),
      }))
    })
  })

  Scenario('the panel lists every note, whatever its project', ({ When, Then }) => {
    When('the user opens the notes panel', open)
    Then('the notes listed are {string}', shows)
  })

  ScenarioOutline('the project filter keeps the notes of the chosen project', ({ Given, When, Then }, variables) => {
    Given('the user opened the notes panel', open)
    When('the user filters the notes on {string}', async () => {
      await user.selectOptions(screen.getByRole('combobox', { name: 'Project' }), String(variables['choice']))
    })
    Then('the notes listed are {string}', async () => {
      await shows(undefined, String(variables['notes']))
    })
  })

  Scenario('the user moves a note to a project', ({ Given, When, Then }) => {
    Given('the user opened the notes panel', open)
    When('the user moves the note {string} to {string}', async (_ctx, title: string, to: string) => {
      await user.selectOptions(await screen.findByRole('combobox', { name: `Move to a project: ${title}` }), to)
    })
    Then('Kleia was asked to move the note {string} to the project {string}', async (_ctx, id: string, to: string) => {
      await waitFor(() => {
        expect(backend.state.moves).toEqual([[id, idOf(to)]])
      })
    })
  })
})
