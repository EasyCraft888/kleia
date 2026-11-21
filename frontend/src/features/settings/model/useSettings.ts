import { useCallback, useEffect, useState } from 'react'
import {
  listModels,
  listModules,
  loadSettings,
  type ModelEntry,
  type ModuleView,
  type SettingsView,
} from '../api/settings'

export interface SettingsState {
  settings: SettingsView | undefined
  models: readonly ModelEntry[]
  modules: readonly ModuleView[]
  reload: () => void
  /** Error of the last save, from its backend code. */
  failure: unknown
  /** Saves then reloads; the error, if any, is kept in `failure`. */
  run: (save: () => Promise<unknown>) => Promise<boolean>
}

export function useSettings(): SettingsState {
  const [settings, setSettings] = useState<SettingsView | undefined>(undefined)
  const [models, setModels] = useState<readonly ModelEntry[]>([])
  const [modules, setModules] = useState<readonly ModuleView[]>([])
  const [failure, setFailure] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    loadSettings().then(setSettings).catch(setFailure)
    listModels().then(setModels).catch(setFailure)
    listModules().then(setModules).catch(setFailure)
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

  return { settings, models, modules, failure, run, reload }
}
