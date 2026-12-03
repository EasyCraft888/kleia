import { useCallback, useEffect, useRef, useState } from 'react'
import { toAppError, type AppError } from '@/shared/errors'
import {
  cancelChat,
  cancelSubAgent,
  onAgentEvent,
  onConversationSaved,
  openChat,
  resumeChat,
  sendMessage,
} from '../api/chat'
import { toRef } from './attachments'
import { apply, EMPTY, fromState, resumed, sent, type Attachment, type Thread, type ThreadError } from './thread'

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
  /** Resumes the failed last turn (ADR 0089): Retry, or Continue after the turn limit. */
  resume: () => void
  /** Cancels the sub-agent of a delegate call, alone (E37-4). */
  cancelSubAgent: (callId: string) => void
}

/**
 * State of a conversation: loaded when opened, then kept up to date by the
 * agent events (streaming). `create` makes the conversation on the first
 * message when none is open; `onCreated` lets the parent open it, and the
 * thread being streamed is kept.
 */
function keepError(thread: Thread, reloaded: Thread): Pick<Thread, 'error' | 'notice'> {
  // The failure saved on the last turn is shown there: not twice. Another
  // error (a message refused before it was added) stays.
  const saved = thread.error !== undefined && sameError(reloaded.turns.at(-1)?.failure, thread.error)
  return {
    ...(thread.error === undefined || saved ? {} : { error: thread.error }),
    ...(thread.notice === undefined ? {} : { notice: thread.notice }),
  }
}

function sameError(saved: ThreadError | undefined, live: ThreadError): boolean {
  if (saved?.code !== live.code) {
    return false
  }
  const keys = Object.keys(live.params)
  return keys.length === Object.keys(saved.params).length && keys.every((key) => saved.params[key] === live.params[key])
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
              const reloaded = fromState(state)
              setThread((previous) => (previous.running ? previous : { ...reloaded, ...keepError(previous, reloaded) }))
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
        .then((id) => sendMessage(id, text, attachments.map(toRef), skill))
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

  const resume = useCallback(() => {
    if (current === undefined) {
      return
    }
    // Kept to be restored if the resume is refused: the failed turn, its
    // error and its Retry, even when the reload fails too.
    const before = thread
    setFailure(undefined)
    setThread(resumed(before))
    resumeChat(current).catch((error: unknown) => {
      setFailure(error)
      setThread(before)
      // Refused: the conversation as saved, its failed turn included.
      openChat(current)
        .then((state) => {
          if (currentRef.current === current) {
            setThread(fromState(state))
          }
        })
        .catch(() => undefined)
    })
  }, [current, thread])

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
    resume,
    cancelSubAgent: cancelOne,
    scope,
  }
}
