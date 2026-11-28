import { describe, expect, it } from 'vitest'
import { IndexerState, type KnowledgeView } from '../api/knowledge'
import { leavesFor } from './kleiaContent'

const view = (over: Partial<KnowledgeView>): KnowledgeView => ({
  scopes: [],
  providers: [
    { id: 'openai', remote: true },
    { id: 'lmstudio', remote: false },
  ],
  embedder: { provider: 'lmstudio', model: 'm', dimensions: 8 },
  progress: { state: IndexerState.Idle, files: 0, done: 0 },
  store: { kind: '', url: '', collection: '', trusted: false, remote: false, consentedAt: '', error: '' },
  toolkit: { id: 'kleia_toolkit', remote: false },
  ...over,
})

// remote is what the backend sends: ports.LeavesMachine of the URL, not trusted.
const qdrant = (url: string, trusted: boolean, remote: boolean) => ({
  kind: 'qdrant',
  url,
  collection: 'k',
  trusted,
  remote,
  consentedAt: '',
  error: '',
})

describe('leavesFor', () => {
  it.each([
    ['a local embedder and store', view({}), undefined],
    ['no embedder', view({ embedder: { provider: '', model: '', dimensions: 0 } }), undefined],
    ['a remote provider', view({ embedder: { provider: 'openai', model: 'm', dimensions: 8 } }), 'openai'],
    [
      'a remote toolkit',
      view({
        embedder: { provider: 'kleia_toolkit', model: '', dimensions: 8 },
        toolkit: { id: 'kleia_toolkit', remote: true },
      }),
      'kleia_toolkit',
    ],
    ['a local toolkit', view({ embedder: { provider: 'kleia_toolkit', model: '', dimensions: 8 } }), undefined],
    ['a remote store', view({ store: qdrant('https://q.example.com:6333', false, true) }), 'q.example.com'],
    ['a trusted store', view({ store: qdrant('https://q.example.com:6333', true, false) }), undefined],
    ['a store on this computer', view({ store: qdrant('http://localhost:6333', false, false) }), undefined],
  ])('%s', (_name, v, want) => {
    expect(leavesFor(v)).toBe(want)
  })
})
