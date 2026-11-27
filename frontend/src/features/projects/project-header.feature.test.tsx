import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ProjectHeader } from './index'

// Kleia's side: the ProjectService binding (wails.ProjectService) and the
// projects:changed event. Each step is a test: what the header asked for is
// recorded here.
const backend = vi.hoisted(() => {
  const state = {
    name: 'Acme',
    archived: false,
    conversations: 0,
    calls: [] as unknown[][],
    listeners: new Set<() => void>(),
  }
  const changed = () => {
    state.listeners.forEach((listener) => {
      listener()
    })
  }
  const row = () => ({
    id: 'p1',
    name: state.name,
    archived: state.archived,
    scope: '',
    folders: null,
    instructions: '',
    provider: '',
    model: '',
    createdAt: '2026-11-27T09:00:00Z',
    updatedAt: '2026-11-27T09:00:00Z',
  })
  return {
    state,
    service: {
      Get: () => Promise.resolve(row()),
      List: () => Promise.resolve([row()]),
      Conversations: () =>
        Promise.resolve(
          Array.from({ length: state.conversations }, (_, i) => ({
            id: `c${String(i + 1)}`,
            title: `Talk ${String(i + 1)}`,
            pinned: false,
            tainted: false,
            project: 'p1',
            updatedAt: '2026-11-27T10:00:00Z',
          })),
        ),
      Rename: (id: string, name: string) => {
        state.calls.push(['Rename', id, name])
        state.name = name
        changed()
        return Promise.resolve()
      },
      SetArchived: (id: string, archived: boolean) => {
        state.calls.push(['SetArchived', id, archived])
        state.archived = archived
        changed()
        return Promise.resolve()
      },
      Delete: (id: string, mode: string) => {
        state.calls.push(['Delete', id, mode])
        if (mode === '' && state.conversations > 0) {
          return Promise.reject(new Error('project.not_empty', { cause: { code: 'project.not_empty' } }))
        }
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@wailsio/runtime')>()),
  Events: {
    On: (name: string, listener: () => void) => {
      if (name !== 'projects:changed') {
        return () => undefined
      }
      backend.state.listeners.add(listener)
      return () => backend.state.listeners.delete(listener)
    },
  },
}))

const feature = await loadFeature('./project-header.feature')

describeFeature(feature, ({ BeforeEachScenario, Scenario }) => {
  let user: UserEvent
  let left = false
  let asked = ''

  BeforeEachScenario(() => {
    backend.state.name = 'Acme'
    backend.state.archived = false
    backend.state.conversations = 0
    backend.state.calls = []
    backend.state.listeners.clear()
    left = false
    asked = ''
    user = userEvent.setup()
  })

  const given = async (conversations: number) => {
    backend.state.conversations = conversations
    renderInLocale(
      <ProjectHeader
        projectId="p1"
        onDeleted={() => {
          left = true
        }}
      />,
      'en',
    )
    await screen.findByRole('heading', { name: 'Acme' })
  }
  // Radix menus open from the keyboard (pointer events are partial in jsdom).
  const choose = async (item: string) => {
    const trigger = screen.getByRole('button', { name: 'Actions for the project “Acme”' })
    trigger.focus()
    await user.keyboard('{Enter}')
    await user.click(await screen.findByRole('menuitem', { name: item }))
  }
  const deleteAndChoose = async (choice: string) => {
    await choose('Delete')
    const dialog = await screen.findByRole('alertdialog')
    await within(dialog).findByRole('button', { name: choice })
    asked = dialog.textContent
    await user.click(within(dialog).getByRole('button', { name: choice }))
  }
  const deletedWith = async (mode: string) => {
    await waitFor(() => {
      expect(backend.state.calls.filter((call) => call[0] === 'Delete')).toEqual([['Delete', 'p1', mode]])
    })
    expect(left).toBe(true)
  }
  const modes: Record<string, string> = { 'moved out': 'move_out', deleted: 'delete_conversations' }

  Scenario('rename the project', ({ Given, When, Then }) => {
    Given('the project "Acme" with no conversation', () => given(0))
    When('I rename the project to {string}', async (_ctx, name: string) => {
      await choose('Rename')
      const field = await screen.findByRole('textbox', { name: 'Project name' })
      await user.clear(field)
      await user.type(field, `${name}{Enter}`)
    })
    Then('the header shows {string}', async (_ctx, name: string) => {
      expect(await screen.findByRole('heading', { name })).toBeVisible()
      expect(backend.state.calls).toEqual([['Rename', 'p1', name]])
    })
  })

  Scenario('archive the project', ({ Given, When, Then, And }) => {
    Given('the project "Acme" with no conversation', () => given(0))
    When('I archive the project', () => choose('Archive'))
    Then('the header says the project is archived', async () => {
      expect(await screen.findByText('Archived')).toBeVisible()
      expect(backend.state.calls).toEqual([['SetArchived', 'p1', true]])
    })
    And('the project can be unarchived', async () => {
      await choose('Unarchive')
      await waitFor(() => {
        expect(backend.state.calls.at(-1)).toEqual(['SetArchived', 'p1', false])
      })
    })
  })

  Scenario('delete an empty project after confirming', ({ Given, When, Then, And }) => {
    Given('the project "Acme" with no conversation', () => given(0))
    When('I delete the project and confirm', () => deleteAndChoose('Delete the project'))
    Then('the project is deleted with no question about conversations', async () => {
      await waitFor(() => {
        expect(backend.state.calls).toEqual([['Delete', 'p1', '']])
      })
      expect(asked).not.toContain('What becomes of them?')
    })
    And('the page of the project is left', () => {
      expect(left).toBe(true)
    })
  })

  Scenario('delete a project and move its conversations out', ({ Given, When, Then, And }) => {
    Given('the project "Acme" with {int} conversations', (_ctx, n: number) => given(n))
    When('I delete the project and choose {string}', (_ctx, choice: string) => deleteAndChoose(choice))
    Then('the dialog said {string}', (_ctx, text: string) => {
      expect(asked).toContain(text)
    })
    And('the project is deleted, its conversations {string}', (_ctx, how: string) => deletedWith(modes[how] ?? how))
  })

  Scenario('delete a project with its conversations', ({ Given, When, Then }) => {
    Given('the project "Acme" with {int} conversations', (_ctx, n: number) => given(n))
    When('I delete the project and choose {string}', (_ctx, choice: string) => deleteAndChoose(choice))
    Then('the project is deleted, its conversations {string}', (_ctx, how: string) => deletedWith(modes[how] ?? how))
  })
})
