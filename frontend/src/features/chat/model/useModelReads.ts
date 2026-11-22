import { useEffect, useState } from 'react'
import { onConversationSaved, selectedModel } from '../api/chat'

/** The selected model, as the composer needs it; both undefined while unknown. */
export interface ModelSelection {
  /** Kinds the model reads natively. */
  reads: readonly string[] | undefined
  /** Its identity, "provider/model" (E17-15). */
  model: string | undefined
}

const UNKNOWN: ModelSelection = { reads: undefined, model: undefined }

/**
 * The selected model of the conversation: the kinds it reads natively and
 * its identity, refreshed when the conversation or its model changes;
 * undefined while unknown.
 */
export function useModelSelection(conversationId: string | undefined): ModelSelection {
  const [selection, setSelection] = useState<ModelSelection>(UNKNOWN)
  useEffect(() => {
    let active = true
    const load = () => {
      selectedModel(conversationId)
        .then((m) => {
          if (active) {
            setSelection(m === undefined ? UNKNOWN : { reads: m.reads, model: m.key })
          }
        })
        .catch(() => {
          // Unknown: no capability warning; the send still checks.
          if (active) {
            setSelection(UNKNOWN)
          }
        })
    }
    load()
    const off = onConversationSaved(load)
    return () => {
      active = false
      off()
    }
  }, [conversationId])
  return selection
}

/**
 * Kinds the selected model of the conversation reads natively, refreshed
 * when the conversation or its model changes; undefined while unknown.
 */
export function useModelReads(conversationId: string | undefined): readonly string[] | undefined {
  return useModelSelection(conversationId).reads
}
