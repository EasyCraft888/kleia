import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { App } from './App'

// In-memory backend behind the generated bindings: the conversations, the
// projects (wails.ProjectService) and their change events.
const backend = vi.hoisted(() => {
  interface Conversation {
    id: string
    title: string
    pinned: boolean
    tainted: boolean
    project: string
    updatedAt: string
  }
  interface Project {
    id: string
    name: string
    archived: boolean
  }
  const state = {
    conversations: [] as Conversation[],
    projects: [] as Project[],
    report: { droppedRules: [] as string[], droppedGrants: [] as string[], modelChanged: false, modelError: '' },
    listeners: new Map<string, Set<() => void>>(),
    next: 0,
  }
  const emit = (...names: string[]) => {
    for (const name of names) {
      state.listeners.get(name)?.forEach((listener) => {
        listener()
      })
    }
  }
  const refuse = (code: string, params: Record<string, string> = {}) =>
    Promise.reject(new Error(code, { cause: { code, params } }))
  const view = (p: Project) => ({
    ...p,
    scope: '',
    folders: null,
    instructions: '',
    provider: '',
    model: '',
    createdAt: '2026-11-27T09:00:00Z',
    updatedAt: '2026-11-27T09:00:00Z',
  })
  const sorted = () => [...state.conversations].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))
  const find = (id: string) => state.projects.find((p) => p.id === id)
  return {
    state,
    reset() {
      state.conversations = []
      state.projects = []
      state.report = { droppedRules: [], droppedGrants: [], modelChanged: false, modelError: '' }
      state.listeners.clear()
      state.next = 0
    },
    project(name: string, archived = false) {
      state.next++
      const id = `p${String(state.next)}`
      state.projects.push({ id, name, archived })
      return id
    },
    conversation(title: string, project = '') {
      state.next++
      state.conversations.push({
        id: `c${String(state.next)}`,
        title,
        pinned: false,
        tainted: false,
        project,
        updatedAt: new Date(2026, 10, 27, 9, state.next).toISOString(),
      })
    },
    idOf(name: string) {
      return state.projects.find((p) => p.name === name)?.id ?? ''
    },
    on(name: string, listener: () => void) {
      const set = state.listeners.get(name) ?? new Set()
      set.add(listener)
      state.listeners.set(name, set)
      return () => set.delete(listener)
    },
    conversations: {
      List: () => Promise.resolve(sorted()),
      Search: () => Promise.resolve([]),
    },
    projectService: {
      List: () => Promise.resolve([...state.projects].sort((a, b) => a.name.localeCompare(b.name)).map(view)),
      Get: (id: string) => {
        const p = find(id)
        return p === undefined ? refuse('project.not_found') : Promise.resolve(view(p))
      },
      Create: (name: string) => {
        if (state.projects.some((p) => p.name.toLowerCase() === name.toLowerCase())) {
          return refuse('project.name_taken', { name })
        }
        state.next++
        const p = { id: `p${String(state.next)}`, name, archived: false }
        state.projects.push(p)
        emit('projects:changed')
        return Promise.resolve(view(p))
      },
      Conversations: (id: string) => Promise.resolve(sorted().filter((c) => c.project === id)),
      CreateConversation: (id: string) => {
        state.next++
        const c = {
          id: `c${String(state.next)}`,
          title: '',
          pinned: false,
          tainted: false,
          project: id,
          updatedAt: new Date(2026, 10, 27, 12, 0).toISOString(),
        }
        state.conversations.push(c)
        emit('projects:changed', 'conversations:changed')
        return Promise.resolve(c)
      },
      Delete: (id: string, mode: string) => {
        if (mode === 'delete_conversations') {
          state.conversations = state.conversations.filter((c) => c.project !== id)
        }
        state.projects = state.projects.filter((p) => p.id !== id)
        emit('projects:changed', 'conversations:changed')
        return Promise.resolve()
      },
      MoveConversation: (conv: string, project: string) => {
        state.conversations = state.conversations.map((c) => (c.id === conv ? { ...c, project } : c))
        emit('projects:changed', 'conversations:changed')
        return Promise.resolve(state.report)
      },
    },
    settings: {
      Get: () =>
        Promise.resolve({
          permissions: [],
          contaminatedGrants: [],
          instructions: '',
          custom: true,
          scope: '',
          scopeMissing: false,
          scopeFromProject: false,
        }),
      Tools: () => Promise.resolve([]),
      Scopes: () => Promise.resolve([{ id: 's-all', name: 'Everything', default: true }]),
    },
  }
})

vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice',
  () => backend.conversations,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.projectService)
vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationsettingsservice',
  () => backend.settings,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: (name: string, listener: () => void) => backend.on(name, listener) },
}))

const feature = await loadFeature('./projects.feature')

const sidebar = () => screen.getByRole('navigation', { name: 'Sidebar' })
const projectList = () => within(sidebar()).getByRole('list', { name: 'Projects' })
const projectGroup = (name: string) => within(sidebar()).getByRole('group', { name: `Conversations of ${name}` })
const recent = () =>
  within(within(sidebar()).getByRole('group', { name: 'Conversations' })).getByRole('region', { name: 'Recent' })
const row = (title: string) => new RegExp(`^${title}`)
const panel = () => screen.findByRole('complementary', { name: 'Conversation' })

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  let rendered = false

  BeforeEachScenario(() => {
    backend.reset()
    window.localStorage.clear()
    user = userEvent.setup()
    rendered = false
  })

  const start = async () => {
    if (!rendered) {
      render(<App />)
      rendered = true
    }
    await waitFor(() => {
      expect(projectList()).toBeInTheDocument()
    })
  }
  const projectWithConversation = (_ctx: unknown, name: string, title: string) => {
    backend.conversation(title, backend.project(name))
  }
  const twoProjects = (_ctx: unknown, a: string, b: string) => {
    backend.project(a)
    backend.project(b)
  }
  const inNoProject = (_ctx: unknown, title: string) => {
    backend.conversation(title)
  }
  const openProject = async (_ctx: unknown, name: string) => {
    await start()
    await user.click(await within(projectList()).findByRole('button', { name }))
  }
  const pageShown = async (_ctx: unknown, name: string) => {
    expect(await screen.findByRole('heading', { level: 1, name })).toBeVisible()
  }
  const createProject = async (_ctx: unknown, name: string) => {
    await start()
    await user.click(within(sidebar()).getByRole('button', { name: 'New project' }))
    // The field has the focus; a click in jsdom (no layout) would land on
    // the side panel's resize handle.
    const field = await within(sidebar()).findByRole('textbox', { name: 'Project name' })
    field.focus()
    await user.type(field, `${name}{Enter}`, { skipClick: true })
  }
  const underProject = async (_ctx: unknown, title: string, name: string) => {
    await waitFor(() => {
      expect(within(projectGroup(name)).getByRole('button', { name: row(title) })).toBeVisible()
    })
  }
  // Opens the conversation from the sidebar, then the Settings tab of its panel.
  const openSettings = async (title: string) => {
    await start()
    const project = backend.state.conversations.find((c) => c.title === title)?.project ?? ''
    if (project !== '') {
      const name = backend.state.projects.find((p) => p.id === project)?.name ?? ''
      await user.click(await within(sidebar()).findByRole('button', { name: `Show the conversations of ${name}` }))
    }
    await user.click(await within(sidebar()).findByRole('button', { name: row(title) }))
    const toggle = screen
      .getAllByRole('button', { name: 'Conversation settings' })
      .find((b) => b.hasAttribute('aria-pressed'))
    if (toggle === undefined) throw new Error('no conversation panel toggle')
    await user.click(toggle)
    // In jsdom (no layout), a click inside the resizable side panel never
    // reaches the mousedown that selects a Radix tab: focus it, as the
    // keyboard does.
    const tab = within(await panel()).getByRole('tab', { name: 'Settings' })
    act(() => {
      tab.focus()
    })
  }
  const panelShowsProject = async (_ctx: unknown, name: string) => {
    const field = await within(await panel()).findByRole('region', { name: 'Project' })
    await waitFor(() => {
      expect(within(field).getByText(name)).toBeVisible()
    })
  }

  Scenario('a project lists its conversations in the sidebar', ({ Given, And, When, Then }) => {
    Given('the project {string} with the conversation {string}', projectWithConversation)
    And('the conversation {string} in no project', inNoProject)
    When('I unfold the project {string} in the sidebar', async (_ctx, name: string) => {
      await start()
      await user.click(await within(sidebar()).findByRole('button', { name: `Show the conversations of ${name}` }))
    })
    Then('{string} is listed under the project {string}', underProject)
    And('{string} is listed under {string}', async (_ctx, title: string) => {
      await waitFor(() => {
        expect(within(recent()).getByRole('button', { name: row(title) })).toBeVisible()
      })
    })
    And('{string} is not listed under {string}', (_ctx, title: string) => {
      expect(within(recent()).queryByRole('button', { name: row(title) })).toBeNull()
    })
  })

  Scenario('a conversation in an unknown project is listed under Recent', ({ Given, When, Then }) => {
    Given('the conversation {string} in a project that no longer exists', (_ctx, title: string) => {
      backend.conversation(title, 'p-gone')
    })
    When('the sidebar is shown', start)
    Then('{string} is listed under {string}', async (_ctx, title: string) => {
      await waitFor(() => {
        expect(within(recent()).getByRole('button', { name: row(title) })).toBeVisible()
      })
    })
  })

  Scenario('delete a project with its conversations while one of them is open', ({ Given, And, When, Then }) => {
    Given('the project {string} with the conversation {string}', projectWithConversation)
    And('I opened the conversation {string}', async (_ctx, title: string) => {
      await start()
      const name = backend.state.projects[0]?.name ?? ''
      await user.click(await within(sidebar()).findByRole('button', { name: `Show the conversations of ${name}` }))
      await user.click(await within(sidebar()).findByRole('button', { name: row(title) }))
      expect(await screen.findByRole('heading', { level: 1, name: title })).toBeVisible()
    })
    When('I delete the project {string} with its conversations from its page', async (_ctx, name: string) => {
      await user.click(within(projectList()).getByRole('button', { name }))
      const trigger = await screen.findByRole('button', { name: `Actions for the project “${name}”` })
      trigger.focus()
      await user.keyboard('{Enter}')
      await user.click(await screen.findByRole('menuitem', { name: 'Delete' }))
      const dialog = await screen.findByRole('alertdialog')
      await user.click(await within(dialog).findByRole('button', { name: 'Delete it too' }))
    })
    Then('{string} is no longer listed', async (_ctx, title: string) => {
      await waitFor(() => {
        expect(within(sidebar()).queryByRole('button', { name: row(title) })).toBeNull()
      })
    })
    And('the conversation header shows {string}', async (_ctx, title: string) => {
      expect(await screen.findByRole('heading', { level: 1, name: title })).toBeVisible()
    })
  })

  Scenario('archived projects are put aside', ({ Given, And, When, Then }) => {
    Given('the projects {string} and {string}', twoProjects)
    And('the project {string} is archived', (_ctx, name: string) => {
      backend.state.projects = backend.state.projects.map((p) => (p.name === name ? { ...p, archived: true } : p))
    })
    When('I unfold the archived projects', async () => {
      await start()
      await user.click(await within(sidebar()).findByRole('button', { name: /^Archived/ }))
    })
    Then('the project {string} is listed under {string}', async (_ctx, name: string, list: string) => {
      const archived = await within(sidebar()).findByRole('list', { name: list })
      expect(within(archived).getByRole('button', { name })).toBeVisible()
    })
    And('the only project listed above the archived ones is {string}', (_ctx, name: string) => {
      const items = projectList().querySelectorAll(':scope > li')
      expect(items).toHaveLength(1)
      expect(within(projectList()).getByRole('button', { name })).toBeVisible()
    })
  })

  Scenario('create a project from the sidebar', ({ Given, When, Then, And }) => {
    Given('the projects {string} and {string}', twoProjects)
    When('I create the project {string} from the sidebar', createProject)
    Then('the project {string} is listed in the sidebar', async (_ctx, name: string) => {
      expect(await within(projectList()).findByRole('button', { name })).toBeVisible()
    })
    And('the page of the project {string} is shown', pageShown)
  })

  Scenario('a project name already taken is refused', ({ Given, When, Then }) => {
    Given('the projects {string} and {string}', twoProjects)
    When('I create the project {string} from the sidebar', createProject)
    Then('the sidebar says {string}', async (_ctx, text: string) => {
      expect(await within(sidebar()).findByRole('alert')).toHaveTextContent(text)
    })
  })

  Scenario('the project page shows its conversations and its settings', ({ Given, When, Then, And }) => {
    Given('the project {string} with the conversation {string}', projectWithConversation)
    When('I open the project {string} from the sidebar', openProject)
    Then('the page of the project {string} is shown', pageShown)
    And('the page lists the conversation {string}', async (_ctx, title: string) => {
      const section = await within(screen.getByRole('main')).findByRole('region', { name: 'Conversations' })
      expect(await within(section).findByRole('button', { name: row(title) })).toBeVisible()
    })
    And(
      'the page shows the sections {string}, {string} and {string}',
      async (_ctx, a: string, b: string, c: string) => {
        const main = screen.getByRole('main')
        for (const name of [a, b, c]) {
          expect(await within(main).findByRole('region', { name })).toBeVisible()
        }
      },
    )
  })

  Scenario('start a conversation in the project from its page', ({ Given, And, When, Then }) => {
    Given('the project {string} with the conversation {string}', projectWithConversation)
    And('I opened the project {string}', openProject)
    When('I start a new conversation from the project page', async () => {
      const section = await within(screen.getByRole('main')).findByRole('region', { name: 'Conversations' })
      await user.click(within(section).getByRole('button', { name: 'New conversation' }))
    })
    Then('{string} is listed under the project {string}', (ctx, title: string) =>
      underProject(ctx, title, backend.state.projects[0]?.name ?? ''),
    )
    And('{string} is the active conversation', async (_ctx, title: string) => {
      const name = backend.state.projects[0]?.name ?? ''
      await waitFor(() => {
        expect(within(projectGroup(name)).getByRole('button', { name: row(title) })).toHaveAttribute(
          'aria-current',
          'page',
        )
      })
    })
  })

  Scenario('the conversation panel shows the project of the conversation', ({ Given, When, Then }) => {
    Given('the project {string} with the conversation {string}', projectWithConversation)
    When('I open the settings of the conversation {string} in its panel', (_ctx, title: string) => openSettings(title))
    Then('the panel shows the project {string}', panelShowsProject)
  })

  Scenario('moving a conversation says what it lost', ({ Given, And, When, Then }) => {
    Given('the projects {string} and {string}', twoProjects)
    And('the conversation {string} in no project', inNoProject)
    And(
      'moving into {string} removes the rule {string} and the permission of {string}',
      (_ctx, _name: string, rule: string, tool: string) => {
        backend.state.report = { droppedRules: [rule], droppedGrants: [tool], modelChanged: false, modelError: '' }
      },
    )
    When(
      'I move the conversation {string} to the project {string} from its panel',
      async (_ctx, title: string, name: string) => {
        await openSettings(title)
        const field = await within(await panel()).findByRole('region', { name: 'Project' })
        const trigger = within(field).getByRole('button', { name: 'Move to…' })
        trigger.focus()
        await user.keyboard('{Enter}')
        await user.click(await screen.findByRole('menuitem', { name }))
      },
    )
    Then('the panel shows the project {string}', panelShowsProject)
    And(
      'the panel says the rule {string} and the permission of {string} were removed',
      async (_ctx, rule: string, tool: string) => {
        const status = await within(await panel()).findByRole('status')
        expect(status).toHaveTextContent(rule)
        expect(status).toHaveTextContent(tool)
      },
    )
  })
})
