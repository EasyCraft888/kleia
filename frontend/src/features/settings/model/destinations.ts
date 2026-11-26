import type { KnowledgeView } from '../api/knowledge'
import { hostOf } from './leavesMachine'
import { TOOLKIT } from './setupChoices'

/**
 * The embedder of the saved settings when it sends what is indexed off this
 * computer: its provider id (TOOLKIT for the Kleia toolkit), else undefined.
 */
export function remoteEmbedder(view: KnowledgeView): string | undefined {
  const { provider } = view.embedder
  if (provider === '') {
    return undefined
  }
  const remote =
    provider === TOOLKIT
      ? view.toolkit?.remote === true
      : (view.providers ?? []).some((p) => p.id === provider && p.remote)
  return remote ? provider : undefined
}

/**
 * The host of the saved vector store when what is indexed leaves this
 * computer for it, else undefined. The backend decides (store.remote:
 * ports.LeavesMachine, a trusted store stays), so the section and the
 * indexer never disagree.
 */
export function remoteStore(view: KnowledgeView): string | undefined {
  return view.store.remote ? hostOf(view.store.url) : undefined
}
