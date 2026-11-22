import { useEffect, useState } from 'react'
import { loadWebSearchHistory, type WebSearchHistoryData } from '../api/history'

export interface WebSearchHistoryState {
  /** undefined until the history arrives. */
  history: WebSearchHistoryData | undefined
  /** The failure of the load, if any. */
  error: unknown
}

/** The web search history, loaded once each time the panel opens. */
export function useWebSearchHistory(): WebSearchHistoryState {
  const [history, setHistory] = useState<WebSearchHistoryData | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  useEffect(() => {
    let live = true
    loadWebSearchHistory()
      .then((loaded) => {
        if (live) {
          setHistory(loaded)
        }
      })
      .catch((err: unknown) => {
        if (live) {
          setError(err)
        }
      })
    return () => {
      live = false
    }
  }, [])
  return { history, error }
}
