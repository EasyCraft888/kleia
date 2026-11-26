import type { KnowledgeView } from '../api/knowledge'
import { hostOf, leavesMachine } from './leavesMachine'
import { TOOLKIT } from './setupChoices'

/** The kind of the notes, a source with no reference (E25-3). */
export const NOTES = 'note'

/** The kind of the past conversations, a source with no reference (E25-4). */
export const CONVERSATIONS = 'conversation'

/** The kind of the memory, a source with no reference (E25-5). */
export const MEMORY = 'memory'

/**
 * Where Kleia's own content added to a scope would leave this computer for
 * (ADR 0066): the remote embedder (its provider id, or TOOLKIT), else the
 * host of a remote vector store; undefined when both stay on the computer.
 * A store marked trusted does not leave, as ports.LeavesMachine decides.
 */
export function leavesFor(view: KnowledgeView): string | undefined {
  const { provider } = view.embedder
  const remote =
    provider === TOOLKIT
      ? view.toolkit?.remote === true
      : (view.providers ?? []).some((p) => p.id === provider && p.remote)
  if (remote) {
    return provider
  }
  if (view.store.kind === 'qdrant' && leavesMachine(view.store.url, view.store.trusted)) {
    return hostOf(view.store.url)
  }
  return undefined
}
