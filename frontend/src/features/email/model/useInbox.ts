import { useCallback, useEffect, useState } from 'react'
import { INBOX_LIMIT, listInbox, type InboxPage } from '../api/email'

export interface InboxState {
  page: InboxPage | undefined
  failure: unknown
  loading: boolean
  refresh: () => void
}

/** The inbox, loaded when the panel opens and on every refresh. */
export function useInbox(): InboxState {
  const [page, setPage] = useState<InboxPage | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)
  const [loading, setLoading] = useState(true)
  const [round, setRound] = useState(0)
  useEffect(() => {
    let live = true
    listInbox(INBOX_LIMIT)
      .then((p) => {
        if (live) {
          setPage(p)
          setFailure(undefined)
        }
      })
      .catch((error: unknown) => {
        if (live) {
          setPage(undefined)
          setFailure(error)
        }
      })
      .finally(() => {
        if (live) {
          setLoading(false)
        }
      })
    return () => {
      live = false
    }
  }, [round])
  const refresh = useCallback(() => {
    setLoading(true)
    setRound((n) => n + 1)
  }, [])
  return { page, failure, loading, refresh }
}
