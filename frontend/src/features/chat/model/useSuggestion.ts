import { useCallback, useEffect, useRef, useState } from 'react'
import type { AgentEvent } from '../api/chat'

/**
 * How long after a conversation's `finished` event its suggestion may come
 * (F15-4): a later one is ignored, the user may be typing. The backend
 * drops a slower answer too.
 */
export const SUGGESTION_WINDOW_MS = 3000

/** The suggestion of a conversation's latest turn. */
interface Held {
  conversation: string
  text: string
}

export interface Suggestion {
  /** The next message the light model suggests, while no turn runs; undefined: none. */
  suggestion: string | undefined
  /** The user typed or took it: it does not come back for this turn. */
  dismiss: () => void
  /** Reads an event of the agent stream, of any conversation (the chat's one subscription). */
  observe: (event: AgentEvent) => void
}

/**
 * The next-message suggestion of the light model (F15-4, ADR 0098): at most
 * one, for the open conversation's latest turn. It arrives on the agent
 * stream after the turn's `finished` event, within SUGGESTION_WINDOW_MS, and
 * is cleared when a new turn starts, when another conversation opens, or
 * when dismissed.
 */
export function useSuggestion(conversation: string | undefined, running: boolean): Suggestion {
  const [held, setHeld] = useState<Held | undefined>(undefined)
  const conversationRef = useRef(conversation)
  // When each conversation's latest turn finished, by conversation.
  const finished = useRef(new Map<string, number>())

  useEffect(() => {
    conversationRef.current = conversation
  }, [conversation])

  const observe = useCallback((event: AgentEvent) => {
    const id = event.conversation
    if (event.kind === 'finished') {
      finished.current.set(id, Date.now())
      return
    }
    if (event.kind !== 'suggestion') {
      return
    }
    const at = finished.current.get(id)
    // One suggestion per turn, in its window, for the open conversation.
    finished.current.delete(id)
    const text = event.text ?? ''
    if (at !== undefined && Date.now() - at <= SUGGESTION_WINDOW_MS && text !== '' && id === conversationRef.current) {
      setHeld({ conversation: id, text })
    }
  }, [])

  // A new turn, or another conversation: the suggestion is gone (derived state).
  if (held !== undefined && (running || held.conversation !== conversation)) {
    setHeld(undefined)
  }

  const dismiss = useCallback(() => {
    setHeld(undefined)
  }, [])

  return {
    suggestion: held !== undefined && !running && held.conversation === conversation ? held.text : undefined,
    dismiss,
    observe,
  }
}
