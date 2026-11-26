import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { KnowledgeSection } from './KnowledgeSection'

const api = vi.hoisted(() => {
  let answer: (v: { dimensions: number }) => void = () => undefined
  return {
    store: { kind: '', url: '', collection: '', trusted: false, consentedAt: '0001-01-01T00:00:00Z', error: '' },
    setStore: vi.fn(() => Promise.resolve()),
    setStoreKey: vi.fn(() => Promise.resolve()),
    testStore: vi.fn(() =>
      Promise.reject(
        new Error('knowledge.store_foreign_collection', {
          cause: { code: 'knowledge.store_foreign_collection', params: { collection: 'notes' } },
        }),
      ),
    ),
    answer: (dimensions: number) => {
      answer({ dimensions })
    },
    testEmbedder: vi.fn(
      () =>
        new Promise<{ dimensions: number }>((resolve) => {
          answer = resolve
        }),
    ),
  }
})

vi.mock('../api/knowledge', () => ({
  IndexerState: { Idle: 'idle', Indexing: 'indexing', Failed: 'failed' },
  getKnowledge: () =>
    Promise.resolve({
      sources: [],
      providers: [{ id: 'openai', remote: true }],
      embedder: { provider: 'openai', model: 'text-embedding-3-small', dimensions: 0 },
      progress: { state: 'idle', files: 0, done: 0 },
      model: { id: 'granite', size: 1, present: true, runtime: true },
      store: api.store,
    }),
  onKnowledgeProgress: () => () => undefined,
  onModelDownload: () => () => undefined,
  testEmbedder: api.testEmbedder,
  setEmbedder: () => Promise.resolve(),
  addSources: () => Promise.resolve(),
  removeSource: () => Promise.resolve(),
  chooseSources: () => Promise.resolve([]),
  setStore: api.setStore,
  setStoreKey: api.setStoreKey,
  testStore: api.testStore,
}))

it('drops the answer of a test when the form was edited meanwhile', async () => {
  render(<KnowledgeSection />)
  await userEvent.click(await screen.findByRole('button', { name: 'Test' }))
  expect(api.testEmbedder).toHaveBeenCalledOnce()
  const model = screen.getByDisplayValue('text-embedding-3-small')
  await userEvent.type(model, '-v2')
  api.answer(1536)
  // The form keeps what the user typed: the size of another model is not filled in.
  await screen.findByDisplayValue('text-embedding-3-small-v2')
  await new Promise((resolve) => setTimeout(resolve, 0))
  expect(screen.queryByText('This model gives vectors of 1536 values.')).toBeNull()
  expect(screen.getByRole('spinbutton', { name: 'Vector size' })).toHaveValue(null)
  expect(screen.getByRole('button', { name: 'Test' })).toBeEnabled()
})

it('keeps the live region of the test rendered, empty, before any test', async () => {
  const { container } = render(<KnowledgeSection />)
  await screen.findByRole('button', { name: 'Test' })
  const region = container.querySelector('[aria-live="polite"]')
  expect(region).not.toBeNull()
  expect(region?.textContent).toBe('')
})

it('reports a failed connection test, translated, and switches back to this computer without consent', async () => {
  api.store = {
    kind: 'qdrant',
    url: 'https://qdrant.example.com',
    collection: 'notes',
    trusted: false,
    consentedAt: '2026-11-26T09:00:00Z',
    error: '',
  }
  render(<KnowledgeSection />)
  const group = await screen.findByRole('group', { name: 'Vector store' })
  await userEvent.click(within(group).getByRole('button', { name: 'Test the connection' }))
  expect(
    await within(group).findByText(
      'The collection “notes” already exists on the server and is not Kleia\'s. Choose another collection name.',
    ),
  ).toBeVisible()
  expect(api.testStore).toHaveBeenCalledWith({
    kind: 'qdrant',
    url: 'https://qdrant.example.com',
    collection: 'notes',
    trusted: false,
  })
  expect(within(group).getByRole('button', { name: 'Change the store' })).toBeDisabled()
  await userEvent.click(within(group).getByRole('radio', { name: 'On this computer (default)' }))
  expect(within(group).queryByRole('textbox', { name: 'Address' })).toBeNull()
  await userEvent.click(within(group).getByRole('button', { name: 'Change the store' }))
  const dialog = screen.getByRole('dialog', { name: 'Index everything again?' })
  expect(within(dialog).queryByText(/is sent to/)).toBeNull()
  await userEvent.click(within(dialog).getByRole('button', { name: 'Change and reindex' }))
  await waitFor(() => {
    expect(api.setStore).toHaveBeenCalledWith({ kind: '', url: '', collection: '', trusted: false })
  })
  expect(api.setStoreKey).not.toHaveBeenCalled()
})

it('saves the store before its key, and leaves the key unsaved when the store is refused', async () => {
  api.store = { kind: '', url: '', collection: '', trusted: false, consentedAt: '0001-01-01T00:00:00Z', error: '' }
  api.setStore.mockClear()
  api.setStoreKey.mockClear()
  api.setStore.mockImplementationOnce(() =>
    Promise.reject(new Error('settings.invalid_url', { cause: { code: 'settings.invalid_url' } })),
  )
  render(<KnowledgeSection />)
  const group = await screen.findByRole('group', { name: 'Vector store' })
  await userEvent.click(within(group).getByRole('radio', { name: 'Qdrant' }))
  await userEvent.type(within(group).getByRole('textbox', { name: 'Address' }), 'http://localhost:6333')
  await userEvent.type(within(group).getByLabelText('API key'), 'qd-key')
  await userEvent.click(within(group).getByRole('button', { name: 'Change the store' }))
  const dialog = screen.getByRole('dialog', { name: 'Index everything again?' })
  await userEvent.click(within(dialog).getByRole('button', { name: 'Change and reindex' }))
  await waitFor(() => {
    expect(api.setStore).toHaveBeenCalledOnce()
  })
  await new Promise((resolve) => setTimeout(resolve, 0))
  expect(api.setStoreKey).not.toHaveBeenCalled()
})
