import { useCallback, useEffect, useState } from 'react'
import { listConversations, onConversationsChanged, type Conversation } from '../api/conversations'

export interface ConversationsState {
  conversations: readonly Conversation[]
  error: unknown
  reload: () => void
}

/** The conversation list, reloaded whenever the backend changes it. */
export function useConversations(): ConversationsState {
  const [conversations, setConversations] = useState<readonly Conversation[]>([])
  const [error, setError] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    listConversations()
      .then((list) => {
        setConversations(list)
        setError(undefined)
      })
      .catch((err: unknown) => {
        setError(err)
      })
  }, [])

  useEffect(() => {
    reload()
    return onConversationsChanged(reload)
  }, [reload])

  return { conversations, error, reload }
}
