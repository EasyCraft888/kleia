import { useEffect, useState } from 'react'
import { getMessage, type MessageView } from '../api/email'

export interface MessageState {
  message: MessageView | undefined
  failure: unknown
}

/** A message read by its id. */
export function useMessage(id: string): MessageState {
  const [state, setState] = useState<MessageState>({ message: undefined, failure: undefined })
  useEffect(() => {
    let live = true
    getMessage(id)
      .then((message) => {
        if (live) {
          setState({ message, failure: undefined })
        }
      })
      .catch((failure: unknown) => {
        if (live) {
          setState({ message: undefined, failure })
        }
      })
    return () => {
      live = false
    }
  }, [id])
  return state
}
