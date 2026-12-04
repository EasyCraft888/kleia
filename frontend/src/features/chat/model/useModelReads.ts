import { useEffect, useState } from 'react'
import { onConversationSaved, selectedModel } from '../api/chat'

/** The selected model, as the composer needs it; all undefined while unknown. */
export interface ModelSelection {
  /** Kinds the model reads natively. */
  reads: readonly string[] | undefined
  /** Its identity, "provider/model" (E17-15). */
  model: string | undefined
  /**
   * Whether a model is configured (F1-5): false only when the backend says
   * there is none, which disables Send; undefined while loading or after a
   * failed read, which never does.
   */
  configured: boolean | undefined
}

const UNKNOWN: ModelSelection = { reads: undefined, model: undefined, configured: undefined }

const NONE: ModelSelection = { reads: undefined, model: undefined, configured: false }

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
        .then((selected) => {
          if (active) {
            setSelection(selected === null ? NONE : { reads: selected.reads, model: selected.key, configured: true })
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
