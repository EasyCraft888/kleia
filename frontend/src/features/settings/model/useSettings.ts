import { useCallback, useEffect, useState } from 'react'
import { listModels, loadSettings, type ModelEntry, type SettingsView } from '../api/settings'

export interface SettingsState {
  settings: SettingsView | undefined
  models: readonly ModelEntry[]
  /** Error of the last save, from its backend code. */
  failure: unknown
  /** Saves then reloads; the error, if any, is kept in `failure`. */
  run: (save: () => Promise<unknown>) => Promise<boolean>
}

export function useSettings(): SettingsState {
  const [settings, setSettings] = useState<SettingsView | undefined>(undefined)
  const [models, setModels] = useState<readonly ModelEntry[]>([])
  const [failure, setFailure] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    loadSettings().then(setSettings).catch(setFailure)
    listModels().then(setModels).catch(setFailure)
  }, [])

  useEffect(() => {
    reload()
  }, [reload])

  const run = useCallback(
    async (save: () => Promise<unknown>) => {
      setFailure(undefined)
      try {
        await save()
        reload()
        return true
      } catch (error: unknown) {
        setFailure(error)
        return false
      }
    },
    [reload],
  )

  return { settings, models, failure, run }
}
