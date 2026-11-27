import { act, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import {
  createProject,
  createProjectConversation,
  deleteProject,
  listProjects,
  moveConversation,
  ProjectPage,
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
  const conversation = { id: 'c1', title: 'Kick-off', pinned: false, tainted: false, project: 'p1', updatedAt: '2026-11-27T10:00:00Z' }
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
      Conversations: () => Promise.resolve([conversation]),
      CreateConversation: () => Promise.resolve(conversation),
      MoveConversation: () =>
        Promise.resolve({ droppedRules: ['files.*'], droppedGrants: null, modelChanged: false, modelError: 'model.failed' }),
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

beforeEach(() => {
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
      modelError: 'model.failed',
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
