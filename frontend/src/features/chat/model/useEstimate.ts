import { useEffect, useState } from 'react'
import { estimateMessage, type AttachmentRef, type MessageEstimate } from '../api/chat'

/** How long the composer waits, once the message stops changing, before asking for its estimate. */
export const ESTIMATE_DELAY_MS = 300

interface Request {
  conversationId: string
  text: string
  refs: readonly AttachmentRef[]
}

/**
 * The estimate of the message being written (E17-15): asked of Kleia once the
 * text, the attachments (and their choices) or the model (`model`, its
 * identity) stop changing for ESTIMATE_DELAY_MS. Only the answer to the last
 * request is kept: one that comes back after a newer request is dropped. The
 * last estimate stays shown while the next is computed, as long as the
 * message is not emptied: an empty message has none, and the next message
 * shows none until its own comes back. None either when Kleia cannot estimate
 * it (the send still checks), as while an audio is being transcribed:
 * `ready`, the number of transcripts made, asks again once one is (E17-13).
 */
export function useEstimate(
  conversationId: string,
  text: string,
  refs: readonly AttachmentRef[],
  model: string | undefined,
  ready = 0,
): MessageEstimate | undefined {
  const empty = text.trim() === '' && refs.length === 0
  // The request as a value: a new array of the same refs is the same request.
  const key = JSON.stringify({ conversationId, text, refs } satisfies Request)
  const [estimate, setEstimate] = useState<MessageEstimate | undefined>(undefined)
  // Emptied: the estimate of the previous message is forgotten (state
  // adjusted while rendering, not in an effect).
  if (empty && estimate !== undefined) {
    setEstimate(undefined)
  }
  useEffect(() => {
    if (empty) {
      return
    }
    let active = true
    const request = JSON.parse(key) as Request
    const timer = setTimeout(() => {
      estimateMessage(request.conversationId, request.text, [...request.refs])
        .then((e) => {
          if (active) {
            setEstimate(e)
          }
        })
        .catch(() => {
          if (active) {
            setEstimate(undefined)
          }
        })
    }, ESTIMATE_DELAY_MS)
    return () => {
      // A newer request, or the message emptied: this answer is dropped.
      active = false
      clearTimeout(timer)
    }
  }, [key, empty, model, ready])
  return empty ? undefined : estimate
}

/** The key of an attachment's estimate: the same bytes may be attached as two files. */
export function estimateKey(id: string, name: string): string {
  return `${id}\u0000${name}`
}

/** The tokens of each attachment of an estimate, by estimateKey. */
export function attachmentTokens(estimate: MessageEstimate | undefined): ReadonlyMap<string, number> {
  return new Map((estimate?.attachments ?? []).map((a) => [estimateKey(a.id, a.name), a.tokens]))
}
