import { useCallback, useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { toAppError, useErrorMessage, type AppError } from '@/shared/errors'
import {
  cancelChat,
  cancelSubAgent,
  editMessage,
  forkConversation,
  onAgentEvent,
  onConversationSaved,
  openChat,
  resumeChat,
  sendMessage,
} from '../api/chat'
import { toRef } from './attachments'
import { apply, edited, EMPTY, fromState, keepError, resumed, sent, type Attachment, type Thread } from './thread'
import { useSuggestion } from './useSuggestion'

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
  /** Counts the requests the user made (send, edit, resume): the thread follows each one (F1-10). */
  submissions: number
  cancel: () => void
  /** Resumes the failed last turn (ADR 0089): Retry, or Continue after the turn limit. */
  resume: () => void
  /**
   * Sends the user's turn at `position` again with a new text (ADR 0090):
   * the turns after it are replaced by the new answer.
   */
  edit: (position: number, text: string) => void
  /**
   * Copies the conversation up to the answer whose turn opens at `index` in
   * the stored history, under `title`, then opens the copy (ADR 0091); a
   * refusal shows a notice, and the conversation stays as it is. A call
   * while a fork is under way is ignored.
   */
  fork: (index: number, title: string) => void
  /** Cancels the sub-agent of a delegate call, alone (E37-4). */
  cancelSubAgent: (callId: string) => void
  /** The next message the light model suggests after the latest turn (F15-4); undefined: none. */
  suggestion: string | undefined
  /** The user typed or took the suggestion: it does not come back for this turn. */
  dismissSuggestion: () => void
}

/**
 * State of a conversation: loaded when opened, then kept up to date by the
 * agent events (streaming). `create` makes the conversation on the first
 * message when none is open; `onCreated` lets the parent open it, and the
 * thread being streamed is kept.
 */
export function useChat(
  conversationId: string | undefined,
  create: () => Promise<string>,
  onCreated: (id: string) => void,
): Chat {
  const message = useErrorMessage()
  const [thread, setThread] = useState<Thread>(EMPTY)
  const [failure, setFailure] = useState<unknown>(undefined)
  // Conversation created here by the first message.
  const [created, setCreated] = useState<string | undefined>(undefined)
  const [shown, setShown] = useState<string | undefined>(conversationId)
  const [scope, setScope] = useState(0)
  const [submissions, setSubmissions] = useState(0)
  const current = conversationId ?? created
  const currentRef = useRef(current)
  // A fork under way: a second click makes no second copy (ADR 0091).
  const forking = useRef(false)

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
  // answer is computed at save time (E7-14). While a request runs, only the
  // title is taken: renamed meanwhile, it names a fork (ADR 0091).
  useEffect(
    () =>
      onConversationSaved(() => {
        const id = currentRef.current
        if (id === undefined) {
          return
        }
        openChat(id)
          .then((state) => {
            if (currentRef.current !== id) {
              return
            }
            const reloaded = fromState(state)
            setThread((previous) =>
              previous.running || state.running
                ? { ...previous, title: state.title }
                : { ...reloaded, ...keepError(previous, reloaded) },
            )
          })
          .catch(() => undefined)
      }),
    [],
  )

  const { suggestion, dismiss: dismissSuggestion, observe } = useSuggestion(current, thread.running)

  useEffect(
    () =>
      onAgentEvent((event) => {
        observe(event)
        if (event.conversation === currentRef.current) {
          setThread((previous) => apply(previous, event))
        }
      }),
    [observe],
  )

  const send = useCallback(
    (text: string, attachments: Attachment[] = [], skill = '') => {
      setFailure(undefined)
      setSubmissions((count) => count + 1)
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

  // A request refused at once: its error is shown, then the conversation as
  // saved; the thread before it stays if the reload fails too.
  const refused = useCallback((id: string, before: Thread, error: unknown) => {
    setFailure(error)
    setThread(before)
    openChat(id)
      .then((state) => {
        if (currentRef.current === id) {
          setThread(fromState(state))
        }
      })
      .catch(() => undefined)
  }, [])

  const resume = useCallback(() => {
    if (current === undefined) {
      return
    }
    // Kept to be restored if the resume is refused: the failed turn, its
    // error and its Retry, even when the reload fails too.
    const before = thread
    setFailure(undefined)
    setSubmissions((count) => count + 1)
    setThread(resumed(before))
    resumeChat(current).catch((error: unknown) => {
      refused(current, before, error)
    })
  }, [current, thread, refused])

  const edit = useCallback(
    (position: number, text: string) => {
      const index = thread.turns[position]?.index
      if (current === undefined || index === undefined) {
        return
      }
      const before = thread
      setFailure(undefined)
      setSubmissions((count) => count + 1)
      setThread(edited(before, position, text, new Date()))
      editMessage(current, index, text).catch((error: unknown) => {
        refused(current, before, error)
      })
    },
    [current, thread, refused],
  )

  const fork = useCallback(
    (index: number, title: string) => {
      if (current === undefined || forking.current) {
        return
      }
      forking.current = true
      forkConversation(current, index, title)
        .then(onCreated, (error: unknown) => {
          toast.error(message(error))
        })
        .finally(() => {
          forking.current = false
        })
    },
    [current, onCreated, message],
  )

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
    edit,
    fork,
    cancelSubAgent: cancelOne,
    scope,
    submissions,
    suggestion,
    dismissSuggestion,
  }
}
