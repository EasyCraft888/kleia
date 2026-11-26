import type { KnowledgeView } from '../api/knowledge'
import { remoteEmbedder, remoteStore } from './destinations'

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
 * A store marked trusted does not leave (remoteStore).
 */
export function leavesFor(view: KnowledgeView): string | undefined {
  return remoteEmbedder(view) ?? remoteStore(view)
}
