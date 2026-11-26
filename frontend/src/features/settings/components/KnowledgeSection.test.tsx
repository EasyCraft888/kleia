import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { KnowledgeSection } from './KnowledgeSection'

const api = vi.hoisted(() => {
  let answer: (v: { dimensions: number }) => void = () => undefined
  return {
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
    }),
  onKnowledgeProgress: () => () => undefined,
  onModelDownload: () => () => undefined,
  testEmbedder: api.testEmbedder,
  setEmbedder: () => Promise.resolve(),
  addSources: () => Promise.resolve(),
  removeSource: () => Promise.resolve(),
  chooseSources: () => Promise.resolve([]),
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
