import { useCallback, useEffect, useRef, useState } from 'react'
import { toAppError, type AppError } from '@/shared/errors'
import { cancelChat, onAgentEvent, onConversationSaved, openChat, sendMessage } from '../api/chat'
import { apply, EMPTY, fromState, sent, type Thread } from './thread'

export interface Chat {
  thread: Thread
  /** Error of the last call (send, open), shown under the composer. */
  failure: AppError | undefined
  send: (text: string) => void
  cancel: () => void
}

/**
 * State of a conversation: loaded when opened, then kept up to date by the
 * agent events (streaming). `create` makes the conversation on the first
 * message when none is open; `onCreated` lets the parent open it, and the
 * thread being streamed is kept.
 */
function keepError(thread: Thread): Pick<Thread, 'error' | 'notice'> {
  return {
    ...(thread.error === undefined ? {} : { error: thread.error }),
    ...(thread.notice === undefined ? {} : { notice: thread.notice }),
  }
}

export function useChat(
  conversationId: string | undefined,
  create: () => Promise<string>,
  onCreated: (id: string) => void,
): Chat {
  const [thread, setThread] = useState<Thread>(EMPTY)
  const [failure, setFailure] = useState<unknown>(undefined)
  // Conversation created here by the first message.
  const [created, setCreated] = useState<string | undefined>(undefined)
  const [shown, setShown] = useState<string | undefined>(conversationId)
  const current = conversationId ?? created
  const currentRef = useRef(current)

  // Another conversation opened: start from an empty thread (derived state).
  if (conversationId !== shown) {
    setShown(conversationId)
    if (conversationId !== created) {
      setThread(EMPTY)
      setFailure(undefined)
      setCreated(undefined)
    }
  }

  useEffect(() => {
    currentRef.current = current
  }, [current])

  useEffect(() => {
    if (conversationId === undefined || conversationId === created) {
      return
    }
    let active = true
    openChat(conversationId)
      .then((state) => {
        if (active) {
          setThread(fromState(state))
        }
      })
      .catch((error: unknown) => {
        if (active) {
          setFailure(error)
        }
      })
    return () => {
      active = false
    }
  }, [conversationId, created])

  // Once a request is saved, reload the conversation: the cost of each
  // answer is computed at save time (E7-14).
  useEffect(
    () =>
      onConversationSaved(() => {
        const id = currentRef.current
        if (id === undefined) {
          return
        }
        openChat(id)
          .then((state) => {
            if (currentRef.current === id && !state.running) {
              setThread((previous) => (previous.running ? previous : { ...fromState(state), ...keepError(previous) }))
            }
          })
          .catch(() => undefined)
      }),
    [],
  )

  useEffect(
    () =>
      onAgentEvent((event) => {
        if (event.conversation === currentRef.current) {
          setThread((previous) => apply(previous, event))
        }
      }),
    [],
  )

  const send = useCallback(
    (text: string) => {
      setFailure(undefined)
      setThread((previous) => sent(previous, text, new Date()))
      const target =
        current === undefined
          ? create().then((id) => {
              setCreated(id)
              currentRef.current = id
              onCreated(id)
              return id
            })
          : Promise.resolve(current)
      target
        .then((id) => sendMessage(id, text))
        .catch((error: unknown) => {
          setFailure(error)
          setThread((previous) => ({ ...previous, running: false }))
        })
    },
    [current, create, onCreated],
  )

  const cancel = useCallback(() => {
    if (current !== undefined) {
      cancelChat(current).catch((error: unknown) => {
        setFailure(error)
      })
    }
  }, [current])

  return { thread, failure: failure === undefined ? undefined : toAppError(failure), send, cancel }
}
