import { useEffect, useState } from 'react'
import { modelReads, onConversationSaved } from '../api/chat'

/**
 * Kinds the selected model of the conversation reads natively, refreshed
 * when the conversation or its model changes; undefined while unknown.
 */
export function useModelReads(conversationId: string | undefined): readonly string[] | undefined {
  const [reads, setReads] = useState<readonly string[] | undefined>(undefined)
  useEffect(() => {
    let active = true
    const load = () => {
      modelReads(conversationId)
        .then((r) => {
          if (active) {
            setReads(r)
          }
        })
        .catch(() => {
          // Unknown: no capability warning; the send still checks.
          if (active) {
            setReads(undefined)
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
  return reads
}
