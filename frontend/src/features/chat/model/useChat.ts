import { useCallback, useEffect, useRef, useState } from 'react'
import { toAppError, type AppError } from '@/shared/errors'
import { cancelChat, cancelSubAgent, onAgentEvent, onConversationSaved, openChat, sendMessage } from '../api/chat'
import { toRef } from './attachments'
import { apply, EMPTY, fromState, sent, type Attachment, type Thread } from './thread'

export interface Chat {
  thread: Thread
  /** Error of the last call (send, open), shown under the composer. */
  failure: AppError | undefined
  /**
   * Sends the text with the attachments of the composer, in order (E17-4),
   * and the skill invoked from the composer, if any (E18-8); resolves to
   * whether the request started (false: the failure is shown).
   */
  send: (text: string, attachments?: Attachment[], skill?: string) => Promise<boolean>
  /** Changes when the user opens another conversation, not when the first message creates one. */
  scope: number
  cancel: () => void
  /** Cancels the sub-agent of a delegate call, alone (E37-4). */
  cancelSubAgent: (callId: string) => void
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
  const [scope, setScope] = useState(0)
  const current = conversationId ?? created
  const currentRef = useRef(current)

  // Another conversation opened: start from an empty thread (derived state).
  if (conversationId !== shown) {
    setShown(conversationId)
    if (conversationId !== created) {
      setThread(EMPTY)
      setFailure(undefined)
      setCreated(undefined)
      setScope((n) => n + 1)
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
    (text: string, attachments: Attachment[] = [], skill = '') => {
      setFailure(undefined)
      setThread((previous) => sent(previous, text, new Date(), attachments))
      const target =
        current === undefined
          ? create().then((id) => {
              setCreated(id)
              currentRef.current = id
              onCreated(id)
              return id
            })
          : Promise.resolve(current)
      return target
        .then((id) =>
          sendMessage(
            id,
            text,
            attachments.map(toRef),
            skill,
          ),
        )
        .then(
          () => true,
          (error: unknown) => {
            setFailure(error)
            setThread((previous) => ({ ...previous, running: false }))
            return false
          },
        )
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

  const cancelOne = useCallback(
    (callId: string) => {
      if (current !== undefined) {
        cancelSubAgent(current, callId).catch((error: unknown) => {
          setFailure(error)
        })
      }
    },
    [current],
  )

  return {
    thread,
    failure: failure === undefined ? undefined : toAppError(failure),
    send,
    cancel,
    cancelSubAgent: cancelOne,
    scope,
  }
}
