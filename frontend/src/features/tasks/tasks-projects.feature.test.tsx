import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { TasksPanel } from './index'

// Kleia's side: the TasksService (List), the ProjectService (List) and the
// ProjectItemsService (MoveTask) bindings. A project "deleted" is an id no
// project has any more.
const backend = vi.hoisted(() => {
  const state = {
    projects: [] as { id: string; name: string }[],
    tasks: [] as { id: string; title: string; project: string }[],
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
    tasks: { List: () => Promise.resolve(state.tasks.map((t) => ({ ...t, done: false, priority: 'normal' }))) },
    projects: { List: () => Promise.resolve(state.projects.map(project)) },
    items: {
      MoveTask: (id: string, to: string) => {
        state.moves.push([id, to])
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/tasksservice', () => backend.tasks)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.projects)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectitemsservice', () => backend.items)

const feature = await loadFeature('./tasks-projects.feature')

function idOf(name: string): string {
  return backend.state.projects.find((p) => p.name === name)?.id ?? name
}

async function listed(): Promise<string> {
  const list = await screen.findByRole('list', { name: 'Tasks' })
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
    renderInLocale(<TasksPanel />, 'en')
    await screen.findByRole('combobox', { name: 'Project' })
  }

  Background(({ Given, And }) => {
    Given('the user has the projects {string} and {string}', (_ctx, a: string, b: string) => {
      backend.state.projects = [
        { id: 'p1', name: a },
        { id: 'p2', name: b },
      ]
    })
    And('the tasks are', (_ctx, rows: { id: string; title: string; project: string }[]) => {
      backend.state.tasks = rows.map((r) => ({
        id: r.id,
        title: r.title,
        project: r.project === '' ? '' : idOf(r.project),
      }))
    })
  })

  ScenarioOutline('the project filter keeps the tasks of the chosen project', ({ Given, When, Then }, variables) => {
    Given('the user opened the tasks panel', open)
    When('the user filters the tasks on {string}', async () => {
      await user.selectOptions(screen.getByRole('combobox', { name: 'Project' }), String(variables['choice']))
    })
    Then('the tasks listed are {string}', async () => {
      await waitFor(async () => {
        expect(await listed()).toBe(String(variables['tasks']))
      })
    })
  })

  Scenario('the user moves a task out of its project', ({ Given, When, Then }) => {
    Given('the user opened the tasks panel', open)
    When('the user moves the task {string} to {string}', async (_ctx, title: string, to: string) => {
      await user.selectOptions(await screen.findByRole('combobox', { name: `Move to a project: ${title}` }), to)
    })
    Then('Kleia was asked to move the task {string} to no project', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(backend.state.moves).toEqual([[id, '']])
      })
    })
  })
})
