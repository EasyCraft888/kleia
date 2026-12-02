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
  store: { kind: '', url: '', remote: false, consentedAt: '', error: '' },
  toolkit: { id: 'kleia_toolkit', remote: false },
  ...over,
})

// remote is what the backend sends: whether the toolkit, at url, is off
// this computer and not trusted (ToolkitSettings.LeavesMachine).
const toolkitStore = (url: string, remote: boolean) => ({
  kind: 'kleia_toolkit',
  url,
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
    ['a remote store', view({ store: toolkitStore('https://toolkit.example.com', true) }), 'toolkit.example.com'],
    ['a trusted store', view({ store: toolkitStore('https://toolkit.example.com', false) }), undefined],
    ['a store on this computer', view({ store: toolkitStore('http://localhost:8765', false) }), undefined],
  ])('%s', (_name, v, want) => {
    expect(leavesFor(v)).toBe(want)
  })
})
