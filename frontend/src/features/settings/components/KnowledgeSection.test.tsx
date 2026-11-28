import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { KnowledgeSection } from './KnowledgeSection'

const api = vi.hoisted(() => {
  let answer: (v: { dimensions: number }) => void = () => undefined
  return {
    scopes: [] as unknown[],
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
      scopes: api.scopes,
      providers: [{ id: 'openai', remote: true }],
      embedder: { provider: 'openai', model: 'text-embedding-3-small', dimensions: 0 },
      progress: { state: 'idle', files: 0, done: 0 },
      store: api.store,
    }),
  onKnowledgeProgress: () => () => undefined,
  testEmbedder: api.testEmbedder,
  setEmbedder: () => Promise.resolve(),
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
      "The collection “notes” already exists on the server and is not Kleia's. Choose another collection name.",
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

const WORK_EMAILS = {
  id: 'default',
  name: 'Default',
  default: true,
  sources: [],
  emails: [{ account: 'work', include: [], exclude: [] }],
}

it('names the emails in the switch confirmations once email sources exist', async () => {
  api.scopes = [WORK_EMAILS]
  api.store = { kind: '', url: '', collection: '', trusted: false, consentedAt: '0001-01-01T00:00:00Z', error: '' }
  render(<KnowledgeSection />)
  // The embedder is remote: the emails go to it.
  await userEvent.type(await screen.findByDisplayValue('text-embedding-3-small'), '-v2')
  await userEvent.click(screen.getByRole('button', { name: 'Change the engine' }))
  let dialog = screen.getByRole('dialog', { name: 'Index everything again?' })
  expect(within(dialog).getByText('The content of your indexed emails is sent to openai.')).toBeVisible()
  await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
  // A store on another computer, not trusted: the emails go there.
  const group = screen.getByRole('group', { name: 'Vector store' })
  await userEvent.click(within(group).getByRole('radio', { name: 'Qdrant' }))
  await userEvent.type(within(group).getByRole('textbox', { name: 'Address' }), 'https://qdrant.example.com')
  await userEvent.click(within(group).getByRole('button', { name: 'Change the store' }))
  dialog = screen.getByRole('dialog', { name: 'Index everything again?' })
  expect(within(dialog).getByText('The content of your indexed emails is sent to qdrant.example.com.')).toBeVisible()
  await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
  // Trusted: the emails stay, but are indexed again.
  await userEvent.click(within(group).getByRole('checkbox', { name: 'Trusted server' }))
  await userEvent.click(within(group).getByRole('button', { name: 'Change the store' }))
  dialog = screen.getByRole('dialog', { name: 'Index everything again?' })
  expect(within(dialog).queryByText(/emails is sent to/)).toBeNull()
  expect(
    within(dialog).getByText('Your indexed emails are indexed again too, read from their mail servers.'),
  ).toBeVisible()
  api.scopes = []
})

it('says nothing of emails in the switch confirmation without email sources', async () => {
  api.scopes = []
  render(<KnowledgeSection />)
  await userEvent.type(await screen.findByDisplayValue('text-embedding-3-small'), '-v2')
  await userEvent.click(screen.getByRole('button', { name: 'Change the engine' }))
  const dialog = screen.getByRole('dialog', { name: 'Index everything again?' })
  expect(within(dialog).queryByText(/emails/)).toBeNull()
})

it("asks for no store key when a test of the toolkit's index meets its Qdrant refusing the gateway", async () => {
  api.store = {
    kind: 'kleia_toolkit',
    url: 'http://127.0.0.1:8765',
    collection: '',
    trusted: false,
    consentedAt: '0001-01-01T00:00:00Z',
    error: '',
  }
  api.testStore.mockImplementationOnce(() =>
    Promise.reject(
      new Error('knowledge.store_unauthorized', { cause: { code: 'knowledge.store_unauthorized', params: {} } }),
    ),
  )
  render(<KnowledgeSection />)
  const group = await screen.findByRole('group', { name: 'Vector store' })
  await userEvent.click(within(group).getByRole('button', { name: 'Test the connection' }))
  expect(
    await within(group).findByText(
      "The toolkit's Qdrant refused the toolkit's own key: its operator must check KLEIA_TOOLKIT_QDRANT_API_KEY on the server.",
    ),
  ).toBeVisible()
})
