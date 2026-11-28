import { describe, expect, it } from 'vitest'
import { IndexerState, type KnowledgeView } from '../api/knowledge'
import { remoteEmbedder, remoteStore } from './destinations'
import { emailDestinations } from './emailSource'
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

const remoteQdrant = {
  kind: 'qdrant',
  url: 'https://q.example.com:6333',
  collection: 'k',
  trusted: false,
  remote: true,
  consentedAt: '',
  error: '',
}

describe('the destinations of what is indexed', () => {
  it('reads the store’s remoteness from the backend, never from its URL', () => {
    // A URL that would leave, but the backend says it stays (trusted).
    const trusted = view({ store: { ...remoteQdrant, trusted: true, remote: false } })
    expect(remoteStore(trusted)).toBeUndefined()
    expect(leavesFor(trusted)).toBeUndefined()
    expect(emailDestinations(trusted, (p) => p)).toEqual([])
    expect(remoteStore(view({ store: remoteQdrant }))).toBe('q.example.com')
  })

  it('names the same embedder and store for Kleia’s content and for the emails', () => {
    const both = view({ embedder: { provider: 'openai', model: 'm', dimensions: 8 }, store: remoteQdrant })
    expect(remoteEmbedder(both)).toBe('openai')
    expect(leavesFor(both)).toBe('openai')
    expect(emailDestinations(both, (p) => `<${p}>`)).toEqual([
      { host: '<openai>', attachments: false },
      { host: 'q.example.com', attachments: false },
    ])
    expect(remoteEmbedder(view({ embedder: { provider: '', model: '', dimensions: 0 } }))).toBeUndefined()
    const toolkit = view({
      embedder: { provider: 'kleia_toolkit', model: '', dimensions: 8 },
      toolkit: { id: 'kleia_toolkit', remote: true },
    })
    expect(remoteEmbedder(toolkit)).toBe('kleia_toolkit')
  })
})
