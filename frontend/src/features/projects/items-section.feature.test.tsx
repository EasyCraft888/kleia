import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, screen, within } from '@testing-library/react'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ProjectPage, SECTIONS } from './index'

// Kleia's side: the ProjectService (Get) and the ProjectItemsService
// (Items) bindings, and the events.
const backend = vi.hoisted(() => {
  const state = {
    items: { notes: [] as unknown[], tasks: [] as unknown[], memories: [] as unknown[] },
    asked: [] as string[],
    // pending: Items does not answer.
    pending: false,
    listeners: new Map<string, Set<() => void>>(),
  }
  return {
    state,
    emit: (name: string) => {
      for (const listener of state.listeners.get(name) ?? []) listener()
    },
    events: {
      On: (name: string, listener: () => void) => {
        const set = state.listeners.get(name) ?? new Set()
        set.add(listener)
        state.listeners.set(name, set)
        return () => set.delete(listener)
      },
    },
    projects: {
      Get: (id: string) =>
        Promise.resolve({
          id,
          name: 'Renovation',
          archived: false,
          scope: '',
          folders: [],
          instructions: '',
          provider: '',
          model: '',
          createdAt: '2026-11-27T09:00:00Z',
          updatedAt: '2026-11-27T09:00:00Z',
        }),
    },
    items: {
      Items: (id: string) => {
        state.asked.push(id)
        return state.pending ? new Promise<never>(() => undefined) : Promise.resolve(state.items)
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.projects)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectitemsservice', () => backend.items)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@wailsio/runtime')>()),
  Events: backend.events,
}))

const feature = await loadFeature('./items-section.feature')

describeFeature(feature, ({ BeforeEachScenario, Scenario }) => {
  BeforeEachScenario(() => {
    backend.state.pending = false
    backend.state.listeners.clear()
  })
  const open = () => {
    renderInLocale(<ProjectPage projectId="p1" sections={SECTIONS.filter((s) => s.id === 'items')} />, 'en')
  }
  const shows = async (_ctx: unknown, rows: { section: string; item: string }[]) => {
    for (const { section, item } of rows) {
      const region = await screen.findByRole('region', { name: section })
      expect(await within(region).findByText(item)).toBeVisible()
    }
  }

  Scenario("the section lists the project's notes, tasks and memories", ({ Given, When, Then }) => {
    Given('the project {string} holds', (_ctx, _name: string, rows: { kind: string; text: string }[]) => {
      const of = (kind: string) => rows.filter((r) => r.kind === kind)
      backend.state.items = {
        notes: of('note').map((r, i) => ({
          id: `n${String(i)}`,
          title: r.text,
          created: '2026-11-27T09:00:00Z',
          updated: '2026-11-27T09:00:00Z',
          project: 'p1',
        })),
        tasks: of('task').map((r, i) => ({
          id: `t${String(i)}`,
          title: r.text,
          done: false,
          priority: 'normal',
          project: 'p1',
        })),
        memories: of('memory').map((r, i) => ({
          id: String(i),
          text: r.text,
          createdAt: '2026-11-27T09:00:00Z',
          project: 'p1',
        })),
      }
    })
    When('the user opens the page of the project {string}', open)
    Then('the sections show', shows)
  })

  Scenario('a project without items says so', ({ Given, When, Then }) => {
    Given('the project {string} holds nothing', () => {
      backend.state.items = { notes: [], tasks: [], memories: [] }
    })
    When('the user opens the page of the project {string}', open)
    Then('the Items section says {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
      expect(backend.state.asked).toContain('p1')
    })
  })
  Scenario('while the items load, the section says so', ({ Given, When, Then }) => {
    Given('the items of the project {string} are still loading', () => {
      backend.state.pending = true
    })
    When('the user opens the page of the project {string}', open)
    Then('the Items section says {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
  })

  Scenario('the section shows a memory attached to the project meanwhile', ({ Given, And, When, Then }) => {
    Given('the project {string} holds nothing', () => {
      backend.state.items = { notes: [], tasks: [], memories: [] }
    })
    And('the user opened the page of the project {string}', async () => {
      open()
      await screen.findByText('No note, task or memory is attached to this project yet.')
    })
    When('the memory {string} is attached to the project {string}', (_ctx, text: string) => {
      backend.state.items = {
        notes: [],
        tasks: [],
        memories: [{ id: '1', text, createdAt: '2026-11-27T09:00:00Z', project: 'p1' }],
      }
      act(() => {
        backend.emit('memories:changed')
      })
    })
    Then('the sections show', shows)
  })
})
