import { useCallback, useEffect, useState } from 'react'
import { listAgenda, type CalendarAgendaPage } from '../api/calendar'

export interface AgendaState {
  page: CalendarAgendaPage | undefined
  failure: unknown
  loading: boolean
  refresh: () => void
}

/** The agenda, loaded when the panel opens and on every refresh. */
export function useAgenda(): AgendaState {
  const [page, setPage] = useState<CalendarAgendaPage | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)
  const [loading, setLoading] = useState(true)
  const [round, setRound] = useState(0)
  useEffect(() => {
    let live = true
    listAgenda()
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
