import { useCallback, useEffect, useState } from 'react'
import { getDocuments, type DocumentsView } from '../api/documents'

export interface DocumentsState {
  view: DocumentsView | undefined
  /** Error of the last action, from its backend code. */
  failure: unknown
  /** Runs an action then reloads; the error, if any, is kept in `failure`. */
  run: (action: () => Promise<unknown>) => Promise<boolean>
}

/** The Documents section, reloaded after every change. */
export function useDocuments(): DocumentsState {
  const [view, setView] = useState<DocumentsView | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    getDocuments().then(setView).catch(setFailure)
  }, [])

  useEffect(() => {
    reload()
  }, [reload])

  const run = useCallback(
    async (action: () => Promise<unknown>) => {
      setFailure(undefined)
      try {
        await action()
        reload()
        return true
      } catch (error: unknown) {
        setFailure(error)
        return false
      }
    },
    [reload],
  )

  return { view, failure, run }
}
