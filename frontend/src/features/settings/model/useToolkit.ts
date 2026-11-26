import { useCallback, useEffect, useRef, useState } from 'react'
import { getToolkit, toolkitHealth, type ToolkitView } from '../api/toolkit'

/** Whether the saved toolkit answers its health route; checking until the probe returns. */
export type ToolkitHealth = 'checking' | 'answers' | 'silent'

export interface ToolkitState {
  view: ToolkitView | undefined
  health: ToolkitHealth
  /** Error of the last action, from its backend code. */
  failure: unknown
  /** Runs an action then reloads and probes again; the error, if any, is kept in `failure`. */
  run: (action: () => Promise<unknown>) => Promise<boolean>
}

/**
 * The Kleia toolkit section. The health probe runs apart from the view: the
 * section shows and saves at once, whatever the probe does, and the reply
 * of a probe older than the last one is dropped.
 */
export function useToolkit(): ToolkitState {
  const [view, setView] = useState<ToolkitView | undefined>(undefined)
  const [health, setHealth] = useState<ToolkitHealth>('checking')
  const [failure, setFailure] = useState<unknown>(undefined)
  const generation = useRef(0)

  const reload = useCallback(() => {
    getToolkit().then(setView).catch(setFailure)
    const mine = ++generation.current
    const answered = (h: ToolkitHealth) => {
      if (generation.current === mine) {
        setHealth(h)
      }
    }
    toolkitHealth()
      .then((h) => {
        answered(h.answers ? 'answers' : 'silent')
      })
      .catch(() => {
        answered('silent')
      })
  }, [])

  useEffect(() => {
    reload()
  }, [reload])

  const run = useCallback(
    async (action: () => Promise<unknown>) => {
      setFailure(undefined)
      try {
        await action()
        setHealth('checking')
        reload()
        return true
      } catch (error: unknown) {
        setFailure(error)
        return false
      }
    },
    [reload],
  )

  return { view, health, failure, run }
}
