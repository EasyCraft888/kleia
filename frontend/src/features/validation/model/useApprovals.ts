import { useCallback, useEffect, useState } from 'react'
import { onApprovalEvent, pendingApprovals, respond, type Answer, type PendingApproval } from '../api/approvals'

export interface Approvals {
  queue: readonly PendingApproval[]
  failure: unknown
  answer: (id: string, answer: Answer) => void
}

/** Queue of pending validations, oldest first. */
export function useApprovals(): Approvals {
  const [queue, setQueue] = useState<readonly PendingApproval[]>([])
  const [failure, setFailure] = useState<unknown>(undefined)

  useEffect(() => {
    let active = true
    pendingApprovals()
      .then((list) => {
        if (active) {
          setQueue((current) => [...list, ...current.filter((a) => !list.some((b) => b.id === a.id))])
        }
      })
      .catch(setFailure)
    const off = onApprovalEvent((event) => {
      if (event.kind === 'requested') {
        setQueue((current) =>
          current.some((a) => a.id === event.approval.id) ? current : [...current, event.approval],
        )
      } else if (event.kind === 'explained') {
        // The summary of its command (ADR 0070); empty: none could be written.
        setQueue((current) =>
          current.map((a) => (a.id === event.id ? { ...a, explaining: false, summary: event.summary } : a)),
        )
      } else {
        setQueue((current) => current.filter((a) => a.id !== event.id))
      }
    })
    return () => {
      active = false
      off()
    }
  }, [])

  const answer = useCallback((id: string, a: Answer) => {
    setQueue((current) => current.filter((x) => x.id !== id))
    respond(id, a).catch(setFailure)
  }, [])

  return { queue, failure, answer }
}
