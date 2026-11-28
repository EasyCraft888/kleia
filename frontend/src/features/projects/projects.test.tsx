import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import {
  createProject,
  createProjectConversation,
  deleteProject,
  listProjects,
  moveConversation,
  ConversationProject,
  ProjectHeader,
  ProjectPage,
  ProjectsNav,
  projectConversations,
  renameProject,
  setProjectArchived,
  type ProjectSectionProps,
} from './index'

// Kleia's side: the ProjectService binding (wails.ProjectService) and the
// projects:changed event.
const backend = vi.hoisted(() => {
  const row = (id: string, name: string) => ({
    id,
    name,
    archived: false,
    scope: '',
    folders: null as string[] | null,
    instructions: '',
    provider: '',
    model: '',
    createdAt: '2026-11-27T09:00:00Z',
    updatedAt: '2026-11-27T09:00:00Z',
  })
  const conversation = {
    id: 'c1',
    title: 'Kick-off',
    pinned: false,
    tainted: false,
    project: 'p1',
    updatedAt: '2026-11-27T10:00:00Z',
  }
  return {
    listeners: new Map<string, () => void>(),
    calls: [] as unknown[][],
    names: new Map<string, string>([['p1', 'Acme']]),
    row,
    service: {
      List: () => Promise.resolve(null),
      Get: (id: string) => {
        const name = backend.names.get(id)
        if (name === undefined) {
          return Promise.reject(new Error('project.not_found', { cause: { code: 'project.not_found' } }))
        }
        return Promise.resolve(row(id, name))
      },
      Create: (name: string) => Promise.resolve(row('p2', name)),
      Rename: (...args: unknown[]) => {
        backend.calls.push(['Rename', ...args])
        return Promise.resolve()
      },
      SetArchived: (...args: unknown[]) => {
        backend.calls.push(['SetArchived', ...args])
        return Promise.resolve()
      },
      Delete: (...args: unknown[]) => {
        backend.calls.push(['Delete', ...args])
        return Promise.resolve()
      },
      Conversations: (): Promise<unknown[]> => Promise.resolve([conversation]),
      CreateConversation: () => Promise.resolve(conversation),
      MoveConversation: (): Promise<unknown> =>
        Promise.resolve({
          droppedRules: ['files.*'],
          droppedGrants: null,
          modelChanged: false,
          modelError: 'model.not_configured',
        }),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@wailsio/runtime')>()),
  Events: {
    On: (name: string, listener: () => void) => {
      backend.listeners.set(name, listener)
      return () => backend.listeners.delete(name)
    },
  },
}))

const original = { ...backend.service }

beforeEach(() => {
  Object.assign(backend.service, original)
  backend.calls = []
  backend.listeners.clear()
  backend.names = new Map([['p1', 'Acme']])
})

describe('the projects api', () => {
  it('maps the backend rows', async () => {
    expect(await listProjects()).toEqual([])
    const created = await createProject('Globex')
    expect(created).toMatchObject({ id: 'p2', name: 'Globex', folders: [] })
    expect(created.createdAt).toEqual(new Date('2026-11-27T09:00:00Z'))
    expect(await projectConversations('p1')).toEqual([
      { id: 'c1', title: 'Kick-off', pinned: false, tainted: false, updatedAt: new Date('2026-11-27T10:00:00Z') },
    ])
    expect((await createProjectConversation('p1')).id).toBe('c1')
    expect(await moveConversation('c1', '')).toEqual({
      droppedRules: ['files.*'],
      droppedGrants: [],
      modelChanged: false,
      modelError: 'model.not_configured',
    })
  })

  it('passes the user actions through', async () => {
    await renameProject('p1', 'Acme Corp')
    await setProjectArchived('p1', true)
    await deleteProject('p1', 'move_out')
    expect(backend.calls).toEqual([
      ['Rename', 'p1', 'Acme Corp'],
      ['SetArchived', 'p1', true],
      ['Delete', 'p1', 'move_out'],
    ])
  })
})

describe('ProjectPage', () => {
  function Name({ project }: ProjectSectionProps) {
    return <h2>{project.name}</h2>
  }
  const sections = [{ id: 'name', Component: Name }]

  it('shows its sections, and reloads them when the projects change', async () => {
    renderInLocale(<ProjectPage projectId="p1" sections={sections} />, 'en')
    expect(screen.getByText('Loading the project…')).toBeInTheDocument()
    expect(await screen.findByRole('heading', { name: 'Acme' })).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Acme' })).toBeInTheDocument()
    backend.names.set('p1', 'Acme Corp')
    act(() => {
      backend.listeners.get('projects:changed')?.()
    })
    expect(await screen.findByRole('heading', { name: 'Acme Corp' })).toBeInTheDocument()
  })

  it('shows the failure of an unknown project', async () => {
    renderInLocale(<ProjectPage projectId="gone" />, 'fr')
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent('Ce projet n’existe plus.')
    })
  })
})

describe('ConversationProject', () => {
  const project = (id: string, name: string, archived = false) => ({
    ...backend.row(id, name),
    folders: [],
    archived,
    createdAt: new Date(),
    updatedAt: new Date(),
  })
  const projects = [project('p1', 'Acme'), project('p2', 'Globex', true)]

  async function choose(item: string) {
    const trigger = screen.getByRole('button', { name: 'Move to…' })
    trigger.focus()
    await userEvent.keyboard('{Enter}')
    await userEvent.click(await screen.findByRole('menuitem', { name: item }))
  }

  it('moves a conversation out of its project, and says what it removed', async () => {
    renderInLocale(<ConversationProject conversationId="c1" projectId="p1" projects={projects} />, 'en')
    expect(screen.getByText('Acme')).toBeInTheDocument()
    await choose('Out of the project')
    const status = await screen.findByRole('status')
    expect(status).toHaveTextContent('Moved out of the project.')
    expect(status).toHaveTextContent('Rules looser than the project allows were removed: files.*.')
    expect(status).toHaveTextContent('The conversation keeps its model: the project’s could not be selected.')
    expect(within(status).getByRole('alert')).toHaveTextContent(
      'No model is configured. Add a provider in the settings.',
    )
  })

  it('offers no archived project, and says when there is no other', async () => {
    renderInLocale(<ConversationProject conversationId="c1" projectId="p1" projects={projects} />, 'fr')
    expect(screen.getByText('Projet')).toBeInTheDocument()
    const trigger = screen.getByRole('button', { name: 'Déplacer vers…' })
    trigger.focus()
    await userEvent.keyboard('{Enter}')
    expect(await screen.findByRole('menuitem', { name: 'Aucun autre projet' })).toHaveAttribute('aria-disabled', 'true')
    expect(screen.queryByRole('menuitem', { name: 'Globex' })).toBeNull()
  })

  it('shows a refused move', async () => {
    backend.service.MoveConversation = () =>
      Promise.reject(new Error('project.incognito', { cause: { code: 'project.incognito' } }))
    renderInLocale(<ConversationProject conversationId="c1" projectId="" projects={[project('p1', 'Acme')]} />, 'en')
    expect(screen.getByText('No project')).toBeInTheDocument()
    await choose('Acme')
    expect(await screen.findByRole('alert')).toHaveTextContent('An incognito conversation cannot belong to a project.')
  })
})

describe('DeleteProjectDialog', () => {
  it('asks the question when a conversation came meanwhile', async () => {
    let conversations: unknown[] = []
    backend.service.Conversations = () => Promise.resolve(conversations)
    backend.service.Delete = (...args: unknown[]) => {
      backend.calls.push(['Delete', ...args])
      conversations = [
        { id: 'c1', title: 'Kick-off', pinned: false, tainted: false, updatedAt: '2026-11-27T10:00:00Z' },
      ]
      return Promise.reject(new Error('project.not_empty', { cause: { code: 'project.not_empty' } }))
    }
    renderInLocale(<ProjectHeader projectId="p1" onDeleted={() => undefined} />, 'en')
    const trigger = await screen.findByRole('button', { name: 'Actions for the project “Acme”' })
    trigger.focus()
    await userEvent.keyboard('{Enter}')
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Delete the project' }))
    expect(await screen.findByText('“Acme” holds 1 conversation. What becomes of it?')).toBeInTheDocument()
    expect(screen.getByText('A conversation joined the project meanwhile.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Move it out of the project' })).toBeInTheDocument()
  })
})

describe('a project that cannot be shown', () => {
  it('offers the way back, and the header says it is missing', async () => {
    const back = vi.fn()
    renderInLocale(
      <>
        <ProjectHeader projectId="gone" onDeleted={() => undefined} />
        <ProjectPage projectId="gone" onBack={back} />
      </>,
      'en',
    )
    expect(await screen.findByRole('heading', { name: 'Project not found' })).toBeInTheDocument()
    await userEvent.click(await screen.findByRole('button', { name: 'Back to the conversations' }))
    expect(back).toHaveBeenCalled()
  })
})

describe('ProjectsNav', () => {
  it('unfolds "Archived" when it holds the open project', () => {
    const archived = {
      ...backend.row('p1', 'Acme'),
      archived: true,
      folders: [],
      createdAt: new Date(),
      updatedAt: new Date(),
    }
    renderInLocale(
      <ProjectsNav
        projects={[archived]}
        activeProjectId="p1"
        onOpenProject={() => undefined}
        renderConversations={() => null}
      />,
      'en',
    )
    expect(screen.getByRole('list', { name: 'Archived projects' })).toBeInTheDocument()
  })
})

describe('deleting the conversations of a project', () => {
  it('reports the ones gone before a failure', async () => {
    let left = [
      { id: 'c1', title: 'A', pinned: false, tainted: false, updatedAt: '2026-11-27T10:00:00Z' },
      { id: 'c2', title: 'B', pinned: false, tainted: false, updatedAt: '2026-11-27T10:00:00Z' },
    ]
    backend.service.Conversations = () => Promise.resolve(left)
    backend.service.Delete = () => {
      left = left.slice(1)
      return Promise.reject(new Error('internal', { cause: { code: 'internal' } }))
    }
    const deleted = vi.fn()
    renderInLocale(<ProjectHeader projectId="p1" onDeleted={() => undefined} onConversationsDeleted={deleted} />, 'en')
    const trigger = await screen.findByRole('button', { name: 'Actions for the project “Acme”' })
    trigger.focus()
    await userEvent.keyboard('{Enter}')
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Delete them too' }))
    await waitFor(() => {
      expect(deleted).toHaveBeenCalledWith(['c1'])
    })
  })
})
