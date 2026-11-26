import { useCallback, useEffect, useState } from 'react'
import { getTranscription, type TranscriptionView } from '../api/transcription'

export interface TranscriptionState {
  view: TranscriptionView | undefined
  /** Error of the last action, from its backend code. */
  failure: unknown
  /** Runs an action then reloads; the error, if any, is kept in `failure`. */
  run: (action: () => Promise<unknown>) => Promise<boolean>
}

/** The transcription section, reloaded after every action. */
export function useTranscription(): TranscriptionState {
  const [view, setView] = useState<TranscriptionView | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    getTranscription().then(setView).catch(setFailure)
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
