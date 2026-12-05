import { useCallback, useEffect, useState } from 'react'
import { getLightModel, type LightModelView } from '../api/lightModel'

export interface LightModelState {
  view: LightModelView | undefined
  /** Error of the last action, from its backend code. */
  failure: unknown
  /** Runs an action then reloads; the error, if any, is kept in `failure`. */
  run: (action: () => Promise<unknown>) => Promise<boolean>
}

/** The light model section, reloaded after every action. */
export function useLightModel(): LightModelState {
  const [view, setView] = useState<LightModelView | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    getLightModel().then(setView).catch(setFailure)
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
