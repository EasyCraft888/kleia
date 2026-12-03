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
  /**
   * Runs an action that only records a result in the settings (a provider's
   * connection test, F1-4), then reloads the settings alone: the page's
   * `failure` is kept, unless the action itself fails.
   */
  check: (action: () => Promise<unknown>) => Promise<boolean>
}

export function useSettings(): SettingsState {
  const [settings, setSettings] = useState<SettingsView | undefined>(undefined)
  const [models, setModels] = useState<readonly ModelEntry[]>([])
  const [modules, setModules] = useState<readonly ModuleView[]>([])
  const [failure, setFailure] = useState<unknown>(undefined)

  const refresh = useCallback(async () => {
    await Promise.all([
      loadSettings().then(setSettings).catch(setFailure),
      listModels().then(setModels).catch(setFailure),
      listModules().then(setModules).catch(setFailure),
    ])
  }, [])

  const reload = useCallback(() => {
    void refresh()
  }, [refresh])

  useEffect(() => {
    reload()
  }, [reload])

  // A save resolves once the settings it changed are loaded: what shows its
  // result (a provider's last test) never sees the former settings after it.
  const run = useCallback(
    async (save: () => Promise<unknown>) => {
      setFailure(undefined)
      try {
        await save()
        await refresh()
        return true
      } catch (error: unknown) {
        setFailure(error)
        return false
      }
    },
    [refresh],
  )

  const check = useCallback(async (action: () => Promise<unknown>) => {
    try {
      await action()
      await loadSettings().then(setSettings).catch(setFailure)
      return true
    } catch (error: unknown) {
      setFailure(error)
      return false
    }
  }, [])

  return { settings, models, modules, failure, run, check, reload }
}
